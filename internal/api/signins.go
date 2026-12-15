package api

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"

	agentsv1beta1 "sigs.k8s.io/agent-sandbox/api/v1beta1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/sandbox"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

var (
	ErrNoSignInServer  = errors.New("it has no sign-in server: its Remote Control was turned on before hatch could sign harnesses in from the web. Save its Remote Control again in the edit form, which restarts it, or sign in over SSH")
	ErrNoRemoteControl = errors.New("it doesn't run Remote Control for that harness; turn it on in the edit form first")
	ErrSignInStarting  = errors.New("it is still starting; this page checks again in a few seconds")
)

// SignIn is one harness's sign-in in a workspace. Shared is set when its
// login is the User's shared one, which signs every workspace in and out at
// once. Web is set when hatch can run its sign-in from the web; otherwise
// the owner signs in over SSH or sets a provider key. Pairs is set when the
// owner pairs each device with a one-time link from PairDevice.
type SignIn struct {
	Harness           string         `json:"harness"`
	SignedIn          login.SignedIn `json:"signedIn"`
	RemoteControl     string         `json:"remoteControl,omitempty"`
	RemoteControlURL  string         `json:"remoteControlUrl,omitempty"`
	RemoteControlName string         `json:"remoteControlName,omitempty"`
	App               string         `json:"app,omitempty"`
	Login             *login.Status  `json:"login,omitempty"`
	Shared            bool           `json:"shared"`
	Web               bool           `json:"web"`
	Pairs             bool           `json:"pairs"`
}

type SignIns struct {
	SignIns []SignIn `json:"signIns"`
}

type signInTarget struct {
	sb    *agentsv1beta1.Sandbox
	addr  netip.AddrPort
	token string
}

// SignIns reports each Remote Control harness of the caller's workspace:
// whether the workspace holds its login, however it got there, and the
// sign-in hatch is running for it.
func (s *Service) SignIns(ctx context.Context, caller workspace.Name, in control.NameInput) (SignIns, error) {
	t, err := s.signInTarget(ctx, caller, in.Name)
	if err != nil {
		return SignIns{}, err
	}
	st, err := s.SignInAgent.Status(ctx, t.addr, t.token)
	if err != nil {
		return SignIns{}, unreachable(err)
	}
	enabled := control.RemoteControlOf(t.sb)
	out := SignIns{SignIns: make([]SignIn, 0, len(st.Harnesses))}
	for _, h := range st.Harnesses {
		if !slices.Contains(enabled, h.Harness) || slices.ContainsFunc(out.SignIns, func(v SignIn) bool { return v.Harness == h.Harness }) {
			continue
		}
		v, err := s.signIn(ctx, caller, h)
		if err != nil {
			return SignIns{}, err
		}
		out.SignIns = append(out.SignIns, v)
	}
	return out, nil
}

// StartSignIn starts harness's sign-in: the User's shared login for a
// shareable harness when logins are on, and otherwise one in the workspace.
func (s *Service) StartSignIn(ctx context.Context, caller workspace.Name, in control.NameInput, harness string) (SignIn, error) {
	t, h, err := s.signInHarness(ctx, caller, in.Name, harness)
	if err != nil {
		return SignIn{}, err
	}
	if s.shared(h) {
		if _, err := s.StartLogin(ctx, caller, harness, LoginStartInput{}); err != nil {
			return SignIn{}, err
		}
		return s.harnessSignIn(ctx, caller, t, harness)
	}
	st, err := s.SignInAgent.Start(ctx, t.addr, t.token, harness)
	return s.answer(ctx, caller, harness, st, err)
}

// SendSignInCode gives harness's waiting sign-in the code its page showed.
// The code is never logged or returned.
func (s *Service) SendSignInCode(ctx context.Context, caller workspace.Name, in control.NameInput, harness string, code LoginCodeInput) (SignIn, error) {
	t, h, err := s.signInHarness(ctx, caller, in.Name, harness)
	if err != nil {
		return SignIn{}, err
	}
	if s.shared(h) {
		if _, err := s.SendLoginCode(ctx, caller, harness, code); err != nil {
			return SignIn{}, err
		}
		return s.harnessSignIn(ctx, caller, t, harness)
	}
	parsed, err := login.ParseCode(code.Code)
	if err != nil {
		return SignIn{}, err
	}
	st, err := s.SignInAgent.Code(ctx, t.addr, t.token, harness, parsed)
	if err != nil {
		return SignIn{}, scrubbed(unreachable(err), parsed)
	}
	if st.Login != nil {
		st.Login.Message = login.Redact(st.Login.Message, parsed)
		if st.Login.Message != "" && st.Login.State != login.LoggedIn {
			return SignIn{}, codeRefused(st.Login.Message)
		}
	}
	v, err := s.answer(ctx, caller, harness, st, nil)
	return v, scrubbed(err, parsed)
}

// SignOut removes harness's login from the workspace and stops its Remote
// Control, or empties the User's shared login, which signs every workspace
// out.
func (s *Service) SignOut(ctx context.Context, caller workspace.Name, in control.NameInput, harness string) (SignIn, error) {
	t, h, err := s.signInHarness(ctx, caller, in.Name, harness)
	if err != nil {
		return SignIn{}, err
	}
	if s.shared(h) {
		if _, err := s.Logout(ctx, caller, harness); err != nil {
			return SignIn{}, err
		}
		return s.harnessSignIn(ctx, caller, t, harness)
	}
	st, err := s.SignInAgent.Logout(ctx, t.addr, t.token, harness)
	return s.answer(ctx, caller, harness, st, err)
}

// RetryInstall has harness's supervisor try installing its CLI again, once
// it gave up.
func (s *Service) RetryInstall(ctx context.Context, caller workspace.Name, in control.NameInput, harness string) (SignIn, error) {
	t, _, err := s.signInHarness(ctx, caller, in.Name, harness)
	if err != nil {
		return SignIn{}, err
	}
	st, err := s.SignInAgent.RetryInstall(ctx, t.addr, t.token, harness)
	return s.answer(ctx, caller, harness, st, err)
}

// PairDevice asks harness's connected Remote Control server in the caller's
// workspace for a fresh one-time link to pair a phone or browser. The link
// is a credential: it goes only to the caller and is never logged.
func (s *Service) PairDevice(ctx context.Context, caller workspace.Name, in control.NameInput, harness string) (login.Pairing, error) {
	t, _, err := s.signInHarness(ctx, caller, in.Name, harness)
	if err != nil {
		return login.Pairing{}, err
	}
	p, err := s.SignInAgent.Pair(ctx, t.addr, t.token, harness)
	return p, unreachable(err)
}

func (s *Service) shared(h control.Harness) bool {
	return s.Config.Logins.Enabled && h.Shareable()
}

func (s *Service) signInTarget(ctx context.Context, caller workspace.Name, name string) (signInTarget, error) {
	sb, err := s.owned(ctx, caller, name)
	if err != nil {
		return signInTarget{}, err
	}
	if len(control.RemoteControlOf(sb)) == 0 {
		return signInTarget{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrNoRemoteControl)
	}
	if sb.Spec.OperatingMode == agentsv1beta1.SandboxOperatingModeSuspended {
		return signInTarget{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrNotRunning)
	}
	token := control.SignInToken(sb)
	if token == "" {
		return signInTarget{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrNoSignInServer)
	}
	ip, err := s.Fleet.PodIP(ctx, sb)
	if errors.Is(err, sandbox.ErrNoPod) {
		return signInTarget{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrSignInStarting)
	}
	if err != nil {
		return signInTarget{}, err
	}
	if !ip.IsValid() {
		return signInTarget{}, fmt.Errorf("workspace %s: %w", sb.Name, ErrSignInStarting)
	}
	return signInTarget{sb: sb, addr: netip.AddrPortFrom(ip, login.Port), token: token}, nil
}

func (s *Service) signInHarness(ctx context.Context, caller workspace.Name, name, harness string) (signInTarget, control.Harness, error) {
	t, err := s.signInTarget(ctx, caller, name)
	if err != nil {
		return signInTarget{}, "", err
	}
	if !slices.Contains(control.RemoteControlOf(t.sb), harness) {
		return signInTarget{}, "", fmt.Errorf("workspace %s, harness %q: %w", t.sb.Name, harness, ErrNoRemoteControl)
	}
	return t, control.Harness(harness), nil
}

// harnessSignIn reads one harness's sign-in from the workspace again, after a
// change to the User's shared login.
func (s *Service) harnessSignIn(ctx context.Context, caller workspace.Name, t signInTarget, harness string) (SignIn, error) {
	st, err := s.SignInAgent.Status(ctx, t.addr, t.token)
	if err != nil {
		return SignIn{}, unreachable(err)
	}
	for _, h := range st.Harnesses {
		if h.Harness == harness {
			return s.signIn(ctx, caller, h)
		}
	}
	return SignIn{}, fmt.Errorf("workspace %s, harness %q: %w", t.sb.Name, harness, ErrNoRemoteControl)
}

// signIn reports a harness the workspace answered for. A shared login's
// sign-in runs in the User's login pod, so its URL comes from there.
func (s *Service) signIn(ctx context.Context, caller workspace.Name, h login.HarnessStatus) (SignIn, error) {
	harness, _ := login.HarnessNamed(h.Harness)
	v := SignIn{
		Harness: h.Harness, SignedIn: h.SignedIn, Login: h.Login, Web: harness.Login != nil, Pairs: harness.Pairs,
		RemoteControl: h.RemoteControl, RemoteControlURL: h.RemoteControlURL, RemoteControlName: h.RemoteControlName, App: harness.App,
	}
	if !s.shared(control.Harness(h.Harness)) {
		return v, nil
	}
	v.Shared = true
	l, err := s.Config.ParseLogin(h.Harness)
	if err != nil {
		return SignIn{}, err
	}
	shared, err := s.viewLogin(ctx, caller, l, nil)
	if err != nil {
		return SignIn{}, err
	}
	v.Login = sharedStatus(shared)
	return v, nil
}

func sharedStatus(l control.LoginView) *login.Status {
	switch l.State {
	case control.LoginPending:
		return &login.Status{State: login.Pending, URL: l.URL}
	case control.LoginFailed:
		return &login.Status{State: login.Failed, Message: "the last sign-in didn't finish; start it again"}
	}
	return nil
}

// answer reports the workspace's answer about harness, which must be about
// harness.
func (s *Service) answer(ctx context.Context, caller workspace.Name, harness string, st login.HarnessStatus, err error) (SignIn, error) {
	if err != nil {
		return SignIn{}, unreachable(err)
	}
	if st.Harness != harness {
		return SignIn{}, fmt.Errorf("%w: it answered for another harness", ErrSignInPeer)
	}
	return s.signIn(ctx, caller, st)
}

// unreachable reports a sign-in server that doesn't answer as one that is
// still starting, as it is right after its workspace starts.
func unreachable(err error) error {
	if errors.Is(err, ErrSignInPeer) && errors.Is(err, errNoAnswer) {
		return ErrSignInStarting
	}
	return err
}

// scrubbed keeps code out of an error the API logs or returns: a refusal
// has it redacted, and any other error holding it is replaced.
func scrubbed(err error, code string) error {
	if err == nil {
		return nil
	}
	var r refusal
	if errors.As(err, &r) {
		return refusal(login.Redact(string(r), code))
	}
	if strings.Contains(err.Error(), code) {
		return fmt.Errorf("%w: its answer held the code", ErrSignInPeer)
	}
	return err
}
