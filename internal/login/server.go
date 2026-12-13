package login

import (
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
		writeJSON(w, s.Status())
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
		writeJSON(w, s.Code(code))
	})
	return bearer(token, mux)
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
