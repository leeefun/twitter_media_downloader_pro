package profile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jmoiron/sqlx"
	log "github.com/sirupsen/logrus"
	"github.com/unkmonster/tmd/internal/database"
	"github.com/unkmonster/tmd/internal/downloader"
	"github.com/unkmonster/tmd/internal/entity"
	"github.com/unkmonster/tmd/internal/logging"
	"github.com/unkmonster/tmd/internal/naming"
	"github.com/unkmonster/tmd/internal/utils"
)

const (
	profileDirName    = ".loongtweet"
	profileSubDirName = ".profile"
	versionsDirName   = ".versions"
)

var validImageExts = map[string]bool{
	".jpg":  true,
	".jpeg": true,
	".png":  true,
	".gif":  true,
	".webp": true,
}

func imageExtFromURL(rawURL string) string {
	// utils.GetExtFromUrl 覆盖 path.Ext 对解析后 URL path 的提取语义。
	// 解析失败（畸形 URL）时直接落默认 ".jpg"：旧实现对原始字符串再做一次
	// pathpkg.Ext 兜底，会把 query/fragment 中的点误判为扩展名且 url.Parse 失败
	// 的 URL 本就不可下载，故删除该兜底（生产头像/横幅 URL 无解析失败场景）。
	ext, _ := utils.GetExtFromUrl(rawURL)
	ext = strings.ToLower(ext)
	if validImageExts[ext] {
		return ext
	}
	return ".jpg"
}

func ensureProfileDirs(userDir string) (string, error) {
	profileDir := filepath.Join(userDir, profileDirName, profileSubDirName)
	if err := os.MkdirAll(profileDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create profile dir: %w", err)
	}
	versionsDir := filepath.Join(profileDir, versionsDirName)
	if err := os.MkdirAll(versionsDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create versions dir: %w", err)
	}
	return profileDir, nil
}

type ProfileDownloader struct {
	config     *Config
	storage    *FileStorageManager
	db         *sqlx.DB
	downloader downloader.Downloader
	fileWriter downloader.FileWriter
	progress   func(DownloadProgress)
}

func validateAndDefaultConfig(config *Config, storage *FileStorageManager, dwn downloader.Downloader, fw downloader.FileWriter) *Config {
	if config == nil {
		config = DefaultConfig()
	}
	if config.FileDownloadTimeout <= 0 {
		config.FileDownloadTimeout = DefaultConfig().FileDownloadTimeout
	}
	if config.MaxDownloadRoutine <= 0 {
		config.MaxDownloadRoutine = DefaultConfig().MaxDownloadRoutine
	}
	if storage == nil {
		panic("profile: storage cannot be nil")
	}
	if dwn == nil {
		panic("profile: downloader cannot be nil")
	}
	if fw == nil {
		panic("profile: fileWriter cannot be nil")
	}
	return config
}

func NewProfileDownloaderWithDB(config *Config, storage *FileStorageManager, db *sqlx.DB, dwn downloader.Downloader, fw downloader.FileWriter) *ProfileDownloader {
	config = validateAndDefaultConfig(config, storage, dwn, fw)
	return &ProfileDownloader{
		config:     config,
		storage:    storage,
		db:         db,
		downloader: dwn,
		fileWriter: fw,
	}
}

func (pd *ProfileDownloader) SetProgressCallback(cb func(DownloadProgress)) {
	pd.progress = cb
}

type DownloadRequest struct {
	ScreenName  string // 用户屏幕名 (@username)
	UserTitle   string // 用于目录名，格式: Name(ScreenName)
	Name        string // 纯净的显示名称(仅Name，不含ScreenName)
	UserID      uint64 // 用户ID（必需）
	AvatarURL   string // 头像URL
	BannerURL   string // 横幅URL（可选）
	Description string // 用户简介
	Location    string // 位置
	URL         string // 个人链接
	Verified    bool   // 是否认证
	Protected   bool   // 是否受保护
	CreatedAt   string // 账号创建时间
}

type indexedRequest struct {
	index   int
	request DownloadRequest
}

func (pd *ProfileDownloader) Download(ctx context.Context, req DownloadRequest) (*DownloadResult, error) {
	startTime := time.Now()
	result := &DownloadResult{
		ScreenName: req.ScreenName,
		Files:      make([]FileResult, 0),
	}

	// 数据完整性检查
	if req.UserID == 0 {
		result.Error = fmt.Errorf("incomplete profile data: UserID is required")
		if pd.db != nil {
			database.MarkUserInaccessible(pd.db, 0, req.ScreenName)
		}
		return result, result.Error
	}
	if req.Name == "" {
		result.Error = fmt.Errorf("incomplete profile data: Name is required")
		if pd.db != nil {
			database.MarkUserInaccessible(pd.db, req.UserID, req.ScreenName)
		}
		return result, result.Error
	}

	// 直接使用传递的数据，不再调用API
	profile := &ProfileInfo{
		ID:          req.UserID,
		Name:        req.Name,
		ScreenName:  req.ScreenName,
		AvatarURL:   req.AvatarURL,
		BannerURL:   req.BannerURL,
		Description: req.Description,
		Location:    req.Location,
		URL:         req.URL,
		Verified:    req.Verified,
		Protected:   req.Protected,
		CreatedAt:   req.CreatedAt,
	}
	log.Debugf("[profile] Using provided profile data screen_name=%s", req.ScreenName)

	result.Profile = profile
	log.Debugf("[profile] Profile ready screen_name=%s name=%q uid=%d", req.ScreenName, profile.Name, profile.ID)

	userTitle := resolveUserTitle(req, pd.config.MaxFileNameLen)

	var profileDir string
	var err error

	if pd.db != nil && profile.ID != 0 {
		profileDir, err = pd.syncUserDirectory(profile, userTitle, req.ScreenName)
		if err != nil {
			result.Error = fmt.Errorf("failed to sync directory: %w", err)
			return result, result.Error
		}
	} else {
		profileDir, err = pd.storage.EnsureDirectory(userTitle)
		if err != nil {
			result.Error = fmt.Errorf("failed to create directory: %w", err)
			return result, result.Error
		}
	}

	log.Debugf("[profile] Directory ready screen_name=%s path=%q", req.ScreenName, logging.Path(profileDir))

	fetchedAt := time.Now()

	if profile.AvatarURL != "" {
		avatarResult := pd.downloadAvatar(ctx, profileDir, req.ScreenName, profile.AvatarURL, fetchedAt)
		result.Files = append(result.Files, avatarResult)
	}

	if profile.BannerURL != "" {
		bannerResult := pd.downloadFile(ctx, profileDir, req.ScreenName, FileTypeBanner, profile.BannerURL, ".jpg", fetchedAt, "banner")
		result.Files = append(result.Files, bannerResult)
	}

	descResult := pd.saveContent(profileDir, FileTypeDescription, []byte(profile.Description), fetchedAt)
	result.Files = append(result.Files, descResult)

	profileResult := pd.saveProfileJSON(profileDir, req.ScreenName, profile, fetchedAt)
	result.Files = append(result.Files, profileResult)

	result.Success = true
	for _, file := range result.Files {
		if file.Status == StatusFailed {
			result.Success = false
			result.Error = fmt.Errorf("some files failed to download")
			break
		}
	}

	result.DownloadTime = time.Since(startTime)

	return result, nil
}

func resolveUserTitle(req DownloadRequest, maxLen int) string {
	if req.UserTitle != "" {
		return utils.WinFileNameWithMaxLen(req.UserTitle, maxLen)
	}
	return naming.UserDirTitle(req.Name, req.ScreenName, maxLen)
}

func (pd *ProfileDownloader) syncUserDirectory(profile *ProfileInfo, userTitle, screenName string) (string, error) {
	friendsCount := 0
	if existing, err := database.GetUserById(pd.db, profile.ID); err != nil {
		log.Errorf("[profile] User lookup failed screen_name=%s uid=%d error=%q", screenName, profile.ID, err.Error())
		return "", err
	} else if existing != nil {
		friendsCount = existing.FriendsCount
	}

	if err := database.SyncUser(pd.db, profile.ID, profile.Name, screenName, profile.Protected, friendsCount, true); err != nil {
		log.Errorf("[profile] User sync failed screen_name=%s uid=%d error=%q", screenName, profile.ID, err.Error())
		return "", err
	}

	pathEntity, err := entity.NewUserEntity(pd.db, profile.ID, pd.storage.usersBasePath)
	if err != nil {
		log.Errorf("[profile] User entity locate failed screen_name=%s uid=%d parent_dir=%q error=%q", screenName, profile.ID, logging.Path(pd.storage.usersBasePath), err.Error())
		return "", err
	}

	expectedTitle := userTitle
	wasRecorded := pathEntity.Recorded()
	oldName := ""
	oldUserDir := ""
	if wasRecorded {
		oldName, err = pathEntity.Name()
		if err != nil {
			return "", err
		}
		oldUserDir, err = pathEntity.Path()
		if err != nil {
			return "", err
		}
	}

	if err := entity.Sync(pathEntity, expectedTitle); err != nil {
		log.Errorf("[profile] User entity sync failed screen_name=%s uid=%d error=%q", screenName, profile.ID, err.Error())
		return "", err
	}
	userDir, err := pathEntity.Path()
	if err != nil {
		return "", err
	}
	if !wasRecorded {
		log.Infof("[profile] User directory created screen_name=%s path=%q", screenName, logging.Path(userDir))
	} else if oldName != expectedTitle {
		log.Infof("[profile] User directory renamed screen_name=%s old_path=%q new_path=%q", screenName, logging.Path(oldUserDir), logging.Path(userDir))
	}
	return ensureProfileDirs(userDir)
}

func (pd *ProfileDownloader) DownloadMultiple(ctx context.Context, requests []DownloadRequest) []*DownloadResult {
	if len(requests) == 0 {
		return nil
	}
	log.Debugf("[profile] Batch download start users=%d", len(requests))

	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil) // 确保 cancel 在所有情况下都被调用

	results := make([]*DownloadResult, len(requests))
	var wg sync.WaitGroup
	var mu sync.Mutex
	var progressMu sync.Mutex
	completedCount := 0
	failedCount := 0

	numRoutine := min(len(requests), pd.config.MaxDownloadRoutine)

	reqChan := make(chan indexedRequest, len(requests))
	for i, req := range requests {
		reqChan <- indexedRequest{index: i, request: req}
	}
	close(reqChan)

	for i := 0; i < numRoutine; i++ {
		wg.Add(1)
		go pd.profileDownloader(ctx, cancel, &wg, &mu, results, reqChan, len(requests), &progressMu, &completedCount, &failedCount)
	}

	wg.Wait()
	log.Debugf("[profile] Batch download complete succeeded=%d failed=%d total=%d", completedCount-failedCount, failedCount, len(requests))
	return results
}

func drainRemainingRequests(reqChan <-chan indexedRequest, mu *sync.Mutex, results []*DownloadResult, err error) {
	for ir := range reqChan {
		mu.Lock()
		results[ir.index] = &DownloadResult{
			ScreenName: ir.request.ScreenName,
			Success:    false,
			Error:      err,
		}
		mu.Unlock()
	}
}

func (pd *ProfileDownloader) profileDownloader(
	ctx context.Context,
	cancel context.CancelCauseFunc,
	wg *sync.WaitGroup,
	mu *sync.Mutex,
	results []*DownloadResult,
	reqChan <-chan indexedRequest,
	total int,
	progressMu *sync.Mutex,
	completedCount *int,
	failedCount *int,
) {
	defer wg.Done()
	defer func() {
		if p := recover(); p != nil {
			log.Errorf("[profile] Worker panic error=%q", fmt.Sprint(p))
			cancel(fmt.Errorf("panic: %v", p))
			drainRemainingRequests(reqChan, mu, results, fmt.Errorf("download cancelled due to panic"))
		}
	}()

	for {
		select {
		case ir, ok := <-reqChan:
			if !ok {
				return
			}
			result, err := pd.Download(ctx, ir.request)
			if err != nil {
				log.Errorf("[profile] Download failed screen_name=%s error=%q", ir.request.ScreenName, err.Error())

				if errors.Is(err, syscall.ENOSPC) {
					cancel(err)
					drainRemainingRequests(reqChan, mu, results, fmt.Errorf("download cancelled: disk full"))
					return
				}
			}

			mu.Lock()
			results[ir.index] = result
			mu.Unlock()
			pd.reportProgress(total, ir.request.ScreenName, result, progressMu, completedCount, failedCount)

		case <-ctx.Done():
			drainRemainingRequests(reqChan, mu, results, ctx.Err())
			return
		}
	}
}

func (pd *ProfileDownloader) reportProgress(total int, current string, result *DownloadResult, progressMu *sync.Mutex, completedCount *int, failedCount *int) {
	progressMu.Lock()
	*completedCount = *completedCount + 1
	if result == nil || result.Error != nil || !result.Success {
		*failedCount = *failedCount + 1
	}
	progress := DownloadProgress{
		Total:     total,
		Completed: *completedCount,
		Failed:    *failedCount,
		Current:   current,
	}
	progressMu.Unlock()

	if pd.progress != nil {
		pd.progress(progress)
	}
}

func profileAssetPath(profileDir string, fileType FileType, ext string) string {
	switch fileType {
	case FileTypeAvatar:
		return filepath.Join(profileDir, "avatar"+ext)
	case FileTypeBanner:
		return filepath.Join(profileDir, "banner"+ext)
	case FileTypeDescription:
		return filepath.Join(profileDir, "description.txt")
	case FileTypeProfile:
		return filepath.Join(profileDir, "profile.json")
	default:
		return filepath.Join(profileDir, string(fileType))
	}
}

func (pd *ProfileDownloader) downloadAvatar(ctx context.Context, profileDir, screenName, url string, fetchedAt time.Time) FileResult {
	ext := imageExtFromURL(url)
	return pd.downloadFile(ctx, profileDir, screenName, FileTypeAvatar,
		GetHighResAvatarURL(url, pd.config.AvatarQuality), ext, fetchedAt, "avatar")
}

func (pd *ProfileDownloader) downloadFile(ctx context.Context, profileDir, screenName string, fileType FileType, url, defaultExt string, fetchedAt time.Time, label string) FileResult {
	filePath := profileAssetPath(profileDir, fileType, defaultExt)
	downloadCtx := ctx
	if downloadCtx == nil {
		downloadCtx = context.Background()
	}
	if pd.config.FileDownloadTimeout > 0 {
		var cancel context.CancelFunc
		downloadCtx, cancel = context.WithTimeout(downloadCtx, pd.config.FileDownloadTimeout)
		defer cancel()
	}

	downloadReq := downloader.DownloadRequest{
		Context:     downloadCtx,
		URL:         url,
		Destination: filePath,
		Options: downloader.DownloadOptions{
			SkipUnchanged: pd.config.SkipUnchanged,
			CreateVersion: pd.config.EnableVersioning,
			SetModTime:    &fetchedAt,
		},
	}

	result, err := pd.downloader.Download(downloadReq)
	if err != nil {
		log.Debugf("[profile] File download failed screen_name=%s type=%s path=%q error=%q", screenName, label, logging.Path(filePath), err.Error())
		return FileResult{FileType: fileType, FilePath: filePath, Status: StatusFailed, Error: err}
	}

	return FileResult{
		FileType:  fileType,
		Status:    StatusDownloaded,
		FilePath:  result.FilePath,
		OldSize:   result.OldSize,
		NewSize:   result.FileSize,
		Versioned: result.Versioned,
	}
}

func (pd *ProfileDownloader) saveProfileJSON(profileDir, screenName string, profile *ProfileInfo, fetchedAt time.Time) FileResult {
	data, err := ProfileToJSON(profile)
	if err != nil {
		log.Errorf("[profile] JSON serialize failed screen_name=%s error=%q", screenName, err.Error())
		filePath := profileAssetPath(profileDir, FileTypeProfile, "")
		return FileResult{FileType: FileTypeProfile, FilePath: filePath, Status: StatusFailed, Error: err}
	}
	return pd.saveContent(profileDir, FileTypeProfile, data, fetchedAt)
}

func (pd *ProfileDownloader) saveContent(profileDir string, fileType FileType, data []byte, fetchedAt time.Time) FileResult {
	filePath := profileAssetPath(profileDir, fileType, "")

	writeReq := downloader.WriteRequest{
		Path: filePath,
		Data: data,
		Options: downloader.WriteOptions{
			CreateVersion: pd.config.EnableVersioning,
			SkipUnchanged: pd.config.SkipUnchanged,
			ModTime:       &fetchedAt,
		},
	}

	result, err := pd.fileWriter.Write(writeReq)
	if err != nil {
		log.Errorf("[profile] File write failed type=%s path=%q error=%q", fileType, logging.Path(filePath), err.Error())
		return FileResult{FileType: fileType, FilePath: filePath, Status: StatusFailed, Error: err}
	}

	return FileResult{
		FileType:  fileType,
		Status:    StatusDownloaded,
		FilePath:  filePath,
		OldSize:   result.OldSize,
		NewSize:   result.NewSize,
		Versioned: result.Versioned,
	}
}

var reNormalAvatarURL = regexp.MustCompile(`_normal(\.[a-zA-Z]+)$`)

// GetHighResAvatarURL 获取高分辨率头像URL
func GetHighResAvatarURL(url string, quality string) string {
	if url == "" {
		return ""
	}
	return reNormalAvatarURL.ReplaceAllString(url, "_"+quality+"$1")
}

// ProfileToJSON 将ProfileInfo转换为JSON
func ProfileToJSON(profile *ProfileInfo) ([]byte, error) {
	return json.MarshalIndent(profile, "", "  ")
}
