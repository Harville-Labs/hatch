package control_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Harville-Labs/hatch/internal/control"
)

func TestParseEnvSet(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"ANTHROPIC_API_KEY", nil},
		{"gh_token", nil},
		{"_PRIVATE", nil},
		{"SSHX", nil},
		{"", control.ErrEnvName},
		{"1PASSWORD", control.ErrEnvName},
		{"MY-KEY", control.ErrEnvName},
		{"A=B", control.ErrEnvName},
		{"KEY ", control.ErrEnvName},
		{"../etc", control.ErrEnvName},
		{strings.Repeat("A", control.MaxEnvName+1), control.ErrEnvName},
		{"PATH", control.ErrEnvReserved},
		{"LANG", control.ErrEnvReserved},
		{"HOME", control.ErrEnvReserved},
		{"DOCKER_HOST", control.ErrEnvReserved},
		{"DISPLAY", control.ErrEnvReserved},
		{"BASH_ENV", control.ErrEnvReserved},
		{"SSH_AUTH_SOCK", control.ErrEnvReserved},
		{"HATCH_IMAGE", control.ErrEnvReserved},
		{"hatch_env", control.ErrEnvReserved},
	}
	for _, c := range cases {
		got, err := control.ParseEnvSet(c.name, "v")
		if !errors.Is(err, c.err) {
			t.Errorf("ParseEnvSet(%q) err = %v; want %v", c.name, err, c.err)
		}
		if c.err == nil && got != c.name {
			t.Errorf("ParseEnvSet(%q) = %q", c.name, got)
		}
	}
}

func TestParseEnvSetBoundsTheValue(t *testing.T) {
	for value, want := range map[string]error{
		"":                                       nil,
		"sk-ant-123\nwith a second line":         nil,
		strings.Repeat("x", control.MaxEnvValue): nil,
		strings.Repeat("x", control.MaxEnvValue+1): control.ErrEnvValue,
		"a\x00b": control.ErrEnvValue,
	} {
		if _, err := control.ParseEnvSet("TOKEN", value); !errors.Is(err, want) {
			t.Errorf("ParseEnvSet(TOKEN, %.20q) = %v; want %v", value, err, want)
		}
	}
}

func TestAReservedNameMayBeRemovedButNotSet(t *testing.T) {
	if _, err := control.ParseEnvName("PATH"); err != nil {
		t.Errorf("ParseEnvName(PATH) = %v; an administrator may have set it, so its owner may remove it", err)
	}
	if _, err := control.ParseEnvName("MY-KEY"); !errors.Is(err, control.ErrEnvName) {
		t.Errorf("ParseEnvName(MY-KEY) = %v; want ErrEnvName", err)
	}
}
