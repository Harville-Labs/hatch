package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"golang.org/x/term"
)

const (
	configFile = "config.json"
	tokenFile  = "hatch-token"
	serveToken = "serve-token"
)

var (
	hatchURL     = regexp.MustCompile(`^https?://[A-Za-z0-9.-]+(:[0-9]{1,5})?$`)
	tokenPattern = regexp.MustCompile(`^hatch_[A-Za-z0-9]{20,100}$`)
)

type config struct {
	HatchURL string `json:"hatchUrl,omitempty"`
}

func loadConfig(dir string) (config, error) {
	var c config
	data, err := os.ReadFile(filepath.Join(dir, configFile))
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("%s isn't valid JSON; fix or delete it: %w", filepath.Join(dir, configFile), err)
	}
	return c, nil
}

// writePrivate replaces a file in dir that only its owner can read.
func writePrivate(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+name+".*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

func runHatch(env environment, args []string, in *os.File, out io.Writer) error {
	if len(args) == 0 {
		return errors.New("usage: crew hatch url <url> | login | logout")
	}
	switch args[0] {
	case "url":
		if len(args) != 2 {
			return errors.New("usage: crew hatch url https://<your hatch>")
		}
		u := strings.TrimSuffix(args[1], "/")
		if !hatchURL.MatchString(u) {
			return fmt.Errorf("%q must be a scheme and host, such as https://hatch.example.com", args[1])
		}
		data, err := json.Marshal(config{HatchURL: u})
		if err != nil {
			return err
		}
		if err := writePrivate(env.ConfigDir, configFile, data); err != nil {
			return err
		}
		fmt.Fprintf(out, "crew runs tasks in hatch at %s\n", u)
		return nil
	case "login":
		token, err := readToken(in, out)
		if err != nil {
			return err
		}
		if err := writePrivate(env.ConfigDir, tokenFile, []byte(token+"\n")); err != nil {
			return err
		}
		fmt.Fprintf(out, "Stored the token in %s; `crew doctor` checks it works.\n", filepath.Join(env.ConfigDir, tokenFile))
		return nil
	case "logout":
		err := os.Remove(filepath.Join(env.ConfigDir, tokenFile))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return fmt.Errorf("unknown hatch command %q; expected url, login or logout", args[0])
}

// readToken reads one token from stdin, or asks for it without echoing it
// when stdin is a terminal. It never takes one from the command line, where
// other users and shell history would see it.
func readToken(in *os.File, out io.Writer) (string, error) {
	var raw string
	if term.IsTerminal(int(in.Fd())) {
		fmt.Fprint(out, "hatch API token (from the Account page): ")
		data, err := term.ReadPassword(int(in.Fd()))
		fmt.Fprintln(out)
		if err != nil {
			return "", err
		}
		raw = string(data)
	} else {
		line, err := bufio.NewReader(io.LimitReader(in, 1024)).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		raw = line
	}
	token := strings.TrimSpace(raw)
	if !tokenPattern.MatchString(token) {
		return "", errors.New("that isn't a hatch API token: they start with hatch_; make one on hatch's Account page")
	}
	return token, nil
}
