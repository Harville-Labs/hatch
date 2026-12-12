// Command mcp is the end-to-end test's MCP client: it starts the given ssh
// command as a stdio MCP server, calls one tool, and prints its structured
// result as JSON. A tool error goes to stderr with exit status 1. The tool
// name "tools" prints each tool's annotations instead.
//
// Usage: mcp <tool> <json-arguments> -- ssh -T ... hatch@<gateway>
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func main() {
	if len(os.Args) < 5 || os.Args[3] != "--" {
		fmt.Fprintln(os.Stderr, "usage: mcp <tool> <json-arguments> -- <ssh command...>")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2], os.Args[4:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(tool, rawArgs string, command []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "hatch-e2e", Version: "e2e"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: exec.CommandContext(ctx, command[0], command[1:]...)}, nil)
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
	return json.NewEncoder(os.Stdout).Encode(res.StructuredContent)
}
