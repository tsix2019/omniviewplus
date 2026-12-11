package api

import (
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/installtype"
	"github.com/tsix2019/omniviewplus/internal/semver"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

func init() { registrars = append(registrars, (*Server).registerSystemRoutes) }

func (s *Server) registerSystemRoutes() {
	s.Handle("GET /api/v1/system/about", auth.RoleViewer, s.handleAbout)
	s.Handle("GET /api/v1/system/backups", auth.RoleAdmin, s.handleListBackups)
	s.Handle("POST /api/v1/system/backups", auth.RoleAdmin, s.handleCreateBackup)
	s.Handle("GET /api/v1/system/backups/{name}", auth.RoleAdmin, s.handleDownloadBackup)
	s.Handle("GET /api/v1/stream", auth.RoleViewer, s.handleStream)
}

// Settings keys written by the update checker (spec section 13).
const (
	settingUpdateLatest    = "update.latest"
	settingUpdateCheckedAt = "update.checked_at"
	settingUpdateNotesURL  = "update.notes_url"
)

type updateJSON struct {
	Enabled   bool    `json:"enabled"`
	CheckedAt *int64  `json:"checked_at"`
	Latest    *string `json:"latest"`
	Available bool    `json:"available"`
	NotesURL  *string `json:"notes_url"`
}

type aboutJSON struct {
	Name         string     `json:"name"`
	Version      string     `json:"version"`
	Commit       string     `json:"commit"`
	Built        string     `json:"built"`
	RepoURL      string     `json:"repo_url"`
	IssuesURL    string     `json:"issues_url"`
	SiteURL      string     `json:"site_url"`
	ContactEmail string     `json:"contact_email"`
	License      string     `json:"license"`
	InstallType  string     `json:"install_type"`
	Update       updateJSON `json:"update"`
}

// installType follows spec section 13: OVP_INSTALL_TYPE wins, otherwise "binary".
func installType() string { return installtype.Detect() }

func (s *Server) handleAbout(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	up := updateJSON{Enabled: s.updateCheckEnabled()}
	// Absent keys mean the checker has never run: the fields stay null.
	if raw, ok, err := s.d.Store.GetSetting(ctx, settingUpdateCheckedAt); err != nil {
		return err
	} else if ok {
		if at, err := strconv.ParseInt(raw, 10, 64); err == nil {
			up.CheckedAt = &at
		}
	}
	if latest, ok, err := s.d.Store.GetSetting(ctx, settingUpdateLatest); err != nil {
		return err
	} else if ok && latest != "" {
		up.Latest = &latest
		up.Available = semver.Valid(latest) && semver.Valid(meta.Version) && semver.Compare(latest, meta.Version) > 0
	}
	if notes, ok, err := s.d.Store.GetSetting(ctx, settingUpdateNotesURL); err != nil {
		return err
	} else if ok && notes != "" {
		up.NotesURL = &notes
	}
	WriteJSON(w, http.StatusOK, aboutJSON{
		Name: meta.Name, Version: meta.Version, Commit: meta.Commit, Built: meta.Date,
		RepoURL: meta.RepoURL, IssuesURL: meta.IssuesURL, SiteURL: meta.SiteURL,
		ContactEmail: meta.ContactEmail, License: meta.License,
		InstallType: installType(), Update: up,
	})
	return nil
}

// backupJSON is the Backup schema.
type backupJSON struct {
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	CreatedAt int64  `json:"created_at"`
}

// backupNameRe is the only file-name shape the download route serves.
var backupNameRe = regexp.MustCompile(`^ovp-[0-9]{8}-[0-9]{6}\.db$`)

func (s *Server) handleListBackups(w http.ResponseWriter, r *http.Request) error {
	infos, err := maintenance.ListBackups(s.backupDir())
	if err != nil {
		return err
	}
	items := make([]backupJSON, 0, len(infos))
	for _, b := range infos {
		if backupNameRe.MatchString(b.Name) {
			items = append(items, backupJSON{Name: b.Name, Size: b.Size, CreatedAt: b.CreatedAt})
		}
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateBackup(w http.ResponseWriter, r *http.Request) error {
	info, err := maintenance.Backup(r.Context(), s.d.Store, s.backupDir(), s.backupKeep(), s.d.Clock)
	if errors.Is(err, maintenance.ErrBackupExists) {
		return Error(http.StatusConflict, "conflict", "a backup was already created in this second; try again")
	}
	if err != nil && info.Name == "" {
		return err
	}
	if err != nil {
		// The snapshot is safe; only pruning old ones failed.
		slog.Error("api: backup prune failed", "err", err)
	}
	s.Audit(r, "backup.create", "backup:"+info.Name, map[string]any{"size": info.Size})
	WriteJSON(w, http.StatusCreated, backupJSON{Name: info.Name, Size: info.Size, CreatedAt: info.CreatedAt})
	return nil
}

func (s *Server) handleDownloadBackup(w http.ResponseWriter, r *http.Request) error {
	name := r.PathValue("name")
	if !backupNameRe.MatchString(name) { // also rules out any path traversal
		return notFound()
	}
	path := filepath.Join(s.backupDir(), name)
	if li, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) || (err == nil && !li.Mode().IsRegular()) {
		return notFound() // symlinks and directories are never served
	} else if err != nil {
		return err
	}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return notFound()
	}
	if err != nil {
		return err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	// A backup holds password hashes and every setting: record who took a copy.
	s.Audit(r, "backup.download", "backup:"+name, nil)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r, name, fi.ModTime(), f)
	return nil
}

func (s *Server) handleStream(w http.ResponseWriter, r *http.Request) error {
	topics, err := stream.ParseTopics(r.URL.Query().Get("topics"))
	if err != nil {
		return badRequest(`topics must be a comma-separated list of "overview", "alerts" and "device:<id>" (at most 32)`)
	}
	// The stream outlives this request's authentication check, so it is
	// rechecked on every keep-alive: logout, session revocation (password
	// change, TOTP disable) and disabling the user end it.
	uid := principal(r).UserID
	err = s.sse.Serve(w, r, uid, topics, func() error { return s.auth.Recheck(r, uid) })
	if errors.Is(err, stream.ErrTooManyStreams) {
		return Error(http.StatusTooManyRequests, "too_many_streams", "at most 6 concurrent event streams per user")
	}
	return err
}
