package computer

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Desktop is the display the tool drives.
type Desktop interface {
	Size(ctx context.Context) (image.Point, error)
	Pointer(ctx context.Context) (image.Point, error)
	PNG(ctx context.Context, r image.Rectangle) ([]byte, error)
	Xdotool(ctx context.Context, args []string) error
}

type Position struct {
	X int `json:"x"`
	Y int `json:"y"`
}

func NewServer(version string, d Desktop) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "hatch-computer", Version: version}, &mcp.ServerOptions{
		Instructions: "See and drive this hatch workspace's desktop, the X display GUI apps started in the workspace open on. " +
			"Take a screenshot first to see the screen and its size; coordinates are screen pixels from the top left.",
	})
	mcp.AddTool(server, &mcp.Tool{
		Name: "computer",
		Description: "Use the workspace desktop's mouse, keyboard and screen. Actions: " + strings.Join(Actions(), ", ") + ". " +
			"screenshot returns the screen as a PNG and zoom returns region [x0, y0, x1, y1] of it at full resolution. " +
			"Clicks and scroll act at coordinate, or where the pointer is without one, holding the modifier keys in text. " +
			"key presses xdotool key names or chords such as ctrl+shift+t; hold_key holds them for duration seconds; type types text. " +
			"Every other action returns once it's done: take a screenshot to see its effect.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: boolPtr(true), OpenWorldHint: boolPtr(false)},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, any, error) {
		return Do(ctx, d, in)
	})
	return server
}

func boolPtr(b bool) *bool { return &b }

// Do carries out one call of the computer tool on d.
func Do(ctx context.Context, d Desktop, in Input) (*mcp.CallToolResult, any, error) {
	size, err := d.Size(ctx)
	if err != nil {
		return nil, nil, err
	}
	step, err := Plan(in, size)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case !step.Capture.Empty():
		data, err := d.PNG(ctx, step.Capture)
		if err != nil {
			return nil, nil, err
		}
		return &mcp.CallToolResult{Content: []mcp.Content{
			&mcp.TextContent{Text: fmt.Sprintf("region %d,%d to %d,%d of a %dx%d screen", step.Capture.Min.X, step.Capture.Min.Y, step.Capture.Max.X, step.Capture.Max.Y, size.X, size.Y)},
			&mcp.ImageContent{Data: data, MIMEType: "image/png"},
		}}, nil, nil
	case step.Pointer:
		p, err := d.Pointer(ctx)
		if err != nil {
			return nil, nil, err
		}
		pos, _ := json.Marshal(Position{X: p.X, Y: p.Y})
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(pos)}}}, Position{X: p.X, Y: p.Y}, nil
	case step.Wait > 0:
		select {
		case <-ctx.Done():
			return nil, nil, ctx.Err()
		case <-time.After(step.Wait):
		}
	default:
		if err := d.Xdotool(ctx, step.Xdotool); err != nil {
			return nil, nil, err
		}
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: in.Action + " done"}}}, nil, nil
}
