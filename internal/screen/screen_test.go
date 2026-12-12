package screen_test

import (
	"errors"
	"image/color"
	"testing"

	"github.com/Harville-Labs/hatch/internal/screen"
)

func TestFromBGRXSwapsBlueAndRedAndMakesPixelsOpaque(t *testing.T) {
	img, err := screen.FromBGRX([]byte{1, 2, 3, 0, 10, 20, 30, 99}, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got := img.RGBAAt(0, 0); got != (color.RGBA{3, 2, 1, 255}) {
		t.Fatalf("pixel 0 = %v", got)
	}
	if got := img.RGBAAt(1, 0); got != (color.RGBA{30, 20, 10, 255}) {
		t.Fatalf("pixel 1 = %v", got)
	}
	if _, err := screen.FromBGRX([]byte{1, 2, 3}, 1, 1); !errors.Is(err, screen.ErrFormat) {
		t.Fatalf("short data: %v", err)
	}
}
