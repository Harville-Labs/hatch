// Command mcp is the end-to-end test's MCP client: it starts the given ssh
// command as a stdio MCP server, or connects to a Streamable HTTP endpoint
// with the bearer token in $HATCH_MCP_TOKEN, calls one tool, and prints its
// structured result as JSON. A tool error goes to stderr with exit status 1.
// The tool name "tools" prints each tool's annotations instead. A result with
// no structured content prints its text instead, and an image in it is written
// to the file $HATCH_MCP_IMAGE names.
//
// Usage: mcp <tool> <json-arguments> -- ssh -T ... hatch@<gateway>
//
//	mcp <tool> <json-arguments> --url http://127.0.0.1:<port>/mcp
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	var transport func(context.Context) mcp.Transport
	switch {
	case len(os.Args) >= 5 && os.Args[3] == "--":
		transport = func(ctx context.Context) mcp.Transport {
			return &mcp.CommandTransport{Command: exec.CommandContext(ctx, os.Args[4], os.Args[5:]...)}
		}
	case len(os.Args) == 5 && os.Args[3] == "--url":
		transport = func(context.Context) mcp.Transport {
			client := &http.Client{Transport: bearer(os.Getenv("HATCH_MCP_TOKEN"))}
			return &mcp.StreamableClientTransport{Endpoint: os.Args[4], HTTPClient: client}
		}
	default:
		fmt.Fprintln(os.Stderr, "usage: mcp <tool> <json-arguments> -- <ssh command...>\n       mcp <tool> <json-arguments> --url <endpoint>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2], transport); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	if b != "" {
		r.Header.Set("Authorization", "Bearer "+string(b))
	}
	return http.DefaultTransport.RoundTrip(r)
}

func run(tool, rawArgs string, transport func(context.Context) mcp.Transport) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "hatch-e2e", Version: "e2e"}, nil)
	session, err := client.Connect(ctx, transport(ctx), nil)
	if err != nil {
		return fmt.Errorf("connect: %w", err)
	}
	defer session.Close()
	if tool == "tools" {
		res, err := session.ListTools(ctx, nil)
		if err != nil {
			return err
		}
		annotations := map[string]*mcp.ToolAnnotations{}
		for _, t := range res.Tools {
			annotations[t.Name] = t.Annotations
		}
		return json.NewEncoder(os.Stdout).Encode(annotations)
	}
	var args map[string]any
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return fmt.Errorf("arguments must be a JSON object: %w", err)
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return err
	}
	if res.IsError {
		for _, c := range res.Content {
			if text, ok := c.(*mcp.TextContent); ok {
				fmt.Fprintln(os.Stderr, text.Text)
			}
		}
		os.Exit(1)
	}
	for _, c := range res.Content {
		switch c := c.(type) {
		case *mcp.ImageContent:
			if path := os.Getenv("HATCH_MCP_IMAGE"); path != "" {
				if err := os.WriteFile(path, c.Data, 0o644); err != nil {
					return err
				}
			}
		case *mcp.TextContent:
			if res.StructuredContent == nil {
				fmt.Println(c.Text)
			}
		}
	}
	if res.StructuredContent == nil {
		return nil
	}
	return json.NewEncoder(os.Stdout).Encode(res.StructuredContent)
}
