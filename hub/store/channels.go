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
// whose list becomes empty is disabled instead (decision P5-l): reports skip
// the min_severity filter, so "every enabled channel" would silently send it
// to pagers and chat groups nobody picked.
func (s *Store) DeleteChannel(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM channels WHERE id=?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		for _, ref := range []struct {
			table, col       string
			disableWhenEmpty bool
		}{
			{"alert_rules", "channel_ids", false}, {"alert_rules", "escalate_channel_ids", false}, {"reports", "channel_ids", true},
		} {
			if err := stripChannelID(ctx, tx, ref.table, ref.col, ref.disableWhenEmpty, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// stripChannelID removes id from the JSON id list in column col of every row
// of table. table and col are the fixed names above, never user input. With
// disableWhenEmpty, a row whose list loses its last id also gets enabled=0 in
// the same UPDATE.
func stripChannelID(ctx context.Context, tx *sql.Tx, table, col string, disableWhenEmpty bool, id int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, `+col+` FROM `+table+` WHERE `+col+` <> '[]'`)
	if err != nil {
		return err
	}
	type update struct {
		ruleID  int64
		ids     string
		disable bool
	}
	var updates []update
	for rows.Next() {
		var ruleID int64
		var raw string
		if err := rows.Scan(&ruleID, &raw); err != nil {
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
			b, _ := json.Marshal(kept)
			updates = append(updates, update{ruleID, string(b), disableWhenEmpty && len(kept) == 0})
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, u := range updates {
		q := `UPDATE ` + table + ` SET ` + col + `=? WHERE id=?`
		if u.disable {
			q = `UPDATE ` + table + ` SET ` + col + `=?, enabled=0 WHERE id=?`
		}
		if _, err := tx.ExecContext(ctx, q, u.ids, u.ruleID); err != nil {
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
