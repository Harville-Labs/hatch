package login

import (
	"bufio"
	"io"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ansi          = regexp.MustCompile(`\x1b(\[[0-9;?]*[ -/]*[@-~]|\][^\x07\x1b]*(\x07|\x1b\\)|[@-Z\\-_])`)
	authorizeURL  = regexp.MustCompile(`https://\S+`)
	errNotWaiting = "no login is waiting for a code: start one and open its URL first"
	errSlow       = "the login didn't answer the code in time; check the sign-in page and try again"
)

// Session runs one login command. It is pending until the command exits:
// loggedIn when it exits 0, failed otherwise. The URL is the first https URL
// the command prints. After a code, the first line the command prints is its
// answer: a command that keeps running after it refused the code stays pending.
type Session struct {
	wait, grace time.Duration
	userCode    *regexp.Regexp
	account     *regexp.Regexp

	mu     sync.Mutex
	status Status
	codes  []string
	last   string
	answer chan string
	stdin  io.Writer

	code sync.Mutex
	done chan struct{}
}

// NewSession waits up to wait for the command to answer a code, and grace
// more after it answers for it to exit.
func NewSession(wait, grace time.Duration) *Session {
	return &Session{wait: wait, grace: grace, status: Status{State: Pending}, answer: make(chan string, 1), done: make(chan struct{})}
}

// FindUserCode makes s show the first match of code's first group in a line
// that isn't the URL's: the one-time code of a device sign-in, which gh prints
// before its URL and Codex after.
func (s *Session) FindUserCode(code *regexp.Regexp) *Session {
	s.userCode = code
	return s
}

// FindAccount makes s show the first match of account's first group: the
// account a forge was linked as.
func (s *Session) FindAccount(account *regexp.Regexp) *Session {
	s.account = account
	return s
}

func (s *Session) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// Done is closed when the session ends.
func (s *Session) Done() <-chan struct{} {
	return s.done
}

// Fail ends a session whose command can't run.
func (s *Session) Fail(message string) {
	s.finish(Failed, message)
}

func (s *Session) finish(state State, message string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.State != Pending {
		return
	}
	account := s.status.Account
	s.status = Status{State: state, Message: shorten(Redact(message, s.codes...))}
	if state == LoggedIn {
		s.status.Account = account
	}
	close(s.done)
}

// Run starts cmd with pipes for its input and output, and waits for it.
func (s *Session) Run(cmd *exec.Cmd) {
	stdin, err := cmd.StdinPipe()
	if err != nil {
		s.Fail("couldn't start the login: " + err.Error())
		return
	}
	out, w := io.Pipe()
	cmd.Stdout, cmd.Stderr = w, w
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		s.Fail("couldn't start the login: " + err.Error())
		return
	}
	s.mu.Lock()
	s.stdin = stdin
	s.mu.Unlock()
	read := make(chan struct{})
	go func() {
		defer close(read)
		s.read(out)
	}()
	err = cmd.Wait()
	_ = w.Close()
	<-read
	if err == nil {
		s.finish(LoggedIn, "")
		return
	}
	s.mu.Lock()
	message := s.last
	s.mu.Unlock()
	if message == "" {
		message = "the login command ended: " + err.Error()
	}
	s.finish(Failed, message)
}

func (s *Session) read(out io.Reader) {
	scanner := bufio.NewScanner(out)
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		for raw := range strings.SplitSeq(scanner.Text(), "\r") {
			line := strings.TrimSpace(ansi.ReplaceAllString(raw, ""))
			if line != "" {
				s.saw(line)
			}
		}
	}
	_, _ = io.Copy(io.Discard, out)
}

func (s *Session) saw(line string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.status.URL == "" {
		if u := authorizeURL.FindString(line); u != "" {
			s.status.URL = u
			return
		}
	}
	if s.userCode != nil && s.status.UserCode == "" {
		if m := s.userCode.FindStringSubmatch(line); m != nil {
			s.status.UserCode = m[1]
			return
		}
	}
	if s.account != nil && s.status.Account == "" {
		if m := s.account.FindStringSubmatch(line); m != nil {
			s.status.Account = m[1]
			return
		}
	}
	s.last = line
	select {
	case s.answer <- line:
	default:
	}
}

// Code gives the command a code and reports what came of it.
func (s *Session) Code(code string) Status {
	s.code.Lock()
	defer s.code.Unlock()
	s.mu.Lock()
	current, stdin := s.status, s.stdin
	if current.State != Pending || current.URL == "" || stdin == nil {
		s.mu.Unlock()
		if current.State == Pending {
			current.Message = errNotWaiting
		}
		return current
	}
	s.codes = append(s.codes, code)
	s.last = ""
	select {
	case <-s.answer:
	default:
	}
	s.mu.Unlock()
	if _, err := io.WriteString(stdin, code+"\n"); err != nil {
		return s.settled(current, "the login command stopped reading codes")
	}
	timeout := time.NewTimer(s.wait)
	defer timeout.Stop()
	select {
	case <-s.done:
		return s.Status()
	case <-timeout.C:
		return s.settled(current, errSlow)
	case line := <-s.answer:
		select {
		case <-s.done:
			return s.Status()
		case <-time.After(s.grace):
			return s.settled(current, line)
		}
	}
}

func (s *Session) settled(pending Status, message string) Status {
	if st := s.Status(); st.State != Pending {
		return st
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pending.Message = shorten(Redact(message, s.codes...))
	return pending
}

func shorten(message string) string {
	message = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, message)
	for len(message) > maxMessage {
		_, size := utf8.DecodeLastRuneInString(message)
		message = message[:len(message)-size]
	}
	return message
}
