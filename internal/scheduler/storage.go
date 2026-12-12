package scheduler

import (
	"fmt"
	"os"
	"strings"

	"github.com/unkmonster/tmd/internal/utils"
	"gopkg.in/yaml.v3"
)

// LoadScheduleConfig 从 schedules.yaml 读取并规范化/校验调度配置；文件不存在时返回空配置。
func LoadScheduleConfig(schedulesPath string) (ScheduleConfig, error) {
	data, err := os.ReadFile(schedulesPath)
	if err != nil {
		if os.IsNotExist(err) {
			return ScheduleConfig{}, nil
		}
		return ScheduleConfig{}, err
	}

	var cfg ScheduleConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return ScheduleConfig{}, fmt.Errorf("invalid YAML format: %w", err)
	}
	entries, err := NormalizeEntries(cfg.Schedules)
	if err != nil {
		return ScheduleConfig{}, err
	}
	if _, err := ValidateAndParseEntries(entries); err != nil {
		return ScheduleConfig{}, err
	}
	return ScheduleConfig{Schedules: entries}, nil
}

// SaveScheduleConfig 序列化调度配置并原子写入目标文件。
func SaveScheduleConfig(schedulesPath string, cfg ScheduleConfig) error {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("failed to marshal schedules: %w", err)
	}
	if err := utils.WriteFileAtomic(schedulesPath, data, 0600); err != nil {
		return fmt.Errorf("failed to write schedules: %w", err)
	}
	return nil
}

// SaveScheduleRaw 将原始 YAML 字节原子写入目标文件，保留用户注释与排版。
func SaveScheduleRaw(schedulesPath string, content []byte) error {
	if err := utils.WriteFileAtomic(schedulesPath, content, 0600); err != nil {
		return fmt.Errorf("failed to write schedules: %w", err)
	}
	return nil
}

// ValidateScheduleConfig 只做校验不做 ID 自动分配，用于局部变更保存前检查。
func ValidateScheduleConfig(cfg ScheduleConfig) error {
	used := make(map[string]struct{}, len(cfg.Schedules))
	for i, entry := range cfg.Schedules {
		id := strings.TrimSpace(entry.ID)
		if id == "" {
			return fmt.Errorf("schedule #%d (%s): missing id", i+1, entry.Name)
		}
		if !ScheduleIDPattern.MatchString(id) {
			return fmt.Errorf("schedule #%d (%s): invalid id %q (use letters, numbers, '_' or '-')", i+1, entry.Name, id)
		}
		if _, exists := used[id]; exists {
			return fmt.Errorf("schedule #%d (%s): duplicate id %q", i+1, entry.Name, id)
		}
		used[id] = struct{}{}

		if err := ValidateEntry(entry); err != nil {
			return fmt.Errorf("schedule #%d (%s): %w", i+1, entry.Name, err)
		}
		if _, err := ParseSchedule(entry.Schedule); err != nil {
			return fmt.Errorf("schedule #%d (%s): %w", i+1, entry.Name, err)
		}
	}
	return nil
}
