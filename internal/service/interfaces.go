package service

import (
	"context"

	"github.com/unkmonster/tmd/internal/downloading"
)

// ErrorSummary 汇总持久化的常规与 JSON 失败推文摘要。
type ErrorSummary struct {
	Regular map[int]int
	JSON    []downloading.JsonDumpSummary
}

// DownloadOptions 下载选项
type DownloadOptions struct {
	AutoFollow    bool
	FollowMembers bool
	SkipProfile   bool
	NoRetry       bool
}

// DownloadService 下载服务接口
type DownloadService interface {
	UserDownload(ctx context.Context, taskID string, screenName string, opts DownloadOptions, reporter ProgressReporter) error

	ListDownload(ctx context.Context, taskID string, listID uint64, opts DownloadOptions, reporter ProgressReporter) error

	FollowingDownload(ctx context.Context, taskID string, screenName string, opts DownloadOptions, reporter ProgressReporter) error

	ProfileDownload(ctx context.Context, taskID string, screenNames []string, reporter ProgressReporter) error

	ListProfileDownload(ctx context.Context, taskID string, listID uint64, reporter ProgressReporter) error

	MarkDownloaded(ctx context.Context, taskID string, screenNames []string, listIDs []uint64, followingNames []string, markTime *string, reporter ProgressReporter) error

	// JsonFileDownload 从第三方工具导出的 JSON 文件下载推文媒体，并按需保存推文 .json/.txt 元数据。
	JsonFileDownload(ctx context.Context, taskID string, paths []string, noRetry bool, reporter ProgressReporter) error

	// JsonFolderDownload 从TMD生成的.loongtweet文件夹下载推文媒体
	JsonFolderDownload(ctx context.Context, taskID string, paths []string, noRetry bool, reporter ProgressReporter) error

	BatchDownload(ctx context.Context, taskID string, screenNames []string, listIDs []uint64, followingNames []string, opts DownloadOptions, reporter ProgressReporter) error

	// RetryAllFailed 重试所有历史失败推文（普通下载和 JSON 导入）
	RetryAllFailed(ctx context.Context, taskID string, reporter ProgressReporter) error

	// GetErrorSummary 在服务持锁保护下读取当前持久化的失败推文摘要。
	GetErrorSummary() (ErrorSummary, error)

	// ClearErrors 清除所有失败推文记录
	ClearErrors() error
}
