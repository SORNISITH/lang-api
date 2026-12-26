// Package langapi:
//
//	//go:embed *.json
//	var files embed.FS // en.json: {"_name": "English", "hello": "Hello {name}"}
//	lang := langapi.New(langapi.Config{Router: r, Files: files})
//	err := lang.Init()      // before the other routes
//	lang.T(c, "hello", "name", "Dara")
//	lang.Pages(r, func(lang string, r gin.IRouter) error { return shopui.New(shopui.Config{Router: r, Lang: lang}).Init() })
//	lang.N(c, "guests", 3) // {"guests": {"one": "{n} guest", "other": "{n} guests"}}
//
// Routes: GET POST /api/lang
package langapi

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/gin-gonic/gin"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

const contextKey = "langapi.lang"

// Config [Public]: settings and dependencies.
type Config struct {
	Router       gin.IRouter  // required, set it up before the other routes
	Files        fs.FS        // required: en.json, km.json
	Languages    []string     // []string{"km", "en", "fr"}: which ones and their order; nil = all files
	Default      string       // "en" (default)
	Reload       bool         // true while you write texts: reads Files for each request, use os.DirFS("locales")
	Prefix       string       // "/api/lang" (default)
	Param        string       // "lang": r.GET("/:lang/shop", shop) takes it from the route, an unknown one is 404; "" = off
	Cookie       string       // "lang" (default)
	CookieSecure bool         // true on https
	Logger       *slog.Logger // slog.Default() (default)
}

// Module [Public]: texts in many languages.
type Module struct {
	config Config
	now    atomic.Pointer[state]
}

// Language [Public]: one language to choose.
type Language struct {
	Code string `json:"code"` // "km"
	Name string `json:"name"` // "ខ្មែរ"
	Dir  string `json:"dir"`  // "ltr" | "rtl"
}

// state [Private]: the texts of all files.
type state struct {
	texts     map[string]map[string]string // "km" -> "cart.title" -> text
	languages []Language
	tags      map[string]language.Tag
	chains    map[string][]string // where to look: pt-BR, pt, en
	matcher   language.Matcher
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
	return &Module{config: config}
}

// Init [Public]: reads the files and mounts the routes.
func (m *Module) Init() error {
	if m.config.Router == nil || m.config.Files == nil {
		return errors.New("lang-api: Router and Files are required")
	}
	now, err := m.load()
	if err != nil {
		return err
	}
	m.now.Store(now)
	for code, keys := range m.Missing() {
		m.config.Logger.Warn("lang-api: missing texts", "lang", code, "keys", keys)
	}
	m.config.Router.Use(m.pick)
	m.config.Router.GET(m.config.Prefix, m.handleGet)
	m.config.Router.POST(m.config.Prefix, m.handleSet)
	return nil
}

// load [Private]: reads all files.
func (m *Module) load() (*state, error) {
	codes := slices.Clone(m.config.Languages)
	if len(codes) == 0 {
		names, err := fs.Glob(m.config.Files, "*.json")
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			codes = append(codes, strings.TrimSuffix(name, ".json"))
		}
		// The default first.
		slices.SortFunc(codes, func(a, b string) int {
			if (a == m.config.Default) != (b == m.config.Default) {
				if a == m.config.Default {
					return -1
				}
				return 1
			}
			return strings.Compare(a, b)
		})
	}
	if !slices.Contains(codes, m.config.Default) {
		return nil, fmt.Errorf("lang-api: %s.json is missing", m.config.Default)
	}
	s := &state{texts: map[string]map[string]string{}, tags: map[string]language.Tag{}, chains: map[string][]string{}}
	tags := make([]language.Tag, len(codes))
	for i, code := range codes {
		source, err := fs.ReadFile(m.config.Files, code+".json")
		if err != nil {
			return nil, fmt.Errorf("lang-api: %w", err)
		}
		tree := map[string]any{}
		if err := json.Unmarshal(source, &tree); err != nil {
			return nil, fmt.Errorf("lang-api: %s.json: %w", code, err)
		}
		texts := map[string]string{}
		if err := flatten("", tree, texts); err != nil {
			return nil, fmt.Errorf("lang-api: %s.json: %w", code, err)
		}
		if tags[i], err = language.Parse(code); err != nil {
			return nil, fmt.Errorf("lang-api: %s.json: %w", code, err)
		}
		s.texts[code], s.tags[code] = texts, tags[i]
		l := Language{Code: code, Name: cmp.Or(texts["_name"], display.Self.Name(tags[i]), code), Dir: "ltr"}
		if script, _ := tags[i].Script(); slices.Contains([]string{"Arab", "Hebr", "Syrc", "Thaa", "Nkoo", "Adlm"}, script.String()) {
			l.Dir = "rtl"
		}
		s.languages = append(s.languages, l)
	}
	for _, code := range codes {
		chain := []string{code}
		for tag := s.tags[code].Parent(); tag != language.Und; tag = tag.Parent() {
			if s.texts[tag.String()] != nil {
				chain = append(chain, tag.String())
			}
		}
		if !slices.Contains(chain, m.config.Default) {
			chain = append(chain, m.config.Default)
		}
		s.chains[code] = chain
	}
	// The matcher answers with the first language when it knows none.
	first := slices.Index(codes, m.config.Default)
	s.matcher = language.NewMatcher(append([]language.Tag{tags[first]}, tags...))
	return s, nil
}

// flatten [Private]: {"cart": {"title": "Cart"}} -> "cart.title".
func flatten(prefix string, tree map[string]any, texts map[string]string) error {
	for key, value := range tree {
		switch value := value.(type) {
		case string:
			texts[prefix+key] = value
		case map[string]any:
			if err := flatten(prefix+key+".", value, texts); err != nil {
				return err
			}
		default:
			return fmt.Errorf("%s%s must be a text or a group", prefix, key)
		}
	}
	return nil
}

// Missing [Public]: returns the keys of the default language that another language does not have.
func (m *Module) Missing() map[string][]string {
	s, missing := m.now.Load(), map[string][]string{}
	base := s.texts[m.config.Default]
	for _, key := range slices.Sorted(maps.Keys(base)) {
		// Languages have different plural forms, only "other" is in all of them.
		if dot := strings.LastIndex(key, "."); key == "_name" || dot > 0 && slices.Contains(forms[:5], key[dot+1:]) && base[key[:dot]+".other"] != "" {
			continue
		}
		for code, chain := range s.chains {
			if !slices.ContainsFunc(chain, func(from string) bool {
				_, ok := s.texts[from][key]
				return ok && (from != m.config.Default || code == from)
			}) {
				missing[code] = append(missing[code], key)
			}
		}
	}
	return missing
}

// pick [Private]: finds the language: the route, then ?lang=, then the cookie, then the browser.
func (m *Module) pick(c *gin.Context) {
	if m.config.Reload {
		if now, err := m.load(); err != nil {
			m.config.Logger.Error("lang-api: the old texts stay", "error", err)
		} else {
			m.now.Store(now)
		}
	}
	s, code := m.now.Load(), c.Query("lang")
	saved, _ := c.Cookie(m.config.Cookie)
	if param, ok := c.Params.Get(m.config.Param); ok && m.config.Param != "" {
		if s.texts[param] == nil {
			c.AbortWithStatus(http.StatusNotFound)
			return
		}
		code = param
	} else if s.texts[code] == nil {
		code = saved
	} else if code != saved {
		m.save(c, code)
	}
	if s.texts[code] == nil {
		code = m.config.Default
		if _, i := language.MatchStrings(s.matcher, c.GetHeader("Accept-Language")); i > 0 {
			code = s.languages[i-1].Code
		}
	}
	c.Set(contextKey, code)
	c.Header("Content-Language", code)
	c.Writer.Header().Add("Vary", "Accept-Language, Cookie")
}

// save [Private]: keeps the language for a year.
func (m *Module) save(c *gin.Context, code string) {
	http.SetCookie(c.Writer, &http.Cookie{Name: m.config.Cookie, Value: code, Path: "/", MaxAge: 365 * 24 * 3600, SameSite: http.SameSiteLaxMode, Secure: m.config.CookieSecure})
}

// Lang [Public]: returns the language of the request: "km".
func (m *Module) Lang(c *gin.Context) string {
	if code := c.GetString(contextKey); code != "" {
		return code
	}
	return m.config.Default
}

// Dir [Public]: returns the direction of the language: "ltr" or "rtl".
func (m *Module) Dir(c *gin.Context) string {
	for _, l := range m.Languages() {
		if l.Code == m.Lang(c) {
			return l.Dir
		}
	}
	return "ltr"
}

// Languages [Public]: returns the languages for a menu.
func (m *Module) Languages() []Language { return slices.Clone(m.now.Load().languages) }

// Pages [Public]: mounts pages that know one language only, once for each language; each visitor gets the own ones. Routes with middleware of their own do not work here.
func (m *Module) Pages(r gin.IRouter, mount func(lang string, r gin.IRouter) error) error {
	base := ""
	if group, ok := r.(interface{ BasePath() string }); ok {
		base = strings.TrimRight(group.BasePath(), "/")
	}
	type route struct{ method, path string }
	pages := map[route]map[string]gin.HandlerFunc{}
	var order []route
	for _, l := range m.Languages() {
		own := gin.New()
		if err := mount(l.Code, own.Group(base)); err != nil {
			return fmt.Errorf("lang-api: %s: %w", l.Code, err)
		}
		for _, info := range own.Routes() {
			at := route{info.Method, strings.TrimPrefix(info.Path, base)}
			if pages[at] == nil {
				pages[at], order = map[string]gin.HandlerFunc{}, append(order, at)
			}
			pages[at][l.Code] = info.HandlerFunc
		}
	}
	for _, at := range order {
		if len(pages[at]) != len(m.Languages()) {
			return fmt.Errorf("lang-api: %s %s is not in every language", at.method, at.path)
		}
		r.Handle(at.method, at.path, func(c *gin.Context) { pages[at][m.Lang(c)](c) })
	}
	return nil
}

// T [Public]: returns a text in the language of the request.
func (m *Module) T(c *gin.Context, key string, vars ...string) string {
	return m.Text(m.Lang(c), key, vars...)
}

// N [Public]: returns a text for a number: {"guests": {"one": "{n} guest", "other": "{n} guests"}}.
func (m *Module) N(c *gin.Context, key string, n int, vars ...string) string {
	return m.Count(m.Lang(c), key, n, vars...)
}

// Text [Public]: returns a text; without one the text of the default language, then the key.
func (m *Module) Text(lang, key string, vars ...string) string {
	s := m.now.Load()
	for _, from := range s.chain(lang, m.config.Default) {
		if text, ok := s.texts[from][key]; ok {
			return fill(text, vars)
		}
	}
	return key
}

// forms [Private]: names of plural forms, "other" is the last.
var forms = []string{"zero", "one", "two", "few", "many", "other"}

// Count [Public]: like N, for a mail or a job.
func (m *Module) Count(lang, key string, n int, vars ...string) string {
	s, size := m.now.Load(), max(n, -n)
	if size >= 1e7 { // the rules look only at the last digits
		size = size%1e7 + 1e7
	}
	vars = append([]string{"n", strconv.Itoa(n)}, vars...)
	for _, from := range s.chain(lang, m.config.Default) {
		form := "other"
		switch plural.Cardinal.MatchPlural(s.tags[from], size, 0, 0, 0, 0) {
		case plural.Zero:
			form = "zero"
		case plural.One:
			form = "one"
		case plural.Two:
			form = "two"
		case plural.Few:
			form = "few"
		case plural.Many:
			form = "many"
		}
		for _, form := range []string{form, "other"} {
			if text, ok := s.texts[from][key+"."+form]; ok {
				return fill(text, vars)
			}
		}
	}
	return m.Text(lang, key, vars...)
}

// chain [Private]: returns the languages to look in.
func (s *state) chain(lang, fallback string) []string {
	if chain := s.chains[lang]; chain != nil {
		return chain
	}
	return []string{fallback}
}

// fill [Private]: puts values into a text.
func fill(text string, vars []string) string {
	pairs := make([]string, 0, len(vars))
	for i := 0; i+1 < len(vars); i += 2 {
		pairs = append(pairs, "{"+vars[i]+"}", vars[i+1])
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// Texts [Public]: returns all texts of a language, missing ones in the default language.
func (m *Module) Texts(lang string) map[string]string {
	s, all := m.now.Load(), map[string]string{}
	for _, from := range slices.Backward(s.chain(lang, m.config.Default)) {
		maps.Copy(all, s.texts[from])
	}
	return all
}

// handleGet [Route]: GET /api/lang
func (m *Module) handleGet(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"lang": m.Lang(c), "dir": m.Dir(c), "languages": m.Languages(), "texts": m.Texts(m.Lang(c))})
}

// handleSet [Route]: POST /api/lang
func (m *Module) handleSet(c *gin.Context) {
	var in struct {
		Lang string `json:"lang"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<10)
	s := m.now.Load()
	if err := c.ShouldBindJSON(&in); err != nil || s.texts[in.Lang] == nil {
		codes := make([]string, len(s.languages))
		for i, l := range s.languages {
			codes[i] = l.Code
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "unknown language", "languages": codes})
		return
	}
	m.save(c, in.Lang)
	c.Status(http.StatusNoContent)
}
