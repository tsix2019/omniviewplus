package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

var (
	ErrStatusSlugTaken   = errors.New("store: status page slug already in use")
	ErrStatusDomainTaken = errors.New("store: status page domain already in use")
	// ErrStatusPageLimit is returned by CreateStatusPageWithin when the
	// maximum number of status pages exists.
	ErrStatusPageLimit = errors.New("store: status page limit reached")
	// ErrStatusItemMissing is matched (errors.Is) by *StatusItemMissingError.
	ErrStatusItemMissing = errors.New("store: status page item refers to a missing device or probe")
)

// StatusItemMissingError names the first status page item whose device
// or probe does not exist at write time.
type StatusItemMissingError struct {
	Index int    // position in the items array
	Type  string // "device" or "probe"
	ID    int64
}

func (e *StatusItemMissingError) Error() string {
	return fmt.Sprintf("store: status page items[%d]: %s %d does not exist", e.Index, e.Type, e.ID)
}

func (e *StatusItemMissingError) Is(target error) bool { return target == ErrStatusItemMissing }

// StatusPage is one row of status_pages. Items is JSON text validated by
// hub/statuspage.
type StatusPage struct {
	ID          int64
	Slug        string
	Title       string
	Description string
	Domain      string // "" when no custom domain is bound
	Published   bool
	Items       string // JSON array text
	Theme       string
	CreatedAt   int64
	UpdatedAt   int64
}

type StatusIncident struct {
	ID        int64
	PageID    int64
	Title     string
	Status    string
	Body      string
	CreatedAt int64
	UpdatedAt int64
}

// StatusDomain maps a bound custom domain to its page.
type StatusDomain struct {
	Domain    string
	Slug      string
	Published bool
}

const statusPageSelect = `SELECT id, slug, title, description, domain, published, items, theme, created_at, updated_at FROM status_pages`

func scanStatusPage(r displayRow) (StatusPage, error) {
	var p StatusPage
	var published int
	err := r.Scan(&p.ID, &p.Slug, &p.Title, &p.Description, &p.Domain, &published, &p.Items, &p.Theme, &p.CreatedAt, &p.UpdatedAt)
	p.Published = published != 0
	return p, err
}

// statusPageConflict reports a slug or domain already used by a page
// other than selfID, ignoring ASCII case like the schema does. It runs inside the single writer, so the check and
// the following write cannot interleave with another write.
func statusPageConflict(ctx context.Context, tx *sql.Tx, slug, domain string, selfID int64) error {
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages WHERE slug = ? AND id <> ?`, slug, selfID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrStatusSlugTaken
	}
	if domain == "" {
		return nil
	}
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages WHERE domain = ? AND id <> ?`, domain, selfID).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return ErrStatusDomainTaken
	}
	return nil
}

// CreateStatusPage inserts p without a page limit and without checking
// that its items refer to existing devices and probes.
func (s *Store) CreateStatusPage(ctx context.Context, p *StatusPage, nowMS int64) (int64, error) {
	return s.createStatusPage(ctx, p, 0, false, nowMS)
}

// CreateStatusPageWithin inserts p unless an item names a missing device
// or probe (ErrStatusItemMissing), the slug or domain is taken, or
// maxPages pages already exist (ErrStatusPageLimit; maxPages <= 0 means
// no limit). The checks and the insert run in one write transaction, so
// concurrent creates cannot overshoot the limit, and a device or probe
// deleted after the caller validated p cannot end up on the page.
func (s *Store) CreateStatusPageWithin(ctx context.Context, p *StatusPage, maxPages int, nowMS int64) (int64, error) {
	return s.createStatusPage(ctx, p, maxPages, true, nowMS)
}

func (s *Store) createStatusPage(ctx context.Context, p *StatusPage, maxPages int, checkRefs bool, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if checkRefs {
			if err := checkStatusItemRefs(ctx, tx, p.Items); err != nil {
				return err
			}
		}
		if err := statusPageConflict(ctx, tx, p.Slug, p.Domain, 0); err != nil {
			return err
		}
		if maxPages > 0 {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages`).Scan(&n); err != nil {
				return err
			}
			if n >= maxPages {
				return ErrStatusPageLimit
			}
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO status_pages(slug, title, description, domain, published, items, theme, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.Slug, p.Title, p.Description, p.Domain, flag01(p.Published), p.Items, p.Theme, nowMS, nowMS)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateStatusPage rewrites page p.ID without checking its items.
func (s *Store) UpdateStatusPage(ctx context.Context, p *StatusPage, nowMS int64) error {
	return s.updateStatusPage(ctx, p, false, nowMS)
}

// UpdateStatusPageChecked is UpdateStatusPage that also refuses items
// naming a missing device or probe (ErrStatusItemMissing), checked in the
// same write transaction as the update.
func (s *Store) UpdateStatusPageChecked(ctx context.Context, p *StatusPage, nowMS int64) error {
	return s.updateStatusPage(ctx, p, true, nowMS)
}

func (s *Store) updateStatusPage(ctx context.Context, p *StatusPage, checkRefs bool, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if checkRefs {
			if err := checkStatusItemRefs(ctx, tx, p.Items); err != nil {
				return err
			}
		}
		if err := statusPageConflict(ctx, tx, p.Slug, p.Domain, p.ID); err != nil {
			return err
		}
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE status_pages SET slug = ?, title = ?, description = ?, domain = ?, published = ?, items = ?, theme = ?, updated_at = ?
			 WHERE id = ?`,
			p.Slug, p.Title, p.Description, p.Domain, flag01(p.Published), p.Items, p.Theme, nowMS, p.ID))
	})
}

// checkStatusItemRefs returns a *StatusItemMissingError for the first
// device or probe item whose object does not exist. Headings and other
// types are not checked.
func checkStatusItemRefs(ctx context.Context, tx *sql.Tx, items string) error {
	var refs []statusItemRef
	if err := json.Unmarshal([]byte(items), &refs); err != nil {
		return fmt.Errorf("store: decode status page items: %w", err)
	}
	for i, ref := range refs {
		var query string
		switch ref.Type {
		case "device":
			query = `SELECT EXISTS(SELECT 1 FROM devices WHERE id = ?)`
		case "probe":
			query = `SELECT EXISTS(SELECT 1 FROM probes WHERE id = ?)`
		default:
			continue
		}
		var ok bool
		if err := tx.QueryRowContext(ctx, query, ref.ID).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return &StatusItemMissingError{Index: i, Type: ref.Type, ID: ref.ID}
		}
	}
	return nil
}

func (s *Store) DeleteStatusPage(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM status_pages WHERE id = ?`, id))
	})
}

func (s *Store) statusPageWhere(ctx context.Context, where string, arg any) (*StatusPage, error) {
	p, err := scanStatusPage(s.Reader().QueryRowContext(ctx, statusPageSelect+` WHERE `+where, arg))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) GetStatusPage(ctx context.Context, id int64) (*StatusPage, error) {
	return s.statusPageWhere(ctx, `id = ?`, id)
}

// StatusPageBySlug finds a page by slug, ignoring ASCII case (the column
// is COLLATE NOCASE).
func (s *Store) StatusPageBySlug(ctx context.Context, slug string) (*StatusPage, error) {
	return s.statusPageWhere(ctx, `slug = ?`, slug)
}

// ListStatusPages returns every status page ordered by id.
func (s *Store) ListStatusPages(ctx context.Context) ([]StatusPage, error) {
	rows, err := s.Reader().QueryContext(ctx, statusPageSelect+` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusPage{}
	for rows.Next() {
		p, err := scanStatusPage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CountStatusPages(ctx context.Context) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages`).Scan(&n)
	return n, err
}

// ListStatusDomains returns the pages that have a custom domain bound.
func (s *Store) ListStatusDomains(ctx context.Context) ([]StatusDomain, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT domain, slug, published FROM status_pages WHERE domain <> '' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusDomain{}
	for rows.Next() {
		var d StatusDomain
		var published int
		if err := rows.Scan(&d.Domain, &d.Slug, &published); err != nil {
			return nil, err
		}
		d.Published = published != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// statusItemRef is the part of a status page item that names a device or
// probe; hub/statuspage defines the full item.
type statusItemRef struct {
	Type string `json:"type"`
	ID   int64  `json:"id"`
}

// pruneStatusPageItems removes from every status page the items for which
// gone reports true, keeping the other items byte for byte and in order.
// Only pages that change are written, with updated_at = nowMS. Device and
// probe ids are reused after a delete, so DeleteDevice and DeleteProbe call
// this in their transaction: a kept item would publish whatever object gets
// the id next (decision D19). Items text that does not parse is left alone;
// hub/statuspage stores only items it has validated.
func pruneStatusPageItems(ctx context.Context, tx *sql.Tx, nowMS int64, gone func(statusItemRef) bool) error {
	type page struct {
		id    int64
		items string
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, items FROM status_pages ORDER BY id`)
	if err != nil {
		return err
	}
	var pages []page
	for rows.Next() {
		var p page
		if err := rows.Scan(&p.id, &p.items); err != nil {
			rows.Close()
			return err
		}
		pages = append(pages, p)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, p := range pages {
		var items []json.RawMessage
		if err := json.Unmarshal([]byte(p.items), &items); err != nil {
			continue
		}
		kept := make([][]byte, 0, len(items))
		for _, it := range items {
			var ref statusItemRef
			if json.Unmarshal(it, &ref) == nil && gone(ref) {
				continue
			}
			kept = append(kept, it)
		}
		if len(kept) == len(items) {
			continue
		}
		// Joined by hand: json.Marshal would re-escape the kept items.
		text := "[" + string(bytes.Join(kept, []byte(","))) + "]"
		if _, err := tx.ExecContext(ctx, `UPDATE status_pages SET items = ?, updated_at = ? WHERE id = ?`,
			text, nowMS, p.id); err != nil {
			return err
		}
	}
	return nil
}

const statusIncidentSelect = `SELECT id, page_id, title, status, body, created_at, updated_at FROM status_incidents`

func scanStatusIncident(r displayRow) (StatusIncident, error) {
	var in StatusIncident
	err := r.Scan(&in.ID, &in.PageID, &in.Title, &in.Status, &in.Body, &in.CreatedAt, &in.UpdatedAt)
	return in, err
}

// CreateStatusIncident adds an incident to in.PageID; ErrNotFound when
// the page does not exist.
func (s *Store) CreateStatusIncident(ctx context.Context, in *StatusIncident, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM status_pages WHERE id = ?`, in.PageID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO status_incidents(page_id, title, status, body, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			in.PageID, in.Title, in.Status, in.Body, nowMS, nowMS)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateStatusIncident changes the title, status and body of incident in.ID.
func (s *Store) UpdateStatusIncident(ctx context.Context, in *StatusIncident, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE status_incidents SET title = ?, status = ?, body = ?, updated_at = ? WHERE id = ?`,
			in.Title, in.Status, in.Body, nowMS, in.ID))
	})
}

func (s *Store) DeleteStatusIncident(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM status_incidents WHERE id = ?`, id))
	})
}

func (s *Store) GetStatusIncident(ctx context.Context, id int64) (*StatusIncident, error) {
	in, err := scanStatusIncident(s.Reader().QueryRowContext(ctx, statusIncidentSelect+` WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &in, nil
}

// statusIncidentsListSQL reads the index status_incidents_page (page_id, id).
const statusIncidentsListSQL = statusIncidentSelect + ` WHERE page_id = ? AND (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?`

// ListStatusIncidents returns a page's incidents newest first. beforeID
// is the id of the last incident already seen; 0 starts from the newest.
func (s *Store) ListStatusIncidents(ctx context.Context, pageID, beforeID int64, limit int) ([]StatusIncident, error) {
	rows, err := s.Reader().QueryContext(ctx, statusIncidentsListSQL, pageID, beforeID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusIncident{}
	for rows.Next() {
		in, err := scanStatusIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, in)
	}
	return out, rows.Err()
}
