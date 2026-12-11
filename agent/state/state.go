// Package state persists the little the agent must remember between runs:
// the device token issued at enrollment. The file is written only at first
// enrollment and when the token changes.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const fileName = "state.json"

// State is the content of <state_dir>/state.json.
type State struct {
	DeviceID int64  `json:"device_id"`
	Token    string `json:"token"`
	Hub      string `json:"hub"`
}

// Load reads the state file. A missing file yields an empty State.
func Load(dir string) (*State, error) {
	b, err := os.ReadFile(filepath.Join(dir, fileName))
	if errors.Is(err, os.ErrNotExist) {
		return &State{}, nil
	}
	if err != nil {
		return nil, err
	}
	s := &State{}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("state file: %w", err)
	}
	return s, nil
}

// Save writes the state file atomically with mode 0600.
func Save(dir string, s *State) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeAtomic(dir, fileName, append(b, '\n'))
}

func writeAtomic(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Windows: protected DACL on the directory, which keeps the account this
	// runs as; the temp file inherits it and keeps it across the rename.
	// No-op elsewhere.
	if err := restrictOwnDir(dir); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, name+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(data)
	var serr error
	if werr == nil {
		serr = tmp.Sync()
	}
	cerr := tmp.Close()
	if err := errors.Join(werr, serr, cerr, os.Chmod(tmpName, 0o600)); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, filepath.Join(dir, name)); err != nil {
		os.Remove(tmpName)
		return err
	}
	syncDir(dir)
	return nil
}

func normalizeHub(h string) string { return strings.TrimRight(strings.TrimSpace(h), "/") }

// TokenFor returns the stored token when it was issued by hub, else "".
func (s *State) TokenFor(hub string) string {
	if s.Token == "" || normalizeHub(s.Hub) != normalizeHub(hub) {
		return ""
	}
	return s.Token
}
