package swagger

import (
	"embed"
	"net/http"

	"aprol/contracts/openapi"
	swaggerFiles "github.com/swaggo/files/v2"
)

//go:embed index.html
var page embed.FS

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /swagger/{$}", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, page, "index.html")
	})
	mux.HandleFunc("GET /swagger/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, openapi.Files, "openapi.json")
	})

	for _, file := range []string{"swagger-ui-bundle.js", "swagger-ui.css", "favicon-32x32.png"} {
		mux.HandleFunc("GET /swagger/"+file, func(w http.ResponseWriter, r *http.Request) {
			http.ServeFileFS(w, r, swaggerFiles.FS, file)
		})
	}
}
