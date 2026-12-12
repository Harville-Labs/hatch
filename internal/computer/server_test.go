package computer_test

import (
	"context"
	"image"
	"slices"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Harville-Labs/hatch/internal/computer"
)

type fakeDesktop struct {
	ran      [][]string
	captured []image.Rectangle
}

func (f *fakeDesktop) Size(context.Context) (image.Point, error)    { return screenSize, nil }
func (f *fakeDesktop) Pointer(context.Context) (image.Point, error) { return image.Pt(7, 9), nil }
func (f *fakeDesktop) PNG(_ context.Context, r image.Rectangle) ([]byte, error) {
	f.captured = append(f.captured, r)
	return []byte("\x89PNG"), nil
}
func (f *fakeDesktop) Xdotool(_ context.Context, args []string) error {
	f.ran = append(f.ran, args)
	return nil
}

func call(t *testing.T, d computer.Desktop, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	ctx := context.Background()
	server := computer.NewServer("test", d)
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	if _, err := server.Connect(ctx, serverTransport, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test"}, nil).Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	res, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "computer", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestScreenshotReturnsAPNGImage(t *testing.T) {
	d := &fakeDesktop{}
	res := call(t, d, map[string]any{"action": "zoom", "region": []int{0, 0, 10, 10}})
	if res.IsError || len(res.Content) != 2 {
		t.Fatalf("result = %+v", res)
	}
	img, ok := res.Content[1].(*mcp.ImageContent)
	if !ok || img.MIMEType != "image/png" || string(img.Data) != "\x89PNG" {
		t.Fatalf("content = %+v, want the PNG", res.Content[1])
	}
	if !slices.Equal(d.captured, []image.Rectangle{image.Rect(0, 0, 10, 10)}) {
		t.Fatalf("captured %v", d.captured)
	}
}

func TestInputActionsRunXdotoolAndCursorPositionReportsThePointer(t *testing.T) {
	d := &fakeDesktop{}
	if res := call(t, d, map[string]any{"action": "key", "text": "ctrl+shift+t"}); res.IsError {
		t.Fatalf("key failed: %+v", res.Content)
	}
	if len(d.ran) != 1 || d.ran[0][0] != "key" {
		t.Fatalf("ran %q", d.ran)
	}
	res := call(t, d, map[string]any{"action": "cursor_position"})
	if text := res.Content[0].(*mcp.TextContent).Text; text != `{"x":7,"y":9}` {
		t.Fatalf("cursor_position = %s", text)
	}
}

func TestABadCallIsAToolErrorThatRunsNothing(t *testing.T) {
	d := &fakeDesktop{}
	res := call(t, d, map[string]any{"action": "key", "text": "--help"})
	if !res.IsError || len(d.ran) != 0 {
		t.Fatalf("result %+v, ran %q", res, d.ran)
	}
}
