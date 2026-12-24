package api

import (
	"io/fs"
	"net/http"
	"strings"
)

const contentPolicy = "default-src 'self'; script-src 'self' https://telegram.org; style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; " +
	"frame-ancestors 'self' https://web.telegram.org https://*.telegram.org"

// webApp віддає зібраний Mini App. Невідомі адреси відкривають index.html: сторінки перемикає сам застосунок.
func webApp(files fs.FS) http.Handler {
	static := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", contentPolicy)
		if strings.HasPrefix(r.URL.Path, "assets/") {
			// Назва файлу містить хеш вмісту, тому його можна кешувати назавжди.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			static.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		if info, err := fs.Stat(files, r.URL.Path); err != nil || info.IsDir() {
			http.ServeFileFS(w, r, files, "index.html")
			return
		}
		static.ServeHTTP(w, r)
	})
}
