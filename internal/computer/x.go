package computer

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os/exec"
	"strings"

	"github.com/Harville-Labs/hatch/internal/screen"
)

// X is the Desktop on an X display: it reads the screen over the X protocol
// and sends input with xdotool, connecting afresh for each call so it
// survives a restart of the display.
type X struct {
	Display string
}

func (x X) open() (*screen.Conn, error) { return screen.Open(x.Display) }

func (x X) Size(context.Context) (image.Point, error) {
	c, err := x.open()
	if err != nil {
		return image.Point{}, err
	}
	defer c.Close()
	return c.Size(), nil
}

func (x X) Pointer(context.Context) (image.Point, error) {
	c, err := x.open()
	if err != nil {
		return image.Point{}, err
	}
	defer c.Close()
	return c.Pointer()
}

func (x X) PNG(_ context.Context, r image.Rectangle) ([]byte, error) {
	c, err := x.open()
	if err != nil {
		return nil, err
	}
	defer c.Close()
	return c.PNG(r)
}

func (x X) Xdotool(ctx context.Context, args []string) error {
	cmd := exec.CommandContext(ctx, "xdotool", args...)
	cmd.Env = []string{"DISPLAY=" + x.Display}
	out, err := cmd.CombinedOutput()
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("xdotool is not installed; the stock workspace image has it, so add the xdotool package to an image you build")
	}
	if err != nil {
		return fmt.Errorf("xdotool %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}
