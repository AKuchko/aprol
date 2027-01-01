package health

import "net/http"

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", handle)
}

func handle(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}
