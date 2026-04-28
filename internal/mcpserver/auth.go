package mcpserver

import (
	"crypto/subtle"
	"net/http"
	"strings"
)

// bearerAuth wraps next, requiring Authorization: Bearer <token>. If token
// is empty, the wrapper passes through unconditionally — the caller is
// responsible for checking that this is acceptable for its bind address.
func bearerAuth(token string, next http.Handler) http.Handler {
	if token == "" {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("Authorization")
		if !strings.HasPrefix(got, "Bearer ") {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		presented := strings.TrimPrefix(got, "Bearer ")
		if subtle.ConstantTimeCompare([]byte(presented), []byte(token)) != 1 {
			http.Error(w, "invalid bearer token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}
