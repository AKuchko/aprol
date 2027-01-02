package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/joho/godotenv"

	"aprol/backend/internal/auth"
	"aprol/backend/internal/database"
)

func TestAuthBoundary(t *testing.T) {
	b := new(fakeBroker)
	h := routes(b, true, auth.Store{}, nil)

	for _, tc := range []struct{ method, path string }{
		{"GET", "/api/v1/engine"},
		{"GET", "/api/v1/engine/acc/uid"},
		{"PUT", "/api/v1/engine/acc/uid/target"},
		{"GET", "/api/v1/engine/acc/uid/events"},
		{"POST", "/api/v1/engine/acc/uid/stop"},
		{"GET", "/api/v1/engine/events"},
		{"POST", "/api/v1/engine/start"},
		{"POST", "/api/v1/engine/stop"},
		{"GET", "/api/v1/accounts"},
		{"POST", "/api/v1/orders?accountId=a"},
		{"GET", "/api/v1/orders?accountId=a"},
		{"GET", "/api/v1/orders/123?accountId=a"},
		{"DELETE", "/api/v1/orders/123?accountId=a"},
		{"GET", "/api/v1/shares"},
		{"POST", "/api/v1/accounts"},
		{"POST", "/api/v1/accounts/1/deposit"},
		{"DELETE", "/api/v1/accounts/1"},
		{"GET", "/api/v1/auth/me"},
		{"POST", "/api/v1/auth/logout"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))

		if w.Code != 401 || b.method != "" || !json.Valid(w.Body.Bytes()) {
			t.Errorf("%s: %d", tc.path, w.Code)
		}
	}

	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/auth/login", nil)
	r.Header.Set("Origin", "https://untrusted.example")
	h.ServeHTTP(w, r)

	if w.Code != 403 {
		t.Fatalf("cross-origin request returned %d", w.Code)
	}
}

func TestAuthPostgres(t *testing.T) {
	if os.Getenv("APROL_AUTH_TEST") != "1" {
		t.Skip("requires local PostgreSQL")
	}

	if err := godotenv.Load("../../.env"); err != nil {
		t.Fatal(err)
	}

	pool, err := database.Open(t.Context())
	if err != nil || pool == nil {
		t.Fatalf("database unavailable: %v", err)
	}
	defer pool.Close()

	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	defer func() {
		if err := tx.Rollback(context.Background()); err != nil {
			t.Error(err)
		}
	}()

	store := auth.Store{DB: tx}

	password := rand.Text()
	if err := store.CreateAdmin(t.Context(), "auth-test", []byte(password)); err != nil {
		t.Fatal(err)
	}

	if err := store.CreateAdmin(t.Context(), "second", []byte(password)); err == nil {
		t.Fatal("second owner accepted")
	}

	h := routes(new(fakeBroker), true, store, nil)
	request := func(method, path, body string, c *http.Cookie, want int) *httptest.ResponseRecorder {
		t.Helper()

		r := httptest.NewRequest(method, "http://127.0.0.1:8080/api/v1/"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")

		if c != nil {
			r.AddCookie(c)
		}

		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)

		if w.Code != want {
			t.Fatalf("%s: got %d, want %d", path, w.Code, want)
		}

		return w
	}
	request("POST", "auth/login", `{"username":"auth-test","password":"wrong"}`, nil, 401)

	login := func() *http.Cookie {
		w := request("POST", "auth/login", `{"username":"auth-test","password":"`+password+`"}`, nil, 200)

		c := w.Result().Cookies()[0]
		if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.MaxAge <= 0 {
			t.Fatal("invalid cookie attributes")
		}

		return c
	}
	c := login()
	request("GET", "auth/me", "", c, 200)
	request("GET", "accounts", "", c, 200)
	request("POST", "auth/logout", "", c, 204)
	request("GET", "auth/me", "", c, 401)
	c = login()

	if _, err := tx.Exec(t.Context(), `UPDATE aprol.sessions SET expires_at=now()-interval '1 second'
 WHERE user_id=(SELECT id FROM aprol.users WHERE username='auth-test')`); err != nil {
		t.Fatal(err)
	}

	request("GET", "auth/me", "", c, 401)
}
