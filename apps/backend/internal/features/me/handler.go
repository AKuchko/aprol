package me

import (
	"net/http"

	"aprol/backend/internal/auth"
)

func Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		auth.Respond(w, auth.Current(r.Context()))
	})
}
