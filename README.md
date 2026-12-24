# lang-api: Khmer, English and other languages for Gin

Shows texts in the language of the visitor. The language comes from the link, the cookie or the browser. Texts are simple JSON files, one for each language.

## Configuration

```json
{"_name": "ខ្មែរ", "hello": "សួស្តី {name}"}
```

```go
//go:embed locales/*.json
var files embed.FS

texts, _ := fs.Sub(files, "locales") // en.json, km.json
lang := langapi.New(langapi.Config{Router: r, Files: texts})
err := lang.Init() // before the other routes

r.GET("/", func(c *gin.Context) { c.String(200, lang.T(c, "hello", "name", "Dara")) })
```

### Config

| Field | Type | Default |
| --- | --- | --- |
| `Router` | `gin.IRouter` | required |
| `Files` | `fs.FS` | required: `en.json`, `km.json` |
| `Default` | `string` | `"en"` |
| `Prefix` | `string` | `"/api/lang"` |
| `Cookie` | `string` | `"lang"` |
| `CookieSecure` | `bool` | `false`; `true` on https |
| `Logger` | `*slog.Logger` | `slog.Default()` |

## Custom

```html
<a href="?lang=km">ខ្មែរ</a>
<a href="?lang=en">English</a>
```

## API

- `langapi.New(config Config) *Module`, `(m *Module) Init() error`
- `T(c, key, vars ...string) string`: text for this visitor
- `Text(lang, key, vars ...string) string`: text for a mail or a job
- `Texts(lang) map[string]string`: all texts, for a page
- `Lang(c) string`, `Missing() map[string][]string`: keys without a translation

## Endpoints

| Method | Path | Returns |
| --- | --- | --- |
| `GET` | `/api/lang` | `{"lang": "km", "languages": [], "texts": {}}` |
| `POST` | `/api/lang` `{"lang": "km"}` | `204`, saved in the cookie; `400` unknown language |
