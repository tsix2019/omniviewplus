package api

import "path/filepath"

// This file is the only place in hub/api that reads fields of config.Config.

func (s *Server) publicURL() string { return s.d.Config.PublicURL }

func (s *Server) backupDir() string {
	if dir := s.d.Config.Backup.Dir; dir != "" {
		return dir
	}
	return filepath.Join(s.d.Config.DataDir, "backups")
}

func (s *Server) setupCodePath() string { return filepath.Join(s.d.Config.DataDir, SetupCodeFile) }

func (s *Server) backupKeep() int { return s.d.Config.Backup.Keep }

func (s *Server) updateCheckEnabled() bool { return s.d.Config.Update.Check }
