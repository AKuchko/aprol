package health

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))

	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/json" ||
		w.Body.String() != `{"status":"ok"}` {
		t.Fatalf("unexpected response: %d %v %s", w.Code, w.Header(), w.Body)
	}
}

func TestRejectPost(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux)

	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/health", nil))

	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /health: got %d, want 405", w.Code)
	}
}
