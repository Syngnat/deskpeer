package lanshare

import (
	_ "embed"
	"net/http"
)

//go:embed web/index.html
var embeddedWebIndexHTML []byte

const webPageCSP = "default-src 'none'; base-uri 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src 'self' data:; form-action 'self'; frame-ancestors 'none'"

func defaultWebHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", webPageCSP)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(embeddedWebIndexHTML)
	})
}
