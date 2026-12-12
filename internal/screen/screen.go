// Package screen reads a workspace desktop's X display: its size, the pointer,
// and its pixels.
package screen

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Display is the workspace desktop: the sidecar's Xvnc serves display :0 on a
// socket in the emptyDir both containers mount at /tmp/.X11-unix.
const Display = ":0"

var ErrFormat = errors.New("the display's pixel format isn't 24-bit color in 32-bit pixels")

type Conn struct {
	x    *xgb.Conn
	root xproto.Window
	size image.Point
	bpp  byte
}

func Open(display string) (*Conn, error) {
	x, err := xgb.NewConnDisplay(display)
	if err != nil {
		return nil, fmt.Errorf("connect to X display %s: %w; is the workspace's desktop running?", display, err)
	}
	setup := xproto.Setup(x)
	root := setup.DefaultScreen(x)
	c := &Conn{x: x, root: root.Root, size: image.Pt(int(root.WidthInPixels), int(root.HeightInPixels))}
	for _, f := range setup.PixmapFormats {
		if f.Depth == root.RootDepth {
			c.bpp = f.BitsPerPixel
		}
	}
	if root.RootDepth != 24 || c.bpp != 32 {
		x.Close()
		return nil, fmt.Errorf("%w: depth %d, %d bits per pixel", ErrFormat, root.RootDepth, c.bpp)
	}
	return c, nil
}

func (c *Conn) Close() { c.x.Close() }

func (c *Conn) Size() image.Point { return c.size }

func (c *Conn) Pointer() (image.Point, error) {
	p, err := xproto.QueryPointer(c.x, c.root).Reply()
	if err != nil {
		return image.Point{}, fmt.Errorf("query the pointer: %w", err)
	}
	return image.Pt(int(p.RootX), int(p.RootY)), nil
}

// Capture returns the pixels of r, which must lie on the screen.
func (c *Conn) Capture(r image.Rectangle) (*image.RGBA, error) {
	if r.Empty() || !r.In(image.Rectangle{Max: c.size}) {
		return nil, fmt.Errorf("region %v is not inside the %dx%d screen", r, c.size.X, c.size.Y)
	}
	img, err := xproto.GetImage(c.x, xproto.ImageFormatZPixmap, xproto.Drawable(c.root),
		int16(r.Min.X), int16(r.Min.Y), uint16(r.Dx()), uint16(r.Dy()), 0xffffffff).Reply()
	if err != nil {
		return nil, fmt.Errorf("read the screen: %w", err)
	}
	return FromBGRX(img.Data, r.Dx(), r.Dy())
}

// FromBGRX converts the X server's little-endian 32-bit pixels, blue first, to RGBA.
func FromBGRX(data []byte, w, h int) (*image.RGBA, error) {
	if len(data) != w*h*4 {
		return nil, fmt.Errorf("%w: got %d bytes for %dx%d", ErrFormat, len(data), w, h)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(data); i += 4 {
		out.Pix[i], out.Pix[i+1], out.Pix[i+2], out.Pix[i+3] = data[i+2], data[i+1], data[i], 0xff
	}
	return out, nil
}

// PNG captures r and encodes it, compressed for speed over size.
func (c *Conn) PNG(r image.Rectangle) ([]byte, error) {
	img, err := c.Capture(r)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Screen is the whole screen's rectangle.
func (c *Conn) Screen() image.Rectangle { return image.Rectangle{Max: c.size} }
