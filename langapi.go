// Package langapi:
//
//	//go:embed *.json
//	var files embed.FS // en.json: {"_name": "English", "hello": "Hello {name}"}
//	lang := langapi.New(langapi.Config{Router: r, Files: files})
//	err := lang.Init()      // before the other routes
//	lang.T(c, "hello", "name", "Dara")
//
// Routes: GET POST /api/lang
package langapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"golang.org/x/text/language"
)

const contextKey = "langapi.lang"

// Config [Public]: settings and dependencies.
type Config struct {
	Router       gin.IRouter  // required, set it up before the other routes
	Files        fs.FS        // required: en.json, km.json
	Default      string       // "en" (default)
	Prefix       string       // "/api/lang" (default)
	Cookie       string       // "lang" (default)
	CookieSecure bool         // true on https
	Logger       *slog.Logger // slog.Default() (default)
}

// Module [Public]: texts in many languages.
type Module struct {
	config  Config
	texts   map[string]map[string]string
	codes   []string // the default first
	matcher language.Matcher
}

// New [Public]: creates the module.
func New(config Config) *Module {
	if config.Default == "" {
		config.Default = "en"
	}
	if config.Prefix == "" {
		config.Prefix = "/api/lang"
	}
	if config.Cookie == "" {
		config.Cookie = "lang"
	}
	if config.Logger == nil {
		config.Logger = slog.Default()
	}
	return &Module{config: config, texts: map[string]map[string]string{}}
}

// Init [Public]: reads the files and mounts the routes.
func (m *Module) Init() error {
	if m.config.Router == nil || m.config.Files == nil {
		return errors.New("lang-api: Router and Files are required")
	}
	names, err := fs.Glob(m.config.Files, "*.json")
	if err != nil {
		return err
	}
	for _, name := range names {
		source, err := fs.ReadFile(m.config.Files, name)
		if err != nil {
			return err
		}
		texts := map[string]string{}
		if err := json.Unmarshal(source, &texts); err != nil {
			return fmt.Errorf("lang-api: %s: %w", name, err)
		}
		m.texts[strings.TrimSuffix(name, ".json")] = texts
	}
	if m.texts[m.config.Default] == nil {
		return fmt.Errorf("lang-api: %s.json is missing", m.config.Default)
	}
	m.codes = []string{m.config.Default}
	for _, code := range slices.Sorted(maps.Keys(m.texts)) {
		if code != m.config.Default {
			m.codes = append(m.codes, code)
		}
	}
	tags := make([]language.Tag, len(m.codes))
	for i, code := range m.codes {
		if tags[i], err = language.Parse(code); err != nil {
			return fmt.Errorf("lang-api: %s.json: %w", code, err)
		}
	}
	m.matcher = language.NewMatcher(tags)
	for code, keys := range m.Missing() {
		m.config.Logger.Warn("lang-api: missing texts", "lang", code, "keys", keys)
	}
	m.config.Router.Use(m.pick)
	m.config.Router.GET(m.config.Prefix, m.handleGet)
	m.config.Router.POST(m.config.Prefix, m.handleSet)
	return nil
}

// Missing [Public]: returns the keys of the default language that another language does not have.
func (m *Module) Missing() map[string][]string {
	missing := map[string][]string{}
	for _, key := range slices.Sorted(maps.Keys(m.texts[m.config.Default])) {
		for code, texts := range m.texts {
			if _, ok := texts[key]; !ok {
				missing[code] = append(missing[code], key)
			}
		}
	}
	return missing
}

// pick [Private]: finds the language: ?lang=, then the cookie, then the browser.
func (m *Module) pick(c *gin.Context) {
	code := c.Query("lang")
	if m.texts[code] == nil {
		code, _ = c.Cookie(m.config.Cookie)
	}
	if m.texts[code] == nil {
		_, i := language.MatchStrings(m.matcher, c.GetHeader("Accept-Language"))
		code = m.codes[i]
	}
	c.Set(contextKey, code)
	c.Header("Content-Language", code)
	c.Writer.Header().Add("Vary", "Accept-Language, Cookie")
}

// Lang [Public]: returns the language of the request: "km".
func (m *Module) Lang(c *gin.Context) string {
	if code := c.GetString(contextKey); code != "" {
		return code
	}
	return m.config.Default
}

// T [Public]: returns a text in the language of the request.
func (m *Module) T(c *gin.Context, key string, vars ...string) string {
	return m.Text(m.Lang(c), key, vars...)
}

// Text [Public]: returns a text; without one the text of the default language, then the key.
func (m *Module) Text(lang, key string, vars ...string) string {
	text, ok := m.texts[lang][key]
	if !ok {
		if text, ok = m.texts[m.config.Default][key]; !ok {
			return key
		}
	}
	pairs := make([]string, 0, len(vars))
	for i := 0; i+1 < len(vars); i += 2 {
		pairs = append(pairs, "{"+vars[i]+"}", vars[i+1])
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// Texts [Public]: returns all texts of a language, missing ones in the default language.
func (m *Module) Texts(lang string) map[string]string {
	all := maps.Clone(m.texts[m.config.Default])
	maps.Copy(all, m.texts[lang])
	return all
}

// option [Private]: one language to choose.
type option struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// handleGet [Route]: GET /api/lang
func (m *Module) handleGet(c *gin.Context) {
	options := []option{}
	for _, code := range m.codes {
		name := m.texts[code]["_name"]
		if name == "" {
			name = code
		}
		options = append(options, option{code, name})
	}
	c.JSON(http.StatusOK, gin.H{"lang": m.Lang(c), "languages": options, "texts": m.Texts(m.Lang(c))})
}

// handleSet [Route]: POST /api/lang
func (m *Module) handleSet(c *gin.Context) {
	var in struct {
		Lang string `json:"lang"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<10)
	if err := c.ShouldBindJSON(&in); err != nil || m.texts[in.Lang] == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown language", "languages": m.codes})
		return
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: m.config.Cookie, Value: in.Lang, Path: "/", MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode, Secure: m.config.CookieSecure})
	c.Status(http.StatusNoContent)
}
