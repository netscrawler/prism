package handlers

import (
	"html/template"
	"net/http"
	"strings"

	"prism/internal/export/layout"
	"prism/internal/pkg/httplib"
)

var publicView = template.Must(template.New("public").Funcs(template.FuncMap{
	"label": func(format layout.Format) string { return strings.ToUpper(string(format)) },
}).Parse(`<!doctype html>
<html lang="ru"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>Просмотр отчёта · Prism</title>
<style>
:root{--bg:#0d111a;--fg:#ecf0f7;--muted:#aab3c5;--accent:#ff7a45;--line:#343e52;color-scheme:dark}
@media(prefers-color-scheme:light){:root{--bg:#f1f3f8;--fg:#11151f;--muted:#3f4756;--accent:#ba4008;--line:#c6ccd8;color-scheme:light}}
body{margin:0;height:100dvh;display:flex;flex-direction:column;background:var(--bg);color:var(--fg);font:13px/1.5 system-ui,sans-serif}
header,nav{display:flex;align-items:center;flex-wrap:wrap;gap:4px 10px}
header{padding:9px 16px;border-bottom:1px solid var(--line);justify-content:space-between}
a{display:inline-flex;align-items:center;justify-content:center;min-height:28px;padding:0 10px;border:1px solid var(--line);border-radius:6px;color:inherit;text-decoration:none}
a:hover{border-color:var(--accent)}
a:focus-visible,label:has(:focus-visible){outline:2px solid var(--accent);outline-offset:2px}
span{color:var(--muted)}
label{display:none}
iframe{border:0;width:100%;flex:1;min-height:0}
@media(max-width:768px){a{min-height:44px;min-width:44px}header{padding:8px 12px}}
@media screen and (max-width:1143px){
label{display:flex;align-items:center;gap:6px;min-height:44px;cursor:pointer}
input{margin:0;accent-color:var(--accent)}
/* Как в Frame, оставляем место для альбомного A4 и полосы прокрутки. */
body:has(input:checked) iframe{zoom:tan(atan2(100vw,1144px))}
}
</style></head>
<body><header><nav aria-label="Скачать"><strong>Скачать</strong>
{{range .}}<a href="?download={{.}}" download>{{label .}}</a>{{end}}</nav>
<label><input type="checkbox">Вписать лист</label>
<span>При скачивании отчёт может рассчитаться заново. Данные могут отличаться от снимка.</span></header>
<iframe title="Отчёт" sandbox="allow-scripts" referrerpolicy="no-referrer" src="?content=html#prism-phone"></iframe></body></html>`))

func writePublicView(w http.ResponseWriter, formats []layout.Format) error {
	w.Header().Set(httplib.ContentType, "text/html; charset=utf-8")
	w.Header().
		Set(httplib.ContentSecurityPolicy, "default-src 'none'; frame-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")

	return publicView.Execute(w, formats)
}
