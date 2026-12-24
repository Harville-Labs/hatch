package control_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/control"
)

func TestAPreviewHostNamesOnePortOfOneWorkspace(t *testing.T) {
	p := control.Previews{Domain: "preview.example.com"}
	for host, want := range map[string]control.Preview{
		"3000-dev.preview.example.com":          {Workspace: "dev", Port: 3000},
		"80-my-app-2.PREVIEW.example.com":       {Workspace: "my-app-2", Port: 80},
		"dev.preview.example.com":               {},
		"0-dev.preview.example.com":             {},
		"080-dev.preview.example.com":           {},
		"65536-dev.preview.example.com":         {},
		"3000-.preview.example.com":             {},
		"-dev.preview.example.com":              {},
		"3000-a.b.preview.example.com":          {},
		"3000-dev.preview.example.com.evil":     {},
		"3000-dev.example.com":                  {},
		"evil.com#3000-dev.preview.example.com": {},
	} {
		got, err := p.Parse(host)
		if got != want || (want.Port == 0) != errors.Is(err, control.ErrPreviewHost) {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", host, got, err, want)
		}
	}
	if got := p.URL("dev"); got != "https://PORT-dev.preview.example.com" {
		t.Errorf("URL = %q", got)
	}
	if got := p.URL(strings.Repeat("a", 58)); got != "" {
		t.Errorf("a name too long for a host has URL %q", got)
	}
	if off := (control.Previews{}); off.Serves("3000-dev.") || off.URL("dev") != "" {
		t.Error("previews without a domain serve a host")
	}
}
