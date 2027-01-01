package health

import (
	"log"
	"net/http"
)

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", handle)
}

func handle(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if _, err := w.Write([]byte(`{"status":"ok"}`)); err != nil {
		log.Print("failed to write health response")
	}
}
