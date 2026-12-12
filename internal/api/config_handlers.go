package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	log "github.com/sirupsen/logrus"

	"github.com/unkmonster/tmd/internal/config"
	"github.com/unkmonster/tmd/internal/logging"
)

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	s.configMu.RLock()
	defer s.configMu.RUnlock()

	resp := ConfigResponse{
		RootPath:               s.config.RootPath,
		MaxDownloadRoutine:     s.config.EffectiveMaxDownloadRoutine(),
		MaxUserFetchConcurrent: s.config.EffectiveMaxUserFetchConcurrent(),
		MaxFileNameLen:         s.config.EffectiveMaxFileNameLen(),
	}
	s.writeJSON(w, http.StatusOK, NewSuccessResponse(resp))
}

func (s *Server) handleGetConfigRaw(w http.ResponseWriter, _ *http.Request) {
	s.configMu.RLock()
	defer s.configMu.RUnlock()

	confPath := filepath.Join(s.appRootPath, "conf.yaml")
	data, err := os.ReadFile(confPath)
	if err != nil {
		if os.IsNotExist(err) {
			defaultConf := config.Config{}
			yamlData, err := config.MarshalConf(&defaultConf)
			if err != nil {
				log.Errorf("[config] Default config marshal failed error=%q", err.Error())
				s.writeErrorDetail(w, http.StatusInternalServerError, "Failed to marshal default config", err.Error())
				return
			}
			s.writeJSON(w, http.StatusOK, NewSuccessResponse(ConfigRawResponse{
				Content: string(yamlData),
				Path:    confPath,
				Exists:  false,
			}))
			return
		}
		log.Errorf("[config] Config read failed path=%q error=%q", logging.Path(confPath), err.Error())
		s.writeErrorDetail(w, http.StatusInternalServerError, "Failed to read config", err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, NewSuccessResponse(ConfigRawResponse{
		Content: string(data),
		Path:    confPath,
		Exists:  true,
	}))
}

func (s *Server) handleUpdateConfigRaw(w http.ResponseWriter, r *http.Request) {
	var req ConfigUpdateRequest
	if !s.decodeBodyWithLimit(w, r, rawContentBodyLimit, "config", true, &req) {
		return
	}

	if strings.TrimSpace(req.Content) == "" {
		s.writeError(w, http.StatusBadRequest, "Content cannot be empty")
		return
	}

	testConf, err := config.ParseConfYAML([]byte(req.Content))
	if err != nil {
		log.Debugf("[config] Validation failed operation=update_raw error=%q", err.Error())
		s.writeErrorDetail(w, http.StatusBadRequest, "Invalid config", err.Error())
		return
	}

	s.configMu.Lock()
	defer s.configMu.Unlock()

	s.commitConfigLocked(w, testConf, "update_raw", nil)
}

type configFieldMeta struct {
	Name        string
	Label       string
	Prompt      string
	Default     string
	Type        string
	Placeholder string
	Required    bool
	Group       string
	IsSensitive bool
}

var (
	configFieldMetaOnce  sync.Once
	cachedConfigFieldMeta []configFieldMeta
)

func getConfigFieldMeta() []configFieldMeta {
	configFieldMetaOnce.Do(func() {
		cachedConfigFieldMeta = buildConfigFieldMeta(config.GetFieldDefs())
	})
	return cachedConfigFieldMeta
}

func buildConfigFieldMeta(fieldDefs []config.FieldDef) []configFieldMeta {
	metaCache := make([]configFieldMeta, len(fieldDefs))
	for i, fd := range fieldDefs {
		meta := configFieldMeta{
			Name:     fd.Name,
			Prompt:   fd.Prompt,
			Default:  fd.Default,
			Required: fd.Required,
		}
		switch fd.Name {
		case "root_path":
			meta.Label, meta.Type, meta.Group = "Storage Path", "text", "basic"
		case "auth_token":
			meta.Label, meta.Type, meta.Group = "Auth Token", "password", "cookie"
			meta.IsSensitive = true
		case "ct0":
			meta.Label, meta.Type, meta.Group = "CT0", "password", "cookie"
			meta.IsSensitive = true
		case "max_download_routine":
			meta.Label, meta.Type, meta.Group = "Max Concurrent Downloads", "number", "advanced"
			meta.Placeholder = fmt.Sprintf("1-100, default %s", fd.Default)
		case "max_user_fetch_concurrent":
			meta.Label, meta.Type, meta.Group = "Max User Fetch Concurrent", "number", "advanced"
			meta.Placeholder = fmt.Sprintf("1-%d, default %s", config.MaxUserFetchConcurrent, fd.Default)
		case "max_file_name_len":
			meta.Label, meta.Type, meta.Group = "Max File Name Length", "number", "advanced"
			meta.Placeholder = fmt.Sprintf("%d-%d, default %s", config.MinFileNameLen, config.MaxFileNameLen, fd.Default)
		case "proxy_url":
			meta.Label, meta.Type, meta.Group, meta.Placeholder = "Proxy URL", "text", "advanced", "http://127.0.0.1:7897 or leave empty"
		case "api_key":
			meta.Label, meta.Type, meta.Group = "API Key", "password", "security"
			meta.IsSensitive = true
			meta.Placeholder = "Leave empty to disable HTTP auth"
		default:
			meta.Label, meta.Type, meta.Group = fd.Name, "text", "basic"
		}
		metaCache[i] = meta
	}
	return metaCache
}

func buildConfigFieldItems(conf *config.Config) []ConfigFieldItem {
	fieldDefs := config.GetFieldDefs()
	metaCache := getConfigFieldMeta()
	items := make([]ConfigFieldItem, 0, len(metaCache))
	for i, m := range metaCache {
		val := config.GetFieldValue(conf, fieldDefs[i])
		item := ConfigFieldItem{
			Name:        m.Name,
			Label:       m.Label,
			Prompt:      m.Prompt,
			Value:       val,
			Default:     m.Default,
			Type:        m.Type,
			Placeholder: m.Placeholder,
			Required:    m.Required,
			Group:       m.Group,
		}
		if m.IsSensitive {
			item.Value = maskSensitive(val)
		}
		items = append(items, item)
	}
	return items
}

func (s *Server) handleGetConfigFields(w http.ResponseWriter, _ *http.Request) {
	s.configMu.RLock()
	defer s.configMu.RUnlock()

	confPath := filepath.Join(s.appRootPath, "conf.yaml")
	exists := true

	if _, err := os.Stat(confPath); os.IsNotExist(err) {
		exists = false
	}

	currentConf := s.config
	if currentConf == nil {
		var err error
		currentConf, err = config.ReadConf(confPath)
		if err != nil {
			if os.IsNotExist(err) {
				currentConf = &config.Config{}
			} else {
				log.Errorf("[config] Config read failed path=%q error=%q", logging.Path(confPath), err.Error())
				s.writeErrorDetail(w, http.StatusInternalServerError, "Failed to read config", err.Error())
				return
			}
		}
	}

	s.writeJSON(w, http.StatusOK, NewSuccessResponse(ConfigFieldsResponse{
		Exists: exists,
		Fields: buildConfigFieldItems(currentConf),
	}))
}

func (s *Server) handleSaveConfigFields(w http.ResponseWriter, r *http.Request) {
	var req ConfigFieldsRequest
	if !s.decodeBodyWithLimit(w, r, defaultJSONBodyLimit, "config", true, &req) {
		return
	}

	s.configMu.Lock()
	defer s.configMu.Unlock()

	newConf := &config.Config{}
	if s.config != nil {
		*newConf = *s.config
	}

	fieldDefs := config.GetFieldDefs()

	for _, fd := range fieldDefs {
		userVal, ok := req.Fields[fd.Name]

		// __CLEAR__ sentinel: explicitly set field to empty (e.g. clearing api_key)
		if ok && userVal == "__CLEAR__" {
			userVal = ""
		} else if !ok || strings.TrimSpace(userVal) == "" || userVal == "__KEEP_OLD__" {
			userVal = config.GetFieldValue(newConf, fd)
			if userVal == "" {
				userVal = fd.Default
			}
		}

		// 拒绝掩码值：防止前端误发送 maskSensitive 输出的占位文本（如 "abc•••xyz"）
		if isMaskedValue(userVal) {
			s.writeError(w, http.StatusBadRequest,
				fmt.Sprintf("Field %q contains a masked placeholder value. Leave it empty to keep the current value, or enter the actual value.", fd.Name))
			return
		}

		if err := fd.Setter(newConf, userVal); err != nil {
			log.Debugf("[config] Invalid field operation=save_fields field=%s error=%q", fd.Name, err.Error())
			s.writeErrorDetail(w, http.StatusBadRequest, "Invalid field "+fd.Name, err.Error())
			return
		}
	}

	s.commitConfigLocked(w, newConf, "save_fields", map[string]interface{}{
		"fields": buildConfigFieldItems(newConf),
	})
}

func (s *Server) commitConfigLocked(w http.ResponseWriter, newConf *config.Config, op string, extra map[string]interface{}) {
	confPath := filepath.Join(s.appRootPath, "conf.yaml")

	backupName, err := config.CreateBackup(confPath)
	if err != nil {
		log.Warnf("[config] Backup create failed path=%q error=%q", logging.Path(confPath), err.Error())
	}

	if err := config.WriteConf(confPath, newConf); err != nil {
		log.Errorf("[config] Config write failed operation=%s path=%q error=%q", op, logging.Path(confPath), err.Error())
		s.writeErrorDetail(w, http.StatusInternalServerError, "Failed to save config", err.Error())
		return
	}

	log.Infof("[config] Saved operation=%s path=%q backup=%q", op, logging.Path(confPath), logging.Path(backupName))

	oldAPIKey := ""
	if s.config != nil {
		oldAPIKey = s.config.APIKey
		*s.config = *newConf
	}
	apiKeyChanged := oldAPIKey != newConf.APIKey

	yamlPreview, err := config.MarshalConf(newConf)
	if err != nil {
		log.Warnf("[config] YAML preview marshal failed operation=%s error=%q", op, err.Error())
	}

	message := "Configuration saved successfully. Please restart TMD manually for changes to take effect."
	if apiKeyChanged {
		message = "Configuration saved. API Key has been updated and takes effect immediately. Other changes may require a restart."
	}

	payload := map[string]interface{}{
		"message":      message,
		"backup":       backupName,
		"yaml_preview": string(yamlPreview),
	}
	for k, v := range extra {
		payload[k] = v
	}
	s.writeJSON(w, http.StatusOK, NewSuccessResponse(payload))
}

func maskSensitive(s string) string {
	if s == "" {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= 6 {
		return "***"
	}
	return string(runes[:3]) + "•••" + string(runes[len(runes)-3:])
}

// maskedValueMarker 是 maskSensitive 输出的掩码标记字符（U+2022 BULLET）。
const maskedValueMarker = "•••"

// isMaskedValue 检查字符串是否为 maskSensitive 产生的掩码值
// （如 "abc•••xyz" 或 "***"），用于阻止用户误将占位文本当作真实值提交。
func isMaskedValue(s string) bool {
	return s == "***" || strings.Contains(s, maskedValueMarker)
}
