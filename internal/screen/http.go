package screen

import (
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
)

const (
	// Port is where the desktop sidecar serves screenshots and the VNC
	// stream. The workspace NetworkPolicy lets only the hatch API reach it.
	Port = 8223
	// VNCPath carries a WebSocket to websockify, which listens on loopback
	// only and speaks to the VNC server, also on loopback.
	VNCPath = "/vnc"
	// Websockify is where the sidecar's websockify listens.
	Websockify = "127.0.0.1:6080"
)

// Handler serves the whole screen as a PNG on GET /screenshot, and passes a
// WebSocket on GET /vnc to websockify. It connects for each request, so it
// keeps working across a restart of the X server.
func Handler(display, websockify string, log *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	target := &url.URL{Scheme: "http", Host: websockify, Path: "/websockify"}
	mux.Handle("GET "+VNCPath, &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.Out.URL = target
			pr.Out.Host = target.Host
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			log.Warn("vnc stream", "err", err)
			http.Error(w, "the VNC server isn't reachable", http.StatusBadGateway)
		},
	})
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
