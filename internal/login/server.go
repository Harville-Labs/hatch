package login

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
)

// Handler serves s's Status on GET / and takes a code on POST /code, for a
// caller with the token only.
func Handler(s *Session, token string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) {
		writeStatus(w, s.Status())
	})
	mux.HandleFunc("POST /code", func(w http.ResponseWriter, r *http.Request) {
		var in CodeInput
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, MaxCode+64)).Decode(&in); err != nil {
			http.Error(w, `the body must be {"code": "<code>"}`, http.StatusBadRequest)
			return
		}
		code, err := ParseCode(in.Code)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeStatus(w, s.Code(code))
	})
	want := []byte("Bearer " + token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), want) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func writeStatus(w http.ResponseWriter, st Status) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(st)
}

// Logout empties the login file in place. The file is bound by subPath into
// every workspace of the User, which keeps reading the same inode, so it is
// never removed or replaced.
func Logout(path string) error {
	if err := os.Truncate(path, 0); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("empty the login file %s: %w", path, err)
	}
	return nil
}
