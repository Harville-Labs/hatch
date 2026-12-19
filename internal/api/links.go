package api

import "net/url"

// Account page sections, by the id of the card that does each step.
const (
	sectionLogins       = "logins"
	sectionForges       = "forges"
	sectionModelServers = "model-servers"
	sectionComputers    = "computers"
	sectionCredentials  = "credentials"
	sectionTokens       = "tokens"
)

// appLinks points a person at the page of the hatch web app that does a step:
// its URL when this hatch serves the web app at origin, or else the page's
// name.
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
