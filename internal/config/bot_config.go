package config

import (
	_ "embed"

	"github.com/unkmonster/tmd/internal/utils"
)

//go:embed default_bot_config.yaml
var defaultBotConfig []byte

// WriteDefaultBotConfig writes the commented starter configuration used on first server startup.
func WriteDefaultBotConfig(path string) error {
	return utils.WriteFileAtomic(path, defaultBotConfig, 0600)
}
