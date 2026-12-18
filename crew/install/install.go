// Package install holds crew's install script, which a hatch server serves
// with its own version and URL filled in.
package install

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"
)

//go:embed install.sh
var Script string

var (
	versionPattern = regexp.MustCompile(`^[A-Za-z0-9._+-]{1,64}$`)
	urlPattern     = regexp.MustCompile(`^https?://[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)
)

// Render fills in the release to install and the hatch the crew it installs
// talks to: an origin such as https://hatch.example.com. Both land in the
// script in single quotes, so they must be plain.
func Render(version, hatchURL string) (string, error) {
	if !versionPattern.MatchString(version) {
		return "", fmt.Errorf("version %q isn't a plain release name", version)
	}
	if !urlPattern.MatchString(hatchURL) {
		return "", fmt.Errorf("the hatch URL %q must be a scheme and host, such as https://hatch.example.com", hatchURL)
	}
	return strings.NewReplacer("'@VERSION@'", "'"+version+"'", "'@HATCH_URL@'", "'"+hatchURL+"'").Replace(Script), nil
}
