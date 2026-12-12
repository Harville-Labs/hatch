package screen

import (
	"log/slog"
	"net/http"
)

// Port is where the desktop sidecar serves screenshots. The workspace
// NetworkPolicy lets only the hatch API reach it.
const Port = 8223

// Handler serves the whole screen as a PNG on GET /screenshot. It connects
// for each request, so it keeps working across a restart of the X server.
func Handler(display string, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /screenshot", func(w http.ResponseWriter, _ *http.Request) {
		c, err := Open(display)
		if err != nil {
			log.Warn("screenshot", "err", err)
			http.Error(w, err.Error(), http.StatusServiceUnavailable)
			return
		}
		defer c.Close()
		data, err := c.PNG(c.Screen())
		if err != nil {
			log.Warn("screenshot", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(data)
	})
	return mux
}
