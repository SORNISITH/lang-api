package langapi

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/gin-gonic/gin"
)

func TestLang(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	m := New(Config{Router: r, Files: fstest.MapFS{
		"en.json": {Data: []byte(`{"_name":"English","hello":"Hello {name}","only":"Only"}`)},
		"km.json": {Data: []byte(`{"_name":"ខ្មែរ","hello":"សួស្តី {name}"}`)},
	}})
	if err := m.Init(); err != nil {
		t.Fatal(err)
	}
	r.GET("/", func(c *gin.Context) {
		c.String(200, "%s|%s|%s", m.T(c, "hello", "name", "{only}"), m.T(c, "only"), m.T(c, "nothing"))
	})
	do := func(method, path, accept, cookie, body string) *httptest.ResponseRecorder {
		q := httptest.NewRequest(method, path, strings.NewReader(body))
		q.Header.Set("Accept-Language", accept)
		q.Header.Set("Cookie", cookie)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		return w
	}
	const en, km = "Hello {only}|Only|nothing", "សួស្តី {only}|Only|nothing"
	for _, c := range []struct{ path, accept, cookie, want string }{
		{"/", "", "", en},
		{"/", "fr", "", en},
		{"/", "km-KH,km;q=0.9,en;q=0.8", "", km},
		{"/", "en", "lang=km", km},
		{"/?lang=en", "km", "lang=km", en},
		{"/?lang=xx", "km", "lang=../x", km},
	} {
		if got := do("GET", c.path, c.accept, c.cookie, "").Body.String(); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
	if w := do("POST", "/api/lang", "", "", `{"lang":"km"}`); w.Code != 204 || !strings.HasPrefix(w.Header().Get("Set-Cookie"), "lang=km;") {
		t.Error(w.Code, w.Header())
	}
	if w := do("POST", "/api/lang", "", "", `{"lang":"xx"}`); w.Code != 400 {
		t.Error(w.Code)
	}
	if w := do("GET", "/api/lang", "km", "", ""); !strings.Contains(w.Body.String(), `"lang":"km"`) || !strings.Contains(w.Body.String(), "Only") {
		t.Error(w.Body)
	}
	if missing := m.Missing(); len(missing) != 1 || missing["km"][0] != "only" {
		t.Error(missing)
	}
}

func TestModern(t *testing.T) {
	gin.SetMode(gin.TestMode)
	files := fstest.MapFS{
		"en.json":    {Data: []byte(`{"_name":"English","cart":{"title":"Cart","empty":"Empty"},"guests":{"one":"{n} guest","other":"{n} guests"}}`)},
		"km.json":    {Data: []byte(`{"cart":{"title":"កន្ត្រក","empty":"ទទេ"},"guests":{"other":"ភ្ញៀវ {n} នាក់"}}`)},
		"pl.json":    {Data: []byte(`{"guests":{"one":"{n} gość","few":"{n} goście","many":"{n} gości","other":"{n} gościa"}}`)},
		"ar.json":    {Data: []byte(`{"cart":{"title":"سلة"}}`)},
		"pt.json":    {Data: []byte(`{"cart":{"title":"Carrinho","empty":"Vazio"}}`)},
		"pt-BR.json": {Data: []byte(`{"cart":{"title":"Sacola"}}`)},
		"fr.json":    {Data: []byte(`{"cart":{"title":"Panier"}}`)},
	}
	r := gin.New()
	m := New(Config{Router: r, Files: files, Languages: []string{"km", "en", "pl", "ar", "pt", "pt-BR"}, Reload: true})
	if err := m.Init(); err != nil {
		t.Fatal(err)
	}
	r.GET("/", func(c *gin.Context) {
		c.String(200, m.Lang(c)+" "+m.Dir(c)+" "+m.T(c, "cart.title")+" "+m.N(c, "guests", 2))
	})
	get := func(path, accept, cookie string) (string, string) {
		q := httptest.NewRequest("GET", path, nil)
		q.Header.Set("Accept-Language", accept)
		q.Header.Set("Cookie", cookie)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, q)
		return w.Body.String(), w.Header().Get("Set-Cookie")
	}
	for _, c := range []struct{ path, accept, cookie, want, saved string }{
		{"/", "", "", "en ltr Cart 2 guests", ""},
		{"/", "ja", "", "en ltr Cart 2 guests", ""},
		{"/", "km", "", "km ltr កន្ត្រក ភ្ញៀវ 2 នាក់", ""},
		{"/", "fr", "", "en ltr Cart 2 guests", ""},
		{"/?lang=fr", "", "", "en ltr Cart 2 guests", ""},
		{"/?lang=ar", "", "", "ar rtl سلة 2 guests", "lang=ar;"},
		{"/?lang=ar", "", "lang=ar", "ar rtl سلة 2 guests", ""},
		{"/", "pt-BR", "", "pt-BR ltr Sacola 2 guests", ""},
	} {
		if got, saved := get(c.path, c.accept, c.cookie); got != c.want || !strings.HasPrefix(saved, c.saved) || c.saved == "" && saved != "" {
			t.Errorf("%+v: %s, %s", c, got, saved)
		}
	}
	for n, want := range map[int]string{1: "1 gość", 3: "3 goście", 5: "5 gości", 22: "22 goście", 10_000_001: "10000001 gości"} {
		if got := m.Count("pl", "guests", n); got != want {
			t.Error(got, want)
		}
	}
	if got := m.Count("en", "guests", 1) + m.Text("pt-BR", "cart.empty") + m.Text("xx", "cart.title") + m.Count("en", "nothing", 2); got != "1 guestVazioCartnothing" {
		t.Error(got)
	}
	missing := m.Missing()
	if len(missing["km"]) != 0 || strings.Join(missing["ar"], " ") != "cart.empty guests.other" || strings.Join(missing["pt-BR"], " ") != "guests.other" {
		t.Error(missing)
	}
	if l := m.Languages(); l[0].Code != "km" || l[0].Name == "" || l[0].Name == "km" || l[1].Name != "English" || len(l) != 6 {
		t.Error(l)
	}

	// The language in the route is stronger than all others.
	routes := gin.New()
	byRoute := New(Config{Router: routes, Files: files, Param: "lang"})
	if err := byRoute.Init(); err != nil {
		t.Fatal(err)
	}
	routes.GET("/:lang/shop", func(c *gin.Context) { c.String(200, byRoute.T(c, "cart.title")) })
	routes.GET("/shop", func(c *gin.Context) { c.String(200, byRoute.T(c, "cart.title")) })
	for path, want := range map[string]string{"/km/shop?lang=pt": "200 កន្ត្រក", "/shop?lang=pt": "200 Carrinho", "/shop": "200 سلة", "/xx/shop": "404 "} {
		q := httptest.NewRequest("GET", path, nil)
		q.Header.Set("Cookie", "lang=ar")
		w := httptest.NewRecorder()
		routes.ServeHTTP(w, q)
		if got := strconv.Itoa(w.Code) + " " + w.Body.String(); got != want {
			t.Error(path, got)
		}
	}

	// A changed file works at once, a broken one does not stop the app.
	files["en.json"] = &fstest.MapFile{Data: []byte(`{"cart":{"title":"Bag"}}`)}
	if got, _ := get("/", "", ""); !strings.Contains(got, "Bag") {
		t.Error(got)
	}
	files["en.json"] = &fstest.MapFile{Data: []byte(`{"cart":`)}
	if got, _ := get("/", "", ""); !strings.Contains(got, "Bag") {
		t.Error(got)
	}
	for _, bad := range []string{`{"a":1}`, `{"a":`} {
		if New(Config{Router: gin.New(), Files: fstest.MapFS{"en.json": {Data: []byte(bad)}}}).Init() == nil {
			t.Error("accepted: ", bad)
		}
	}
	if New(Config{Router: gin.New(), Files: files, Languages: []string{"en", "xx"}}).Init() == nil {
		t.Error("a language without a file")
	}
}

func TestPages(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	m := New(Config{Router: r, Files: fstest.MapFS{"en.json": {Data: []byte(`{}`)}, "zh.json": {Data: []byte(`{}`)}}})
	if err := m.Init(); err != nil {
		t.Fatal(err)
	}
	group := r.Group("/app", func(c *gin.Context) { c.Header("X-Group", "yes") })
	if err := m.Pages(group, func(lang string, r gin.IRouter) error {
		base := r.(*gin.RouterGroup).BasePath()
		r.GET("/p/:id", func(c *gin.Context) { c.String(200, lang+" "+base+" "+c.Param("id")) })
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	for accept, want := range map[string]string{"zh-CN,zh;q=0.9": "zh /app 7", "fr": "en /app 7"} {
		w, req := httptest.NewRecorder(), httptest.NewRequest("GET", "/app/p/7", nil)
		req.Header.Set("Accept-Language", accept)
		if r.ServeHTTP(w, req); w.Body.String() != want || w.Header().Get("X-Group") != "yes" {
			t.Errorf("%s: %q, want %q", accept, w.Body, want)
		}
	}
	if err := m.Pages(r, func(lang string, r gin.IRouter) error { r.GET("/"+lang, func(*gin.Context) {}); return nil }); err == nil {
		t.Error("a page in one language only")
	}
}
