package api

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// SetupCodeFile is the name of the file in the data directory that holds
// the one-time setup code while no administrator exists.
const SetupCodeFile = "setup-code"

// PrepareSetup is called once at startup, before the hub listens. While no
// user exists it generates a new one-time setup code, writes it to
// <data_dir>/setup-code (mode 0600) and returns it for the caller to log;
// POST /api/v1/setup then requires it. Every start replaces the code of the
// previous one. Once a user exists it returns "" and removes a setup-code
// file left behind.
func (s *Server) PrepareSetup(ctx context.Context) (string, error) {
	done, err := s.isSetUp(ctx)
	if err != nil {
		return "", err
	}
	path := s.setupCodePath()
	if done {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("remove %s: %w", path, err)
		}
		return "", nil
	}
	code := auth.NewSetupCode()
	if err := writePrivateFile(path, []byte(code+"\n")); err != nil {
		return "", fmt.Errorf("write the setup code: %w", err)
	}
	s.setupMu.Lock()
	s.setupCode = code
	s.setupMu.Unlock()
	return code, nil
}

// currentSetupCode is the code POST /api/v1/setup accepts, "" when none.
func (s *Server) currentSetupCode() string {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	return s.setupCode
}

// dropSetupCode invalidates the setup code and deletes its file, once an
// administrator exists. Errors are ignored: the file only helps to read a
// code that no longer works.
func (s *Server) dropSetupCode() {
	s.setupMu.Lock()
	had := s.setupCode != ""
	s.setupCode = ""
	s.setupMu.Unlock()
	if had {
		_ = os.Remove(s.setupCodePath())
	}
}

// writePrivateFile replaces path with data through a temporary 0600 file in
// the same directory, so the file is never seen partly written or with
// wider permissions. On Windows the data directory's ACL protects it.
func writePrivateFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*") // created 0600
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, werr := tmp.Write(data)
	serr := tmp.Sync()
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
