package logout

import (
	"net/http"

	"aprol/backend/internal/auth"
)

func Register(mux *http.ServeMux, store auth.Store) {
	mux.HandleFunc("POST /api/v1/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("aprol_session")
		if err != nil {
			auth.Failure(w, auth.ErrDenied)
			return
		}

		if err := store.Logout(r.Context(), cookie.Value); err != nil {
			auth.Failure(w, err)
			return
		}

		auth.SetCookie(w, r, "")
		w.WriteHeader(http.StatusNoContent)
	})
}
