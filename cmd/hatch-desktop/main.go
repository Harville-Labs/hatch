package main

import (
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/Harville-Labs/hatch/internal/screen"
)

func main() {
	listen := flag.String("listen", fmt.Sprintf(":%d", screen.Port), "address to serve screenshots on")
	display := flag.String("display", screen.Display, "X display to capture")
	flag.Parse()
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	server := &http.Server{Addr: *listen, Handler: screen.Handler(*display, log), ReadHeaderTimeout: 5 * time.Second}
	log.Info("serving screenshots", "addr", *listen, "display", *display)
	if err := server.ListenAndServe(); err != nil {
		log.Error("serve screenshots", "err", err)
		os.Exit(1)
	}
}
