package login

import (
	"mime"
	"net/http"
	"time"

	"golang.org/x/time/rate"

	"aprol/backend/internal/apierror"
	"aprol/backend/internal/auth"
	"aprol/backend/internal/httpapi"
)

func Register(mux *http.ServeMux, store auth.Store) {
	limiter := rate.NewLimiter(rate.Every(12*time.Second), 5)

	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		var input struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}

		media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if media != "application/json" || httpapi.Decode(r, &input) != nil || input.Username == "" ||
			input.Password == "" {
			apierror.Error{
				Status:  400,
				Code:    "INVALID_REQUEST",
				Message: "Укажите username и password в JSON.",
			}.Write(
				w,
			)

			return
		}

		if !limiter.Allow() {
			apierror.Error{Status: 429, Code: "LOGIN_LIMIT", Message: "Слишком много попыток входа."}.Write(w)
			return
		}

		user, token, err := store.Login(r.Context(), input.Username, input.Password)
		if err != nil {
			auth.Failure(w, err)
			return
		}

		auth.SetCookie(w, r, token)
		auth.Respond(w, user)
	})
}
