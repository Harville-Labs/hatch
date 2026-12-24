package proxy

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Harville-Labs/hatch/internal/egress"
)

const secretsTTL = 5 * time.Second

// SecretDir reads the entries of Secret hatch-egress-secrets from the
// directory it is mounted at, and again as the kubelet updates it.
type SecretDir struct {
	Dir string
	Log *slog.Logger

	mu      sync.Mutex
	secrets []egress.Secret
	read    time.Time
	problem string
}

// Secrets returns the entries that parse. It logs which don't, by name, once
// until that changes, and never what is in them.
func (d *SecretDir) Secrets() []egress.Secret {
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.read.IsZero() && time.Since(d.read) < secretsTTL {
		return d.secrets
	}
	secrets, err := readSecrets(d.Dir)
	d.secrets, d.read = secrets, time.Now()
	problem := ""
	if err != nil {
		problem = err.Error()
	}
	if problem != d.problem && problem != "" {
		d.Log.Error("ignoring entries of Secret hatch-egress-secrets", "err", err)
	}
	d.problem = problem
	return d.secrets
}

func readSecrets(dir string) ([]egress.Secret, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var secrets []egress.Secret
	var errs []error
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "..") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		secret, err := egress.ParseSecret(data)
		if err != nil {
			errs = append(errs, errors.New(e.Name()+": "+err.Error()))
			continue
		}
		secrets = append(secrets, secret)
	}
	return secrets, errors.Join(errs...)
}
