package login

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxReason     = 200
	reasonLink    = "[link]"
	reasonHidden  = "[hidden]"
	longestWord   = 23
	shortestMixed = 5
	shortestCaps  = 6
)

var (
	errorLine    = regexp.MustCompile(`(?i)error|exception|fatal|panic|\bfail|cannot|can't|couldn't|could not|unable|refused|denied|invalid|forbidden|expired|time[d-]? ?out|not found|unreachable|no such|missing|unsupported|disconnected|offline`)
	stackFrame   = regexp.MustCompile(`^at \S.*|^Node\.js v\d|^Pane is dead`)
	logTime      = regexp.MustCompile(`^\[?\d{4}-\d\d-\d\d[T ][\d:.,]+(Z|[+-]\d\d:?\d\d)?\]?\s*`)
	anyLink      = regexp.MustCompile(`(?i)[a-z][a-z0-9+.-]*://\S*|\b[a-z0-9-]+(\.[a-z0-9-]+)*\.[a-z]{2,}(:\d+)?[/?]\S*`)
	exitCode     = regexp.MustCompile(`(?i)\b(exit|status|error|return|with)\s+code:?\s+\d{1,3}\b`)
	productName  = regexp.MustCompile(`\b(Claude|T3) Code([^:=]|$)`)
	secretWord   = regexp.MustCompile(`(?i)(\b|_)(codes?|pin|otp|keys?|pair|pairing|cookies?|nonce)\b|passw|passcode|passphrase|secret|token|credential|bearer|authorization:|api.?key|(?-i:[a-z](Code|Key))\b|"(access|refresh)"`)
	reasonWord   = regexp.MustCompile(`[\pL\pN_.+~%@#&-]+`)
	version      = regexp.MustCompile(`^v?\d+(\.\d+)+$`)
	amount       = regexp.MustCompile(`^\d{1,6}(ms|[smhB]|[kKMGT]i?B?)$`)
	constant     = regexp.MustCompile(`^[A-Z]+(_[A-Z]+)+$`)
	numberCode   = regexp.MustCompile(`^\d{6,}$|^\d{3,}(-\d{3,})+$`)
	capsCode     = regexp.MustCompile(`^[A-Z]+(-[A-Z]+)*$`)
	wordCode     = regexp.MustCompile(`^[A-Za-z]+(-[A-Za-z]+){2,}$`)
	mixedCase    = regexp.MustCompile(`([a-z][A-Z].*){3}`)
	exitedStatus = regexp.MustCompile(`^\d{1,3}$`)
	exitedSignal = regexp.MustCompile(`^[A-Za-z0-9]{1,10}$`)
)

var plainCaps = []string{
	"EACCES", "EADDRINUSE", "EADDRNOTAVAIL", "EAGAIN", "ECONNABORTED", "ECONNREFUSED", "ECONNRESET", "EEXIST", "EHOSTDOWN",
	"EHOSTUNREACH", "EINVAL", "EISDIR", "EMFILE", "ENETDOWN", "ENETUNREACH", "ENOENT", "ENOMEM", "ENOSPC", "ENOTCONN",
	"ENOTDIR", "ENOTFOUND", "EPROTO", "ETIMEDOUT", "EDQUOT", "FAILED", "FAILURE", "FORBIDDEN", "INTERNAL", "INVALID",
	"SIGABRT", "SIGHUP", "SIGINT", "SIGKILL", "SIGSEGV", "SIGTERM", "TIMEOUT", "UNAUTHORIZED", "UNAVAILABLE", "WARNING",
}

// Reason says in one short line why a harness's session ended, from the
// screen it left and the exit status or signal of its command. It is the
// session's last error, or its last line when the screen shows nothing of a
// sign-in. A line that names a code, token or other secret is never used, and
// links and words shaped like a secret are cut out of the others.
func Reason(screen, status, signal string) string {
	lines := strings.Split(ansi.ReplaceAllString(screen, ""), "\n")
	signingIn := slices.ContainsFunc(lines, func(line string) bool {
		return anyLink.MatchString(line) || namesSecret(line)
	})
	for _, onlyErrors := range []bool{true, false} {
		if !onlyErrors && signingIn {
			break
		}
		for _, line := range slices.Backward(lines) {
			if onlyErrors && !errorLine.MatchString(line) {
				continue
			}
			if safe := safeLine(line); safe != "" {
				return safe
			}
		}
	}
	switch {
	case exitedStatus.MatchString(status):
		return "it stopped with exit code " + status
	case exitedSignal.MatchString(signal):
		return "it was stopped by signal " + signal
	}
	return "it stopped without saying why"
}

// ParseReason checks a reason a workspace reports, which its own user can
// write: one line that Reason could have answered, or "".
func ParseReason(reason string) string {
	if !utf8.ValidString(reason) || strings.ContainsFunc(reason, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return ""
	}
	return safeLine(reason)
}

func safeLine(line string) string {
	line = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case !unicode.IsPrint(r) || r == utf8.RuneError:
			return -1
		}
		return r
	}, line)
	line = strings.TrimFunc(line, func(r rune) bool { return r == ' ' || unicode.IsSymbol(r) })
	line = logTime.ReplaceAllString(strings.Join(strings.Fields(line), " "), "")
	if stackFrame.MatchString(line) || namesSecret(line) {
		return ""
	}
	line = anyLink.ReplaceAllString(line, reasonLink)
	line = reasonWord.ReplaceAllStringFunc(line, func(word string) string {
		if looksSecret(strings.Trim(word, ".-_")) {
			return reasonHidden
		}
		return word
	})
	if !hasWord(strings.NewReplacer(reasonLink, "", reasonHidden, "").Replace(line)) {
		return ""
	}
	if runes := []rune(line); len(runes) > maxReason {
		return string(runes[:maxReason-1]) + "…"
	}
	return line
}

func namesSecret(line string) bool {
	return secretWord.MatchString(productName.ReplaceAllString(exitCode.ReplaceAllString(line, ""), "$2"))
}

func hasWord(line string) bool {
	letters := 0
	for _, r := range line {
		if !unicode.IsLetter(r) {
			letters = 0
			continue
		}
		if letters++; letters == 3 {
			return true
		}
	}
	return false
}

func looksSecret(word string) bool {
	switch {
	case version.MatchString(word), amount.MatchString(word), constant.MatchString(word), slices.Contains(plainCaps, word):
		return false
	case strings.HasPrefix(word, "sk-"), strings.Contains(word, "@"), len(word) > longestWord, numberCode.MatchString(word), wordCode.MatchString(word), mixedCase.MatchString(word):
		return true
	case capsCode.MatchString(word):
		return len(word) >= shortestCaps
	}
	return len(word) >= shortestMixed && strings.ContainsFunc(word, unicode.IsLetter) && strings.ContainsFunc(word, unicode.IsDigit)
}
