package downloading

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	log "github.com/sirupsen/logrus"
	"github.com/unkmonster/tmd/internal/downloader"
	"github.com/unkmonster/tmd/internal/logging"
	"github.com/unkmonster/tmd/internal/naming"
	"github.com/unkmonster/tmd/internal/twitter"
)

// ThirdPartyTweetEntry 第三方工具导出的推文条目（对应 twitter-搜索结果-xxx.json 格式）。
type ThirdPartyTweetEntry struct {
	ID         string            `json:"id"`
	CreatedAt  string            `json:"created_at"`
	FullText   string            `json:"full_text"`
	ScreenName string            `json:"screen_name"`
	Name       string            `json:"name"`
	Media      []ThirdPartyMedia `json:"media"`
	Metadata   json.RawMessage   `json:"metadata"`
}

// ThirdPartyMedia 第三方工具导出的媒体信息。
type ThirdPartyMedia struct {
	Original string `json:"original"`
}

// ThirdPartyTweetResult 单个 JSON 文件下载结果。
type ThirdPartyTweetResult struct {
	Path       string        `json:"path"`
	Success    bool          `json:"success"`
	MediaCount int           `json:"media_count"`
	Error      string        `json:"error,omitempty"`
	Duration   time.Duration `json:"duration"`
}

func parseThirdPartyTweetFile(path string) ([]ThirdPartyTweetEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", path, err)
	}

	var entries []ThirdPartyTweetEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("failed to parse JSON file %s: %w", path, err)
	}

	return entries, nil
}

func convertToTwitterTweet(entry ThirdPartyTweetEntry) *twitter.Tweet {
	tweetID, _ := strconv.ParseUint(entry.ID, 10, 64)

	urls := make([]string, 0, len(entry.Media))
	for _, m := range entry.Media {
		if m.Original != "" {
			urls = append(urls, m.Original)
		}
	}

	cleanedMetadata := entry.Metadata
	if converted, err := ConvertThirdPartyTweetJSON(entry.Metadata); err == nil {
		cleanedMetadata = converted
	} else {
		log.Warnf("[jsonfile] Metadata conversion failed tweet_id=%s error=%q", entry.ID, err.Error())
	}

	return &twitter.Tweet{
		Id:   tweetID,
		Text: entry.FullText,
		Urls: urls,
		Creator: &twitter.User{
			Name:       entry.Name,
			ScreenName: entry.ScreenName,
		},
		CreatedAt: parseTwitterDate(entry.CreatedAt),
		RawJSON:   string(cleanedMetadata),
	}
}

// runJsonSourceBatch 顺序遍历 JSON 来源文件/目录，内部由 BatchDownloadTweet 调度推文并发下载，
// 避免外层与内层并发叠加产生平方级 worker 数量。
func runJsonSourceBatch[R any](
	ctx context.Context,
	dwn downloader.Downloader,
	fileWriter downloader.FileWriter,
	opts RuntimeOptions,
	skipLoongTweet bool,
	paths []string,
	process func(sourcePath string, download func([]PackagedTweet) []PackagedTweet) (R, []JsonPackagedTweet),
) ([]R, map[string][]JsonPackagedTweet) {
	results := make([]R, 0, len(paths))
	failedBySource := make(map[string][]JsonPackagedTweet)
	download := func(pts []PackagedTweet) []PackagedTweet {
		return BatchDownloadTweet(ctx, skipLoongTweet, dwn, fileWriter, opts, nil, pts...)
	}

	for _, sourcePath := range paths {
		if ctx.Err() != nil {
			break
		}
		res, failed := process(sourcePath, download)
		results = append(results, res)
		if len(failed) > 0 {
			failedBySource[sourcePath] = append(failedBySource[sourcePath], failed...)
		}
	}
	return results, failedBySource
}

func collectFailedJsonTweets(failedTweets []PackagedTweet) []JsonPackagedTweet {
	if len(failedTweets) == 0 {
		return nil
	}
	out := make([]JsonPackagedTweet, 0, len(failedTweets))
	for _, ft := range failedTweets {
		if jpt, ok := ft.(JsonPackagedTweet); ok && jpt.Tweet != nil {
			out = append(out, jpt)
		}
	}
	return out
}

// DownloadThirdPartyTweets 处理多个第三方工具导出的推文 JSON 文件，
// 转换为 twitter.Tweet 后复用 BatchDownloadTweet 完成下载与元数据落盘。
func DownloadThirdPartyTweets(
	ctx context.Context,
	usersDir string,
	dwn downloader.Downloader,
	fileWriter downloader.FileWriter,
	opts RuntimeOptions,
	filePaths ...string,
) ([]ThirdPartyTweetResult, map[string][]JsonPackagedTweet) {
	return runJsonSourceBatch(ctx, dwn, fileWriter, opts, false, filePaths, func(fp string, download func([]PackagedTweet) []PackagedTweet) (ThirdPartyTweetResult, []JsonPackagedTweet) {
		start := time.Now()
		result := ThirdPartyTweetResult{Path: fp}
		entries, err := parseThirdPartyTweetFile(fp)
		if err != nil {
			result.Error = err.Error()
			result.Duration = time.Since(start)
			return result, nil
		}
		if len(entries) == 0 {
			result.Success = true
			result.Duration = time.Since(start)
			return result, nil
		}

		pts := make([]PackagedTweet, 0, len(entries))
		totalMedia := 0
		for i := range entries {
			tweet := convertToTwitterTweet(entries[i])
			userDir := filepath.Join(usersDir, naming.UserDirTitle(entries[i].Name, entries[i].ScreenName, opts.normalizedMaxFileNameLen()))
			if err := os.MkdirAll(userDir, 0755); err != nil {
				log.Warnf("[jsonfile] User directory failed tweet_id=%s path=%q error=%q", entries[i].ID, logging.Path(userDir), err.Error())
			}
			totalMedia += len(tweet.Urls)
			pts = append(pts, JsonPackagedTweet{Tweet: tweet, Dir: userDir})
		}

		failedTweets := download(pts)
		result.Success = len(failedTweets) == 0
		result.MediaCount = totalMedia
		result.Duration = time.Since(start)

		if result.Success {
			log.Infof("[jsonfile] File complete file=%q tweets=%d media=%d dur=%s", filepath.Base(fp), len(pts), totalMedia, result.Duration)
		} else {
			result.Error = fmt.Sprintf("%d/%d tweets failed", len(failedTweets), len(pts))
			log.Warnf("[jsonfile] File failed file=%q tweets=%d failed_tweets=%d media=%d dur=%s error=%q", filepath.Base(fp), len(pts), len(failedTweets), totalMedia, result.Duration, result.Error)
		}
		return result, collectFailedJsonTweets(failedTweets)
	})
}
