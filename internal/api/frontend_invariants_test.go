package api

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWebFrontendFileSet(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("web", "download"))
	require.NoError(t, err)

	var names []string
	for _, entry := range entries {
		require.False(t, entry.IsDir(), "unexpected subdirectory in web/download: %s", entry.Name())
		names = append(names, entry.Name())
	}
	sort.Strings(names)

	expected := []string{
		"app.js",
		"config.js",
		"data.js",
		"index.html",
		"logs.js",
		"overview.js",
		"schedules.js",
		"styles.css",
	}
	assert.Equal(t, expected, names)
}

func TestWebFrontendCSSTokens(t *testing.T) {
	cssPath := filepath.Join("web", "download", "styles.css")
	rawCSS, err := os.ReadFile(cssPath)
	require.NoError(t, err)
	css := string(rawCSS)

	rootRe := regexp.MustCompile(`:root\s*\{([^}]*)\}`)
	darkRe := regexp.MustCompile(`html\[data-resolved="dark"\]\s*\{([^}]*)\}`)
	varDefRe := regexp.MustCompile(`(--[a-zA-Z0-9-]+)\s*:`)
	varUseRe := regexp.MustCompile(`var\(\s*(--[a-zA-Z0-9-]+)`)
	colorRe := regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b|\brgba?\([^)]*\)|\bhsla?\([^)]*\)`)
	commentRe := regexp.MustCompile(`/\*[\s\S]*?\*/`)

	rootVars := make(map[string]bool)
	for _, block := range rootRe.FindAllStringSubmatch(css, -1) {
		for _, m := range varDefRe.FindAllStringSubmatch(block[1], -1) {
			rootVars[m[1]] = true
		}
	}
	require.NotEmpty(t, rootVars, ":root custom properties missing in styles.css")

	for _, block := range darkRe.FindAllStringSubmatch(css, -1) {
		for _, m := range varDefRe.FindAllStringSubmatch(block[1], -1) {
			assert.True(t, rootVars[m[1]], "dark theme overrides %s without defining it in :root", m[1])
		}
	}

	definedVars := make(map[string]bool)
	for _, m := range varDefRe.FindAllStringSubmatch(css, -1) {
		definedVars[m[1]] = true
	}

	stripped := commentRe.ReplaceAllString(css, "")
	stripped = rootRe.ReplaceAllString(stripped, "")
	stripped = darkRe.ReplaceAllString(stripped, "")
	assert.Empty(t, colorRe.FindAllString(stripped, -1), "hardcoded color literals outside theme token blocks in styles.css")

	for _, m := range varUseRe.FindAllStringSubmatch(css, -1) {
		assert.True(t, definedVars[m[1]], "undefined CSS variable %s used in styles.css", m[1])
	}

	jsFiles, err := filepath.Glob(filepath.Join("web", "download", "*.js"))
	require.NoError(t, err)
	for _, jsFile := range jsFiles {
		src, err := os.ReadFile(jsFile)
		require.NoError(t, err)
		for _, snippet := range extractInjectStyleCSS(string(src)) {
			assert.Empty(t, colorRe.FindAllString(snippet, -1), "hardcoded color literal in %s injectStyle", filepath.Base(jsFile))
			for _, m := range varUseRe.FindAllStringSubmatch(snippet, -1) {
				assert.True(t, definedVars[m[1]], "undefined CSS variable %s used in %s", m[1], filepath.Base(jsFile))
			}
		}
	}
}

func TestWebFrontendI18nParity(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}

	jsFiles, err := filepath.Glob(filepath.Join("web", "download", "*.js"))
	require.NoError(t, err)
	sort.Strings(jsFiles)
	for _, jsFile := range jsFiles {
		out, err := exec.Command(node, "--check", jsFile).CombinedOutput()
		require.NoError(t, err, "node --check %s failed: %s", filepath.Base(jsFile), string(out))
	}

	downloadDir, err := filepath.Abs(filepath.Join("web", "download"))
	require.NoError(t, err)

	const script = `
const fs = require('fs');
const path = require('path');

const dir = process.argv[1];
const merged = { 'zh-CN': {}, en: {} };

function merge(target, src) {
  for (const [k, v] of Object.entries(src || {})) {
    if (v && typeof v === 'object' && !Array.isArray(v)) {
      if (!target[k] || typeof target[k] !== 'object') target[k] = {};
      merge(target[k], v);
    } else if (typeof v === 'string') {
      target[k] = v;
    }
  }
}

function flat(obj, prefix = '', out = {}) {
  for (const [k, v] of Object.entries(obj)) {
    const p = prefix ? prefix + '.' + k : k;
    if (v && typeof v === 'object') flat(v, p, out);
    else out[p] = v;
  }
  return out;
}

const appSrc = fs.readFileSync(path.join(dir, 'app.js'), 'utf8');
const appMatch = appSrc.match(/var I18N = (\{[\s\S]*?\n  \});/);
if (!appMatch) throw new Error('cannot locate I18N in app.js');
const appDict = (new Function('return ' + appMatch[1]))();
merge(merged['zh-CN'], appDict['zh-CN']);
merge(merged.en, appDict.en);

for (const name of ['overview.js', 'data.js', 'schedules.js', 'logs.js', 'config.js']) {
  const src = fs.readFileSync(path.join(dir, name), 'utf8');
  const m = src.match(/T\.i18n\.add\((\{[\s\S]*?\n  \})\);/);
  if (!m) throw new Error('cannot locate T.i18n.add in ' + name);
  const dict = (new Function('return ' + m[1]))();
  merge(merged['zh-CN'], dict['zh-CN']);
  merge(merged.en, dict.en);
}

const zh = flat(merged['zh-CN']);
const en = flat(merged.en);
const missingEn = Object.keys(zh).filter(k => !(k in en));
const missingZh = Object.keys(en).filter(k => !(k in zh));
const emptyZh = Object.entries(zh).filter(([, v]) => String(v).trim() === '').map(([k]) => k);
const emptyEn = Object.entries(en).filter(([, v]) => String(v).trim() === '').map(([k]) => k);

const html = fs.readFileSync(path.join(dir, 'index.html'), 'utf8');
const htmlKeys = [...html.matchAll(/data-i18n(?:-[a-z]+)?="([^"]+)"/g)].map(m => m[1]);
const missingHtml = htmlKeys.filter(k => !(k in zh) || !(k in en));

console.log(JSON.stringify({
  zhCount: Object.keys(zh).length,
  enCount: Object.keys(en).length,
  missingEn,
  missingZh,
  emptyZh,
  emptyEn,
  missingHtml
}));
`
	output, err := exec.Command(node, "-e", script, downloadDir).CombinedOutput()
	require.NoError(t, err, "i18n check script failed: %s", string(output))

	var result struct {
		ZhCount     int      `json:"zhCount"`
		EnCount     int      `json:"enCount"`
		MissingEn   []string `json:"missingEn"`
		MissingZh   []string `json:"missingZh"`
		EmptyZh     []string `json:"emptyZh"`
		EmptyEn     []string `json:"emptyEn"`
		MissingHtml []string `json:"missingHtml"`
	}
	require.NoError(t, json.Unmarshal(output, &result))
	assert.Positive(t, result.ZhCount)
	assert.Equal(t, result.ZhCount, result.EnCount)
	assert.Empty(t, result.MissingEn, "keys present in zh-CN but missing in en")
	assert.Empty(t, result.MissingZh, "keys present in en but missing in zh-CN")
	assert.Empty(t, result.EmptyZh, "empty zh-CN i18n values")
	assert.Empty(t, result.EmptyEn, "empty en i18n values")
	assert.Empty(t, result.MissingHtml, "index.html data-i18n keys missing from dictionaries")
}

func extractInjectStyleCSS(src string) []string {
	var blocks []string
	reArray := regexp.MustCompile(`(?s)T\.injectStyle\([^,]+,\s*\[(.*?)\]\.join`)
	for _, m := range reArray.FindAllStringSubmatch(src, -1) {
		blocks = append(blocks, m[1])
	}
	reBacktick := regexp.MustCompile("(?s)T\\.injectStyle\\([^,]+,\\s*`([^`]*)`\\)")
	for _, m := range reBacktick.FindAllStringSubmatch(src, -1) {
		blocks = append(blocks, m[1])
	}
	return blocks
}
