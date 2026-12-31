// Package login is hatch-login, which runs an agent CLI's login command in a
// User's login pod, and the wire format the hatch API reads from it.
package login

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/Harville-Labs/hatch/internal/idle"
)

const (
	Port = 8224
	// SignInTokenEnv is the bearer token a workspace's sign-in server takes.
	SignInTokenEnv = "HATCH_SIGNIN_TOKEN"
	MaxCode        = 4 << 10
	maxURL         = 4 << 10
	maxMessage     = 512
)

type State string

const (
	Pending  State = "pending"
	LoggedIn State = "loggedIn"
	Failed   State = "failed"
)

// Status is what hatch-login answers on Port. URL is the authorize URL, once
// the CLI has printed it; UserCode is the one-time code a device sign-in
// shows, to enter at URL; Message is the CLI's answer to a code it refused;
// Account is the account a forge was linked as.
type Status struct {
	State    State  `json:"state"`
	URL      string `json:"url,omitempty"`
	UserCode string `json:"userCode,omitempty"`
	Message  string `json:"message,omitempty"`
	Account  string `json:"account,omitempty"`
}

type CodeInput struct {
	Code string `json:"code"`
}

var (
	userCode    = regexp.MustCompile(`^[A-Za-z0-9-]{4,32}$`)
	machineName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
)

var (
	ErrCode   = fmt.Errorf("the code must be the one line the sign-in page showed, at most %d KiB", MaxCode>>10)
	ErrStatus = errors.New("the login pod or workspace answered with something that isn't a sign-in status")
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
	if s.URL != "" && !httpsURL(s.URL) {
		return Status{}, fmt.Errorf("%w: the URL isn't an https URL", ErrStatus)
	}
	if s.UserCode != "" && !userCode.MatchString(s.UserCode) {
		return Status{}, fmt.Errorf("%w: the user code isn't a short code", ErrStatus)
	}
	if s.Account != "" && !ValidAccount(s.Account) {
		return Status{}, fmt.Errorf("%w: the account isn't a username", ErrStatus)
	}
	if len(s.Message) > maxMessage || strings.IndexFunc(s.Message, unicode.IsControl) >= 0 {
		return Status{}, fmt.Errorf("%w: the message isn't one short line", ErrStatus)
	}
	return s, nil
}

func httpsURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && len(s) <= maxURL && strings.IndexFunc(s, unicode.IsControl) < 0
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

// ParseHarnessStatus checks one harness's sign-in from a workspace, which the
// API treats as hostile: a harness hatch knows, a sign-in state from the
// table and a login that passes ParseStatus. It drops a Remote Control state
// not in idle.RemoteControlStates, such as an older image's waiting-install, a
// link that doesn't start with the harness's Link, a name that isn't short,
// and a message ParseReason drops, or one of a harness that didn't fail, so one odd field doesn't hide the rest of the workspace's sign-ins.
func ParseHarnessStatus(s HarnessStatus) (HarnessStatus, error) {
	h, ok := HarnessNamed(s.Harness)
	if !ok {
		return HarnessStatus{}, fmt.Errorf("%w: harness %q", ErrStatus, s.Harness)
	}
	switch s.SignedIn {
	case Yes, No, Unknown:
	default:
		return HarnessStatus{}, fmt.Errorf("%w: signedIn %q", ErrStatus, s.SignedIn)
	}
	if !slices.Contains(idle.RemoteControlStates, s.RemoteControl) {
		s.RemoteControl = ""
	}
	if h.Link == "" || !httpsURL(s.RemoteControlURL) || !underLink(s.RemoteControlURL, h.Link) {
		s.RemoteControlURL = ""
	}
	if !machineName.MatchString(s.RemoteControlName) {
		s.RemoteControlName = ""
	}
	if s.RemoteControl == failing {
		s.RemoteControlMessage = ParseReason(s.RemoteControlMessage)
	} else {
		s.RemoteControlMessage = ""
	}
	if s.Login != nil {
		l, err := ParseStatus(*s.Login)
		if err != nil {
			return HarnessStatus{}, err
		}
		s.Login = &l
	}
	return s, nil
}

var linkRest = regexp.MustCompile(`^([/?#][A-Za-z0-9._~:/?#=&%-]*)?$`)

func underLink(s, link string) bool {
	rest, ok := strings.CutPrefix(s, link)
	return ok && linkRest.MatchString(rest)
}

// ParseWorkspaceStatus checks each harness with ParseHarnessStatus.
func ParseWorkspaceStatus(s WorkspaceStatus) (WorkspaceStatus, error) {
	if len(s.Harnesses) > len(Harnesses) {
		return WorkspaceStatus{}, fmt.Errorf("%w: %d harnesses", ErrStatus, len(s.Harnesses))
	}
	for i, h := range s.Harnesses {
		parsed, err := ParseHarnessStatus(h)
		if err != nil {
			return WorkspaceStatus{}, err
		}
		s.Harnesses[i] = parsed
	}
	return s, nil
}
