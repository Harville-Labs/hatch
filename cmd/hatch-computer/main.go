package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/internal/computer"
	"github.com/Harville-Labs/hatch/internal/screen"
)

var version = "dev"

func main() {
	display := flag.String("display", screen.Display, "X display to drive")
	flag.Usage = func() {
		fmt.Fprintln(flag.CommandLine.Output(), "usage: hatch-computer [flags]")
		fmt.Fprintln(flag.CommandLine.Output(), "Serves the computer tool over MCP on stdin and stdout: screenshots, mouse and keyboard on the workspace desktop.")
		flag.PrintDefaults()
	}
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	server := computer.NewServer(version, computer.X{Display: *display})
	if err := server.Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
