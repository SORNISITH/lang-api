// Demo of lang-api: go run ./example, then open http://127.0.0.1:8153
package main

import (
	_ "embed"
	"html/template"
	"log"
	"net/http"
	"testing/fstest"

	langapi "github.com/SORNISITH/lang-api"
	themeui "github.com/SORNISITH/theme-ui"
	"github.com/gin-gonic/gin"
)

//go:embed index.html
var pageText string

var page = template.Must(template.New("page").Parse(pageText))

// check [Private]: stops the demo on a setup error.
func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	r := gin.New()
	check(themeui.New(themeui.Config{Router: r, Pick: func(c *gin.Context) themeui.Theme {
		name, _ := c.Cookie("theme")
		theme, _ := themeui.Find(name)
		return theme
	}}).Init())
	texts := langapi.New(langapi.Config{Router: r, Languages: []string{"en", "km", "ar"}, Files: fstest.MapFS{
		"en.json": {Data: []byte(`{"_name":"English","hello":"Hello {name}","cart":{"title":"Your cart"},"guests":{"one":"{n} guest","other":"{n} guests"}}`)},
		"km.json": {Data: []byte(`{"_name":"ខ្មែរ","hello":"សួស្តី {name}","cart":{"title":"កន្ត្រករបស់អ្នក"},"guests":{"other":"ភ្ញៀវ {n} នាក់"}}`)},
		"ar.json": {Data: []byte(`{"_name":"العربية","hello":"مرحبا {name}","cart":{"title":"سلة التسوق"},"guests":{"other":"{n} ضيوف"}}`)},
	}})
	check(texts.Init())
	r.GET("/", func(c *gin.Context) {
		if name, set := c.GetQuery("theme"); set {
			if theme, ok := themeui.Find(name); ok {
				c.SetCookie("theme", theme.Name, 0, "/", "", false, true)
			} else {
				c.SetCookie("theme", "", -1, "/", "", false, true)
			}
			c.Redirect(http.StatusSeeOther, "/")
			return
		}
		name, _ := c.Cookie("theme")
		theme, _ := themeui.Find(name)
		c.Header("Content-Type", "text/html; charset=utf-8")
		if err := page.Execute(c.Writer, gin.H{
			"Themes": themeui.Themes, "Theme": theme,
			"Lang": texts.Lang(c), "Dir": texts.Dir(c), "Languages": texts.Languages(),
			"Hello": texts.T(c, "hello", "name", "Dara"), "Cart": texts.T(c, "cart.title"), "Guests": texts.N(c, "guests", 3),
		}); err != nil {
			log.Print(err)
		}
	})
	check(r.Run("127.0.0.1:8153"))
}
