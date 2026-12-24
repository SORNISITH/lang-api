package langapi

import (
	"net/http/httptest"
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
