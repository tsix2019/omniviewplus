package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// Channel is one row of the channels table. ConfigEnc is the sealed JSON config.
type Channel struct {
	ID          int64
	Name        string
	Type        string
	ConfigEnc   []byte
	Enabled     bool
	MinSeverity string
	// DigestSec is the merge period in seconds: 0 (off), 60, 300, 900 or
	// 1800. A CHECK constraint refuses other values.
	DigestSec int
	CreatedAt int64
}

// ErrChannelNameTaken is returned when a channel name violates the UNIQUE constraint.
var ErrChannelNameTaken = errors.New("store: channel name taken")

// AppChannelType is the type of the phone app's push channel (notify.AppType
// is this constant). The store names it because reports never go to that
// channel (decision P5-f): a report left with app channels only reaches
// nobody.
const AppChannelType = "app"

func channelNameConflict(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed: channels.name")
}

func (s *Store) CreateChannel(ctx context.Context, c *Channel) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO channels(name,type,config_enc,enabled,min_severity,digest_sec,created_at) VALUES(?,?,?,?,?,?,?)`,
			c.Name, c.Type, c.ConfigEnc, c.Enabled, c.MinSeverity, c.DigestSec, c.CreatedAt)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	if channelNameConflict(err) {
		return 0, ErrChannelNameTaken
	}
	return id, err
}

// UpdateChannel updates name, config, enabled, min_severity and digest_sec.
// The type is immutable.
func (s *Store) UpdateChannel(ctx context.Context, c *Channel) error {
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE channels SET name=?, config_enc=?, enabled=?, min_severity=?, digest_sec=? WHERE id=?`,
			c.Name, c.ConfigEnc, c.Enabled, c.MinSeverity, c.DigestSec, c.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
	if channelNameConflict(err) {
		return ErrChannelNameTaken
	}
	return err
}

// DeleteChannel removes the channel and strips its id from every rule's
// channel_ids and escalate_channel_ids and from every report's channel_ids,
// so that no rule or report keeps pointing at a channel that no longer exists
// (or, once SQLite reuses the id, at somebody else's new channel).
//
// A rule whose list becomes empty falls back to every enabled channel (an
// alert that reaches too many channels beats one that reaches none). A report
// whose list becomes empty, or keeps only app channels, which never receive
// reports (P5-f), is disabled instead (decision P5-l, phase 6 item 1):
// reports skip the min_severity filter, so "every enabled channel" would
// silently send it to pagers and chat groups nobody picked.
func (s *Store) DeleteChannel(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM channels WHERE id=?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		reportsOff := func(kept []int64) (bool, error) { return reportReachesNobody(ctx, tx, kept) }
		for _, ref := range []struct {
			table, col string
			disable    func(kept []int64) (bool, error)
		}{
			{"alert_rules", "channel_ids", nil}, {"alert_rules", "escalate_channel_ids", nil}, {"reports", "channel_ids", reportsOff},
		} {
			if err := stripChannelID(ctx, tx, ref.table, ref.col, ref.disable, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// reportReachesNobody reports whether a report left with the channel ids
// kept would reach nobody: none is left (decision P5-l), or every one left
// is an app channel (P5-f). An id with no channel behind it reaches nobody
// either. It runs inside DeleteChannel's transaction, after the delete.
func reportReachesNobody(ctx context.Context, tx *sql.Tx, kept []int64) (bool, error) {
	for _, id := range kept {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM channels WHERE id = ? AND type <> ?`, id, AppChannelType).Scan(&n); err != nil {
			return false, err
		}
		if n > 0 {
			return false, nil
		}
	}
	return true, nil
}

// stripChannelID removes id from the JSON id list in column col of every row
// of table. table and col are the fixed names above, never user input. With
// disable, a row whose list changed also gets enabled=0 in the same UPDATE
// when disable says so for the ids the row keeps.
func stripChannelID(ctx context.Context, tx *sql.Tx, table, col string, disable func(kept []int64) (bool, error), id int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, `+col+` FROM `+table+` WHERE `+col+` <> '[]'`)
	if err != nil {
		return err
	}
	type update struct {
		rowID int64
		kept  []int64
	}
	var updates []update
	for rows.Next() {
		var rowID int64
		var raw string
		if err := rows.Scan(&rowID, &raw); err != nil {
			rows.Close()
			return err
		}
		var ids []int64
		// A row with a malformed list is skipped (left unchanged) so that one
		// corrupt rule or report cannot block deleting a channel.
		if err := json.Unmarshal([]byte(raw), &ids); err != nil {
			continue
		}
		kept := make([]int64, 0, len(ids))
		for _, v := range ids {
			if v != id {
				kept = append(kept, v)
			}
		}
		if len(kept) != len(ids) {
			updates = append(updates, update{rowID, kept})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, u := range updates {
		off := false
		if disable != nil {
			if off, err = disable(u.kept); err != nil {
				return err
			}
		}
		b, _ := json.Marshal(u.kept)
		q := `UPDATE ` + table + ` SET ` + col + `=? WHERE id=?`
		if off {
			q = `UPDATE ` + table + ` SET ` + col + `=?, enabled=0 WHERE id=?`
		}
		if _, err := tx.ExecContext(ctx, q, string(b), u.rowID); err != nil {
			return err
		}
	}
	return nil
}

const channelCols = `id,name,type,config_enc,enabled,min_severity,digest_sec,created_at`

func scanChannel(sc interface{ Scan(dest ...any) error }) (Channel, error) {
	var c Channel
	err := sc.Scan(&c.ID, &c.Name, &c.Type, &c.ConfigEnc, &c.Enabled, &c.MinSeverity, &c.DigestSec, &c.CreatedAt)
	return c, err
}

func (s *Store) GetChannel(ctx context.Context, id int64) (*Channel, error) {
	c, err := scanChannel(s.Reader().QueryRowContext(ctx, `SELECT `+channelCols+` FROM channels WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) ListChannels(ctx context.Context) ([]Channel, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+channelCols+` FROM channels ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Channel{}
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
