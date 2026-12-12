package twitter

import (
	"io"
	"net/url"
	"strings"

	"github.com/go-resty/resty/v2"
	log "github.com/sirupsen/logrus"
	"github.com/unkmonster/tmd/internal/logging"
)

// ClientNameForLog 返回客户端账号的脱敏日志标签（如 "@alice" 或 "unknown"）。
func ClientNameForLog(client *resty.Client) string {
	if client == nil {
		return "unknown"
	}
	screenName := strings.TrimSpace(GetClientScreenName(client))
	if screenName == "" {
		return "unknown"
	}
	return "@" + strings.TrimPrefix(screenName, "@")
}

func endpointForLog(raw string) string {
	if raw == "" {
		return "unknown"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return logging.SanitizeURL(raw)
	}
	if u.Host == "" {
		if u.Path == "" {
			return "unknown"
		}
		return u.Path
	}
	return u.Host + u.Path
}

// SetClientLogger 为 Resty 客户端启用脱敏调试日志，输出到 out。
func SetClientLogger(client *resty.Client, out io.Writer) {
	logger := log.New()
	logger.SetLevel(log.DebugLevel)
	logger.SetOutput(out)
	formatter := logging.NewTextFormatter()
	formatter.DisableQuote = true // resty 多行请求/响应块不做 %q 转义
	logger.SetFormatter(formatter)
	client.SetLogger(logging.NewSanitizingLogger(logger))
	client.SetDebug(true)
	// Resty applies the response limit before JSON indentation and the request
	// limit after request-body formatting. 256KB keeps either block comfortably
	// below lumberjack's 2MB single-write ceiling.
	client.SetDebugBodyLimit(256 << 10)
	client.OnRequestLog(func(rl *resty.RequestLog) error {
		rl.Header = logging.SanitizeHeaders(rl.Header)
		return nil
	})
	client.OnResponseLog(func(rl *resty.ResponseLog) error {
		rl.Header = logging.SanitizeHeaders(rl.Header)
		return nil
	})
}
