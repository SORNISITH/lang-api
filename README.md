# lang-api: Khmer, English and other languages for Gin

**[Example](https://sornisith.github.io/example/lang-api)**

Shows texts in the language of the visitor. The language comes from the route, the link, the cookie or the browser. A new language is one new JSON file. Texts can have groups and plural forms, and languages from right to left work too.

## Configuration

```text
locales/en.json  {"hello": "Hello {name}", "cart": {"title": "Your cart"}, "guests": {"one": "{n} guest", "other": "{n} guests"}}
locales/km.json  {"hello": "សួស្តី {name}", "cart": {"title": "កន្ត្រករបស់អ្នក"}, "guests": {"other": "ភ្ញៀវ {n} នាក់"}}
locales/fr.json  {"hello": "Bonjour {name}"}
```

```go
//go:embed locales/*.json
var files embed.FS

texts, _ := fs.Sub(files, "locales")
lang := langapi.New(langapi.Config{Router: r, Files: texts, Languages: []string{"km", "en", "fr"}})
err := lang.Init() // before the other routes

r.GET("/", func(c *gin.Context) { c.String(200, lang.T(c, "hello", "name", "Dara")+" "+lang.T(c, "cart.title")+" "+lang.N(c, "guests", 3)) })
```

### Config

| Field | Type | Default |
| --- | --- | --- |
| `Router` | `gin.IRouter` | required |
| `Files` | `fs.FS` | required: `en.json`, `km.json` |
| `Languages` | `[]string` | all files; which languages are on, and their order in a menu |
| `Default` | `string` | `"en"`; also used for texts that are missing |
| `Reload` | `bool` | `false`; `true` = a changed file works without a restart |
| `Prefix` | `string` | `"/api/lang"` |
| `Param` | `string` | off; `"lang"` reads the language from routes like `/:lang/shop` |
| `Cookie` | `string` | `"lang"` |
| `CookieSecure` | `bool` | `false`; `true` on https |
| `Logger` | `*slog.Logger` | `slog.Default()` |

## Custom

```go
// while you write texts: change a file, reload the page
langapi.Config{Router: r, Files: os.DirFS("locales"), Reload: true}

// a page with a menu
c.HTML(200, "page.html", gin.H{"Lang": lang.Lang(c), "Dir": lang.Dir(c), "Languages": lang.Languages(), "T": lang.Texts(lang.Lang(c))})
```

```html
<html lang="{{.Lang}}" dir="{{.Dir}}">
<nav>{{range .Languages}}<a href="?lang={{.Code}}" lang="{{.Code}}">{{.Name}}</a>{{end}}</nav>
<h1>{{index .T "cart.title"}}</h1>
```

| Add a language | Do |
| --- | --- |
| 1 | copy `en.json` to the code of the language: `fr.json`, `zh-Hans.json`, `ar.json` |
| 2 | translate the texts, keep `{name}` |
| 3 | with `Languages` in the Config: add the code there |

| Order | Place | Example |
| --- | --- | --- |
| 1 | route, with `Param` | `/km/shop`; unknown language = `404`, not saved in the cookie |
| 2 | query | `/shop?lang=km` |
| 3 | cookie | `lang=km` |
| 4 | browser | `Accept-Language: km` |
| 5 | `Default` | `en` |

| Rule | Example |
| --- | --- |
| name in the menu | automatic, or `"_name": "ខ្មែរ"` in the file |
| `pt-BR.json` without a text | looks in `pt.json`, then in the default language |
| plural forms | `zero` `one` `two` `few` `many` `other`; `other` is always needed |
| `?lang=km` | is saved in the cookie |

## Examples

Language in the address, with `Param: "lang"`:

```go
pages := r.Group("/:lang")
pages.GET("/shop", shop)
r.GET("/", func(c *gin.Context) { c.Redirect(302, "/"+lang.Lang(c)+"/shop") }) // to the own language
```

```html
<!-- the same page in other languages, for search engines -->
{{range .Languages}}<link rel="alternate" hreflang="{{.Code}}" href="https://example.com/{{.Code}}/shop">{{end}}
```

In JavaScript:

```js
const { lang, dir, texts } = await (await fetch('/api/lang')).json();
title.textContent = texts['cart.title'];

// a button that changes the language
await fetch('/api/lang', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ lang: 'km' }) });
location.reload();
```

In a mail or a job:

```go
lang.Text(user.Lang, "hello", "name", user.Name)
lang.Count(user.Lang, "guests", 3)
```

## API

- `langapi.New(config Config) *Module`, `(m *Module) Init() error`
- `T(c, key, vars ...string) string`: text for this visitor
- `N(c, key, n, vars ...string) string`: text for a number, with the plural rules of the language
- `Pages(r, func(lang string, r gin.IRouter) error) error`: mounts pages that know one language only, once for each language; not for routes with middleware of their own
- `Text(lang, key, vars ...string) string`, `Count(lang, key, n, vars ...string) string`: for a mail or a job
- `Texts(lang) map[string]string`: all texts, for a page
- `Lang(c) string`, `Dir(c) string`: `"km"`, `"ltr"` or `"rtl"`
- `Languages() []Language`: `Code`, `Name`, `Dir`
- `Missing() map[string][]string`: keys without a translation

## Endpoints

| Method | Path | Returns |
| --- | --- | --- |
| `GET` | `/api/lang` | `{"lang": "km", "dir": "ltr", "languages": [{"code", "name", "dir"}], "texts": {"cart.title": ""}}` |
| `POST` | `/api/lang` `{"lang": "km"}` | `204`, saved in the cookie; `400` unknown language |
