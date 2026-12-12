// Package login is hatch-login, which runs an agent CLI's login command in a
// User's login pod, and the wire format the hatch API reads from it.
package login

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

const (
	Port       = 8224
	MaxCode    = 4 << 10
	maxURL     = 4 << 10
	maxMessage = 512
)

type State string

const (
	Pending  State = "pending"
	LoggedIn State = "loggedIn"
	Failed   State = "failed"
)

// Status is what hatch-login answers on Port. URL is the authorize URL, once
// the CLI has printed it; Message is the CLI's answer to a code it refused.
type Status struct {
	State   State  `json:"state"`
	URL     string `json:"url,omitempty"`
	Message string `json:"message,omitempty"`
}

type CodeInput struct {
	Code string `json:"code"`
}

var (
	ErrCode   = fmt.Errorf("the code must be the one line the sign-in page showed, at most %d KiB", MaxCode>>10)
	ErrStatus = errors.New("the login pod's answer is not a login status")
)

// ParseCode trims the pasted code and refuses one that would end the line
// early or isn't text.
func ParseCode(code string) (string, error) {
	code = strings.TrimSpace(code)
	if code == "" || len(code) > MaxCode || strings.IndexFunc(code, unicode.IsControl) >= 0 {
		return "", ErrCode
	}
	return code, nil
}

// ParseStatus checks a status from a login pod, which the API treats as
// hostile: a state from the table, an https URL or none, and a short message.
func ParseStatus(s Status) (Status, error) {
	switch s.State {
	case Pending, LoggedIn, Failed:
	default:
		return Status{}, fmt.Errorf("%w: state %q", ErrStatus, s.State)
	}
	if s.URL != "" {
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || len(s.URL) > maxURL || strings.IndexFunc(s.URL, unicode.IsControl) >= 0 {
			return Status{}, fmt.Errorf("%w: the URL isn't an https URL", ErrStatus)
		}
	}
	if len(s.Message) > maxMessage || strings.IndexFunc(s.Message, unicode.IsControl) >= 0 {
		return Status{}, fmt.Errorf("%w: the message isn't one short line", ErrStatus)
	}
	return s, nil
}

// Redact removes each code from line, so a CLI that echoes what it was given
// can't put the code in an answer.
func Redact(line string, codes ...string) string {
	for _, code := range codes {
		if code != "" {
			line = strings.ReplaceAll(line, code, "[code]")
		}
	}
	return line
}
