package api

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"

	"github.com/Harville-Labs/hatch/internal/control"
	"github.com/Harville-Labs/hatch/internal/workspace"
)

// GitLogin is what an agent may learn of one forge link: whether it is linked,
// and as whom and where. Never a token, code or sign-in link.
type GitLogin struct {
	Forge   string `json:"forge"`
	Linked  bool   `json:"linked"`
	Account string `json:"account,omitempty"`
	Host    string `json:"host,omitempty"`
}

type GitLoginList struct {
	Forges []GitLogin `json:"forges"`
	HowTo  string     `json:"howTo"`
}

const (
	gitLoginHowTo = "Every workspace's gh and glab use these links, and git over HTTPS to a linked host uses them through git's credential helper. " +
		"Only the owner can link or sign out a forge: ask them to do it on %s. hatch never starts a sign-in for an agent."
	gitLoginsOffHowTo = "This hatch doesn't share logins, so nothing is linked for every workspace. " +
		"Ask the owner to sign in over SSH in this workspace with `gh auth login` or `glab auth login`."
)

// GitLogins reports each forge's link from the outcome recorded on the
// caller's login claim. It reads no login pod, so it never sees or starts a
// sign-in.
func (s *Service) GitLogins(ctx context.Context, caller workspace.Name, _ struct{}) (GitLoginList, error) {
	list := GitLoginList{Forges: []GitLogin{}, HowTo: gitLoginsOffHowTo}
	var claim *corev1.PersistentVolumeClaim
	if s.Config.Logins.Enabled {
		var err error
		if claim, err = s.LoginPods.Claim(ctx, control.LoginClaim(caller)); err != nil {
			return GitLoginList{}, err
		}
		list.HowTo = fmt.Sprintf(gitLoginHowTo, s.links().accountPage(sectionForges))
	}
	for _, l := range control.SharedLogins {
		if !l.IsForge() {
			continue
		}
		g := GitLogin{Forge: l.Name}
		if v := control.ViewLogin(l, claim, nil, nil); v.State == control.LoginLoggedIn {
			g.Linked, g.Account, g.Host = true, v.Account, v.Host
		}
		list.Forges = append(list.Forges, g)
	}
	return list, nil
}
