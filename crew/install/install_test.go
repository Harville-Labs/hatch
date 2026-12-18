package install

import (
	"strings"
	"testing"
)

func TestRenderPinsTheVersionAndHatch(t *testing.T) {
	got, err := Render("v0.21.0", "https://hatch.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "version='v0.21.0'") || !strings.Contains(got, "hatch='https://hatch.example.com'") {
		t.Error("the rendered script doesn't pin the version and hatch")
	}
}

func TestRenderRefusesValuesThatCouldEscapeTheirQuotes(t *testing.T) {
	for _, tc := range [][2]string{
		{"v1'; rm -rf ~; '", "https://h.example.com"},
		{"v1", "https://h.example.com/'$(id)'"},
		{"v1", "https://h.example.com/path"},
		{"", "https://h.example.com"},
	} {
		if _, err := Render(tc[0], tc[1]); err == nil {
			t.Errorf("Render(%q, %q) succeeded", tc[0], tc[1])
		}
	}
}
