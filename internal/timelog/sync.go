package timelog

import (
	"database/sql"
	"errors"
	"time"
)

// Logged is one of the user's worklogs as it is in Jira.
type Logged struct {
	WorklogID  string
	Key        string
	Summary    string // the task's title, "" if not known
	Start, End time.Time
}

// same reports whether e already matches the worklog. Jira keeps whole
// minutes of time spent, so an entry's odd seconds don't count as a change.
func (l Logged) same(e Entry) bool {
	return e.Key == l.Key && e.Start.Unix() == l.Start.Unix() &&
		e.End.Sub(e.Start).Round(time.Minute) == l.End.Sub(l.Start).Round(time.Minute)
}

// Sync brings sent entries in step with Jira: worklogs that aren't here yet
// are added, ones changed elsewhere are updated, and entries whose worklog
// is in gone are removed. Every entry it adds is already marked as sent, so
// it is never logged a second time. It returns how many entries changed.
func (s *Store) Sync(logged []Logged, gone []string) (int, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	n := 0
	for _, l := range logged {
		if l.WorklogID == "" {
			continue
		}
		e, err := scan(tx.QueryRow(`SELECT `+cols+` FROM entries WHERE worklog_id = ?`, l.WorklogID))
		if errors.Is(err, sql.ErrNoRows) {
			// An entry still waiting to be sent that matches exactly did
			// reach Jira, but the answer got lost on the way back.
			e, err = scan(tx.QueryRow(`SELECT `+cols+` FROM entries WHERE worklog_id = '' AND end_ms IS NOT NULL
				AND away_from_ms IS NULL AND issue_key = ? AND start_ms / 1000 = ?`, l.Key, l.Start.Unix()))
			if err == nil && !l.same(e) {
				err = sql.ErrNoRows
			}
		}
		switch {
		case errors.Is(err, sql.ErrNoRows):
			_, err = tx.Exec(`INSERT INTO entries (issue_key, summary, start_ms, end_ms, worklog_id) VALUES (?, ?, ?, ?, ?)`,
				l.Key, l.Summary, l.Start.UnixMilli(), l.End.UnixMilli(), l.WorklogID)
		case err != nil:
		case e.WorklogID == "":
			_, err = tx.Exec(`UPDATE entries SET worklog_id = ?, send_error = '' WHERE id = ?`, l.WorklogID, e.ID)
		case l.same(e):
			continue
		default:
			_, err = tx.Exec(`UPDATE entries SET issue_key = ?, summary = COALESCE(NULLIF(?, ''), summary), start_ms = ?, end_ms = ? WHERE id = ?`,
				l.Key, l.Summary, l.Start.UnixMilli(), l.End.UnixMilli(), e.ID)
		}
		if err != nil {
			return 0, err
		}
		n++
	}
	for _, id := range gone {
		if id == "" {
			continue
		}
		res, err := tx.Exec(`DELETE FROM entries WHERE worklog_id = ?`, id)
		if err != nil {
			return 0, err
		}
		if c, _ := res.RowsAffected(); c > 0 {
			n++
		}
	}
	return n, tx.Commit()
}
