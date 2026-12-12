package api

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	log "github.com/sirupsen/logrus"
	"gopkg.in/yaml.v3"

	"github.com/unkmonster/tmd/internal/config"
	"github.com/unkmonster/tmd/internal/logging"
)

func (s *Server) handleGetCookiesRaw(w http.ResponseWriter, _ *http.Request) {
	s.cookiesMu.Lock()
	defer s.cookiesMu.Unlock()

	cookiesPath := filepath.Join(s.appRootPath, "additional_cookies.yaml")
	data, err := os.ReadFile(cookiesPath)
	if err != nil {
		if os.IsNotExist(err) {
			s.writeJSON(w, http.StatusOK, NewSuccessResponse(CookiesRawResponse{
				Content: "",
				Path:    cookiesPath,
				Exists:  false,
			}))
			return
		}
		log.Errorf("[cookies] Read failed path=%q error=%q", logging.Path(cookiesPath), err.Error())
		s.writeErrorDetail(w, http.StatusInternalServerError, "Failed to read cookies", err.Error())
		return
	}

	s.writeJSON(w, http.StatusOK, NewSuccessResponse(CookiesRawResponse{
		Content: string(data),
		Path:    cookiesPath,
		Exists:  true,
	}))
}

func (s *Server) handleUpdateCookiesRaw(w http.ResponseWriter, r *http.Request) {
	var req ConfigUpdateRequest
	if !s.decodeBodyWithLimit(w, r, rawContentBodyLimit, "cookies", true, &req) {
		return
	}

	if strings.TrimSpace(req.Content) == "" {
		s.writeError(w, http.StatusBadRequest, "Content cannot be empty")
		return
	}

	var testCookies []*config.Cookie
	if err := yaml.Unmarshal([]byte(req.Content), &testCookies); err != nil {
		log.Debugf("[cookies] Invalid YAML operation=update_raw error=%q", err.Error())
		s.writeErrorDetail(w, http.StatusBadRequest, "Invalid YAML format", err.Error())
		return
	}
	cleanCookies := make([]*config.Cookie, 0, len(testCookies))
	for i, c := range testCookies {
		if c == nil {
			continue
		}
		if strings.TrimSpace(c.AuthToken) == "" && strings.TrimSpace(c.Ct0) == "" {
			s.writeError(w, http.StatusBadRequest,
				fmt.Sprintf("Account #%d: Auth Token and CT0 cannot both be empty", i+1))
			return
		}
		cleanCookies = append(cleanCookies, c)
	}
	testCookies = cleanCookies

	cookiesPath := filepath.Join(s.appRootPath, "additional_cookies.yaml")

	s.cookiesMu.Lock()
	defer s.cookiesMu.Unlock()

	s.commitCookiesLocked(w, cookiesPath, testCookies, "update_raw")
}

func (s *Server) handleGetCookies(w http.ResponseWriter, _ *http.Request) {
	s.cookiesMu.Lock()
	defer s.cookiesMu.Unlock()

	cookiesPath := filepath.Join(s.appRootPath, "additional_cookies.yaml")
	exists := true

	if _, err := os.Stat(cookiesPath); os.IsNotExist(err) {
		exists = false
	}

	cookies, err := config.ReadAdditionalCookies(cookiesPath)
	if err != nil {
		log.Errorf("[cookies] Read failed path=%q error=%q", logging.Path(cookiesPath), err.Error())
		s.writeErrorDetail(w, http.StatusInternalServerError, "Failed to read cookies", err.Error())
		return
	}

	items := make([]CookieItem, 0, len(cookies))
	for i, c := range cookies {
		if c == nil {
			continue
		}
		items = append(items, CookieItem{
			Index:     i,
			AuthToken: maskSensitive(c.AuthToken),
			Ct0:       maskSensitive(c.Ct0),
		})
	}

	s.writeJSON(w, http.StatusOK, NewSuccessResponse(map[string]interface{}{
		"exists": exists,
		"items":  items,
	}))
}

func (s *Server) handleSaveCookies(w http.ResponseWriter, r *http.Request) {
	var req CookiesSaveRequest
	if !s.decodeBodyWithLimit(w, r, defaultJSONBodyLimit, "cookies", true, &req) {
		return
	}

	cookiesPath := filepath.Join(s.appRootPath, "additional_cookies.yaml")

	s.cookiesMu.Lock()
	defer s.cookiesMu.Unlock()

	existingCookies, err := config.ReadAdditionalCookies(cookiesPath)
	if err != nil {
		log.Errorf("[cookies] Existing read failed path=%q error=%q", logging.Path(cookiesPath), err.Error())
		s.writeErrorDetail(w, http.StatusInternalServerError, "Failed to read existing cookies", err.Error())
		return
	}

	cookies := make([]*config.Cookie, 0, len(req.Cookies))
	for i, c := range req.Cookies {
		sourceIndex := i
		if c.Index != nil {
			sourceIndex = *c.Index
		}

		authToken, err := resolveCookieSaveValue(c.AuthToken, existingCookies, sourceIndex, func(cookie *config.Cookie) string {
			return cookie.AuthToken
		})
		if err != nil {
			log.Debugf("[cookies] Invalid account field operation=save_fields account_index=%d field=auth_token error=%q", i+1, err.Error())
			s.writeErrorDetail(w, http.StatusBadRequest, fmt.Sprintf("Account #%d: Invalid Auth Token", i+1), err.Error())
			return
		}
		ct0, err := resolveCookieSaveValue(c.Ct0, existingCookies, sourceIndex, func(cookie *config.Cookie) string {
			return cookie.Ct0
		})
		if err != nil {
			log.Debugf("[cookies] Invalid account field operation=save_fields account_index=%d field=ct0 error=%q", i+1, err.Error())
			s.writeErrorDetail(w, http.StatusBadRequest, fmt.Sprintf("Account #%d: Invalid CT0", i+1), err.Error())
			return
		}

		if strings.TrimSpace(authToken) == "" && strings.TrimSpace(ct0) == "" {
			s.writeError(w, http.StatusBadRequest, fmt.Sprintf("Account #%d: Auth Token and CT0 cannot both be empty", i+1))
			return
		}

		cookies = append(cookies, &config.Cookie{
			AuthToken: authToken,
			Ct0:       ct0,
		})
	}
	s.commitCookiesLocked(w, cookiesPath, cookies, "save_fields")
}

func (s *Server) commitCookiesLocked(w http.ResponseWriter, cookiesPath string, cookies []*config.Cookie, op string) {
	backupName, err := config.CreateBackup(cookiesPath)
	if err != nil {
		log.Warnf("[cookies] Backup create failed path=%q error=%q", logging.Path(cookiesPath), err.Error())
	}

	if err := config.WriteAdditionalCookies(cookiesPath, cookies); err != nil {
		log.Errorf("[cookies] Write failed operation=%s path=%q error=%q", op, logging.Path(cookiesPath), err.Error())
		s.writeErrorDetail(w, http.StatusInternalServerError, "Failed to save cookies", err.Error())
		return
	}

	log.Infof("[cookies] Saved operation=%s path=%q backup=%q accounts=%d", op, logging.Path(cookiesPath), logging.Path(backupName), len(cookies))

	s.writeJSON(w, http.StatusOK, NewSuccessResponse(map[string]interface{}{
		"message": "Additional cookies saved successfully. Please restart TMD manually for changes to take effect.",
		"backup":  backupName,
	}))
}

func resolveCookieSaveValue(value string, existingCookies []*config.Cookie, sourceIndex int, get func(*config.Cookie) string) (string, error) {
	if value != "__KEEP_OLD__" {
		// 拒绝掩码值：防止前端误发送 maskSensitive 输出的占位文本
		if isMaskedValue(value) {
			return "", fmt.Errorf("contains a masked placeholder value (use the actual value or leave empty to keep current)")
		}
		return value, nil
	}
	if sourceIndex < 0 || sourceIndex >= len(existingCookies) || existingCookies[sourceIndex] == nil {
		return "", fmt.Errorf("cannot keep original value: account not found")
	}
	return get(existingCookies[sourceIndex]), nil
}
