package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"aprol/backend/internal/apierror"
)

type userKey struct{}

func Current(ctx context.Context) User {
	user, _ := ctx.Value(userKey{}).(User)
	return user
}

func SetCookie(w http.ResponseWriter, r *http.Request, token string) {
	age := int(Lifetime.Seconds())
	if token == "" {
		age = -1
	}

	local := r.Host == "127.0.0.1:8080" || r.Host == "localhost:8080"
	http.SetCookie(w, &http.Cookie{
		Name: "aprol_session", Value: token, Path: "/api/", HttpOnly: true,
		Secure: r.TLS != nil || !local, SameSite: http.SameSiteStrictMode, MaxAge: age,
	})
}

func Failure(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrDenied) {
		apierror.Error{
			Status:  401,
			Code:    "UNAUTHORIZED",
			Message: "Требуется вход или неверны учётные данные.",
		}.Write(
			w,
		)

		return
	}

	apierror.Error{Status: 503, Code: "AUTH_UNAVAILABLE", Message: "Сервис авторизации недоступен."}.Write(w)
}

func Respond(w http.ResponseWriter, user User) {
	w.Header().Set("Content-Type", "application/json")

	if err := json.NewEncoder(w).Encode(user); err != nil {
		log.Print("failed to write user")
	}
}

func (s Store) Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		cookie, err := r.Cookie("aprol_session")
		if err != nil || len(cookie.Value) != 43 {
			Failure(w, ErrDenied)
			return
		}

		user, err := s.Lookup(r.Context(), cookie.Value)
		if err != nil {
			Failure(w, err)
			return
		}

		ctx := context.WithValue(r.Context(), userKey{}, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
