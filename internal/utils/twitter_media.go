package utils

import (
	"net/url"
	"strings"
)

const twitterImageQuality4096 = "4096x4096"
const twitterImageQualityOrig = "orig"

func isHighestTwitterImageQuality(name string) bool {
	return name == twitterImageQualityOrig || name == twitterImageQuality4096
}

func isTwitterMediaHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "twimg.com" || strings.HasSuffix(host, ".twimg.com")
}

func isTwitterVideoMediaURL(parsed *url.URL) bool {
	return strings.EqualFold(parsed.Hostname(), "video.twimg.com") || strings.Contains(parsed.Path, "tweet_video")
}

// EnsurePhotoHighQuality 将 twimg.com 的 photo URL 升级为高清版本。
// 保留其他查询参数；已有 orig/4096x4096 时保持不变，否则设置 name=4096x4096。
func EnsurePhotoHighQuality(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return rawURL
	}
	if !isTwitterMediaHost(parsed.Hostname()) || isTwitterVideoMediaURL(parsed) {
		return rawURL
	}

	query := parsed.Query()
	if isHighestTwitterImageQuality(query.Get("name")) {
		return rawURL
	}
	query.Set("name", twitterImageQuality4096)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}
