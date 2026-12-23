package api

import "net/url"

const (
	sectionLogins       = "logins"
	sectionForges       = "forges"
	sectionModelServers = "model-servers"
	sectionComputers    = "computers"
	sectionCredentials  = "credentials"
	sectionTokens       = "tokens"
)

type appLinks struct{ origin string }

func (l appLinks) account(section string) string {
	if l.origin == "" {
		return ""
	}
	return l.origin + "/account#" + section
}

func (l appLinks) workspace(name string) string {
	if l.origin == "" {
		return ""
	}
	return l.origin + "/workspaces/" + url.PathEscape(name)
}

func (l appLinks) accountPage(section string) string {
	if l.origin == "" {
		return "the Account page of the hatch web app"
	}
	return "the Account page (" + l.account(section) + ")"
}

func (l appLinks) workspacePage(name string) string {
	if l.origin == "" {
		return "the workspace's page in the hatch web app"
	}
	return "the workspace's page (" + l.workspace(name) + ")"
}

func (s *Service) links() appLinks { return appLinks{origin: s.AppURL} }
