package api

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/login"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

const logoutWait = 2 * time.Minute

var (
	ErrNoPendingLogin  = errors.New("no login is waiting for a code: start one, open its URL, and send the code the sign-in page shows")
	ErrLogout          = errors.New("the logout pod didn't finish; try again")
	ErrLinkedElsewhere = errors.New("it is linked at another host; sign out first, then link the new host")
)

// LoginPods runs the caller's login and model probe Jobs, and records a
// login's outcome on the caller's login claim.
type LoginPods interface {
	Job(ctx context.Context, name string) (*batchv1.Job, error)
	CreateJob(ctx context.Context, job *batchv1.Job) (*batchv1.Job, error)
	DeleteJob(ctx context.Context, job *batchv1.Job) error
	AwaitJob(ctx context.Context, name string, done func(*batchv1.Job) bool) error
	PodIP(ctx context.Context, job *batchv1.Job) (netip.Addr, error)
	Message(ctx context.Context, job *batchv1.Job) (string, error)
	Claim(ctx context.Context, name string) (*corev1.PersistentVolumeClaim, error)
	Record(ctx context.Context, claim string, annotations map[string]string) error
}

type LoginList struct {
	Logins []control.LoginView `json:"logins"`
}

type LoginCodeInput struct {
	Code string `json:"code"`
}

// LoginStartInput names the host a forge links at; empty means its default.
type LoginStartInput struct {
	Host string `json:"host"`
}

// codeRefused is the CLI's own answer to a code it didn't accept.
type codeRefused string

func (c codeRefused) Error() string { return string(c) }

func (s *Service) Logins(ctx context.Context, caller workspace.Name) (LoginList, error) {
	if !s.Config.Logins.Enabled {
		return LoginList{}, control.ErrLoginsOff
	}
	claim, err := s.LoginPods.Claim(ctx, control.LoginClaim(caller))
	if err != nil {
		return LoginList{}, err
	}
	list := LoginList{Logins: make([]control.LoginView, 0, len(control.SharedLogins))}
	for _, l := range control.SharedLogins {
		v, err := s.viewLogin(ctx, caller, l, claim)
		if err != nil {
			return LoginList{}, err
		}
		list.Logins = append(list.Logins, v)
	}
	return list, nil
}

// StartLogin starts a login pod for the caller, or returns the pending one. A
// forge links at in.Host, or with no host at the one it is linked at.
func (s *Service) StartLogin(ctx context.Context, caller workspace.Name, harness string, in LoginStartInput) (control.LoginView, error) {
	l, err := s.Config.ParseLogin(harness)
	if err != nil {
		return control.LoginView{}, err
	}
	var host string
	if l.IsForge() {
		if host, err = l.Forge.ParseHost(in.Host); err != nil {
			return control.LoginView{}, err
		}
	}
	defer s.lock(caller)()
	job, err := s.loginJob(ctx, caller, l)
	if err != nil {
		return control.LoginView{}, err
	}
	claim, err := s.LoginPods.Claim(ctx, control.LoginClaim(caller))
	if err != nil {
		return control.LoginView{}, err
	}
	linked := ""
	if control.ViewLogin(l, claim, nil, nil).State != control.LoginNone {
		linked = control.LinkedHost(l, claim)
	}
	if linked != "" && strings.TrimSpace(in.Host) == "" {
		host = linked
	}
	if pending(job, control.LogIn) && control.LoginHost(job) == host {
		return s.viewLogin(ctx, caller, l, claim)
	}
	if linked != "" && linked != host {
		return control.LoginView{}, fmt.Errorf("%s: %w", l.Forge.Label, ErrLinkedElsewhere)
	}
	created, err := s.replaceLoginJob(ctx, caller, l, job, control.LogIn, host)
	if err != nil {
		return control.LoginView{}, err
	}
	return control.ViewLogin(l, claim, created, nil), nil
}

// SendLoginCode gives the caller's pending login the code the sign-in page
// showed. The code is never logged or returned.
func (s *Service) SendLoginCode(ctx context.Context, caller workspace.Name, harness string, in LoginCodeInput) (control.LoginView, error) {
	l, err := s.Config.ParseLogin(harness)
	if err != nil {
		return control.LoginView{}, err
	}
	code, err := login.ParseCode(in.Code)
	if err != nil {
		return control.LoginView{}, err
	}
	job, err := s.loginJob(ctx, caller, l)
	if err != nil {
		return control.LoginView{}, err
	}
	if !pending(job, control.LogIn) {
		return control.LoginView{}, ErrNoPendingLogin
	}
	ip, err := s.LoginPods.PodIP(ctx, job)
	if err != nil {
		return control.LoginView{}, err
	}
	if !ip.IsValid() {
		return control.LoginView{}, ErrNoPendingLogin
	}
	st, err := s.LoginAgent.Code(ctx, netip.AddrPortFrom(ip, login.Port), control.LoginToken(job), code)
	if err != nil {
		return control.LoginView{}, err
	}
	if st.State == login.Pending {
		if st.Message == "" {
			return control.ViewLogin(l, nil, job, &st), nil
		}
		return control.LoginView{}, codeRefused(login.Redact(st.Message, code))
	}
	v, err := s.settleLogin(ctx, caller, l, job, st)
	if err != nil || st.State == login.LoggedIn {
		return v, err
	}
	return control.LoginView{}, codeRefused(login.Redact(st.Message, code))
}

// Logout empties the caller's shared login file with a logout pod, or signs
// a forge out of the host it is linked at, and waits for it.
func (s *Service) Logout(ctx context.Context, caller workspace.Name, harness string) (control.LoginView, error) {
	l, err := s.Config.ParseLogin(harness)
	if err != nil {
		return control.LoginView{}, err
	}
	defer s.lock(caller)()
	job, err := s.loginJob(ctx, caller, l)
	if err != nil {
		return control.LoginView{}, err
	}
	var host string
	if l.IsForge() {
		claim, err := s.LoginPods.Claim(ctx, control.LoginClaim(caller))
		if err != nil {
			return control.LoginView{}, err
		}
		if host = control.LinkedHost(l, claim); host == "" {
			host = l.Forge.DefaultHost
		}
	}
	created, err := s.replaceLoginJob(ctx, caller, l, job, control.LogOut, host)
	if err != nil {
		return control.LoginView{}, err
	}
	wait, cancel := context.WithTimeout(ctx, logoutWait)
	defer cancel()
	if err := s.LoginPods.AwaitJob(wait, created.Name, control.JobFinished); err != nil {
		return control.LoginView{}, errors.Join(ErrLogout, ctx.Err())
	}
	done, err := s.LoginPods.Job(ctx, created.Name)
	if err != nil {
		return control.LoginView{}, err
	}
	if done == nil || done.UID != created.UID || done.Status.Succeeded == 0 {
		return control.LoginView{}, ErrLogout
	}
	return s.settleLogin(ctx, caller, l, done, login.Status{})
}

func (s *Service) viewLogin(ctx context.Context, caller workspace.Name, l control.Login, claim *corev1.PersistentVolumeClaim) (control.LoginView, error) {
	job, err := s.loginJob(ctx, caller, l)
	if err != nil {
		return control.LoginView{}, err
	}
	if claim == nil {
		if claim, err = s.LoginPods.Claim(ctx, control.LoginClaim(caller)); err != nil {
			return control.LoginView{}, err
		}
	}
	var live *login.Status
	if pending(job, control.LogIn) {
		live = s.probeLogin(ctx, job)
	}
	if live != nil && live.State != login.Pending {
		return s.settleLogin(ctx, caller, l, job, *live)
	}
	return control.ViewLogin(l, claim, job, live), nil
}

func (s *Service) probeLogin(ctx context.Context, job *batchv1.Job) *login.Status {
	ip, err := s.LoginPods.PodIP(ctx, job)
	if err != nil || !ip.IsValid() {
		return nil
	}
	st, err := s.LoginAgent.Status(ctx, netip.AddrPortFrom(ip, login.Port), control.LoginToken(job))
	if err != nil {
		return nil
	}
	return &st
}

// settleLogin records how a login Job ended on the caller's claim, where it
// outlives the Job, and then deletes the Job. A logout Job ended with the
// zero Status: no login, no account, no host.
func (s *Service) settleLogin(ctx context.Context, caller workspace.Name, l control.Login, job *batchv1.Job, ended login.Status) (control.LoginView, error) {
	at := s.Now().UTC().Truncate(time.Second)
	outcome := control.LoginOutcome{State: string(ended.State)}
	switch ended.State {
	case "":
		outcome.State = control.LoginNone
	case login.LoggedIn:
		outcome.Account, outcome.Host = ended.Account, control.LoginHost(job)
	}
	record := control.LoginRecord(l, outcome, at)
	if err := s.LoginPods.Record(ctx, control.LoginClaim(caller), record); err != nil {
		return control.LoginView{}, err
	}
	if err := s.LoginPods.DeleteJob(ctx, job); err != nil {
		return control.LoginView{}, err
	}
	return control.ViewLogin(l, &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Annotations: record}}, nil, nil), nil
}

// loginJob returns the caller's login Job for l, or nil.
func (s *Service) loginJob(ctx context.Context, caller workspace.Name, l control.Login) (*batchv1.Job, error) {
	job, err := s.LoginPods.Job(ctx, control.LoginJobName(caller, l.Name))
	if err != nil || job == nil {
		return nil, err
	}
	if job.Labels[workspace.OwnerLabel] != string(caller) || job.Labels[workspace.LoginLabel] != l.Name {
		return nil, fmt.Errorf("job %s isn't %s's %s login job; ask your hatch administrator to delete it", job.Name, caller, l.Name)
	}
	return job, nil
}

func pending(job *batchv1.Job, action control.LoginAction) bool {
	return job != nil && job.Labels[workspace.LoginActionLabel] == string(action) && !control.JobFinished(job)
}

func (s *Service) replaceLoginJob(ctx context.Context, caller workspace.Name, l control.Login, old *batchv1.Job, action control.LoginAction, host string) (*batchv1.Job, error) {
	if err := s.ensureLogins(ctx, caller); err != nil {
		return nil, err
	}
	if old != nil {
		if err := s.LoginPods.DeleteJob(ctx, old); err != nil {
			return nil, err
		}
	}
	token := rand.Text()
	job, err := s.Config.LoginJob(caller, l, action, host, token)
	if err != nil {
		return nil, err
	}
	return s.LoginPods.CreateJob(ctx, job)
}
