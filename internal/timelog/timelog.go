// Package timelog is Clockwork's own record of time: the running timer and
// every entry, kept in a small SQLite database in the
// user's ~/.inlex/clockwork folder.
//
// Jira worklogs are the shared record. Each stopped entry is sent to Jira as
// a worklog, and the database remembers which ones were sent, so an entry
// stopped while Jira can't be reached is sent later. Entries logged from
// another computer are copied in from Jira by Sync. Entries that ran while
// the user was away are held back until they say what to do with that time.
package timelog

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, no C compiler needed
)

// MinWorklog is the shortest entry sent to Jira. Shorter ones are usually a
// Start pressed by mistake, and Jira wants at least a minute anyway.
const MinWorklog = time.Minute

// Entry is one block of time on one Jira task.
type Entry struct {
	ID      int64
	Key     string // Jira issue key, e.g. "ENG-319"
	Summary string // the task's title when the timer started
	Start   time.Time
	End     time.Time // zero while running

	// AwayFrom and AwayUntil are set when the user was away from the PC
	// while this entry was running. The entry isn't sent to Jira until the
	// user decides what to do with that time.
	AwayFrom  time.Time
	AwayUntil time.Time

	WorklogID string // Jira worklog id once sent
	SendError string // last error from Jira, if sending failed
}

// Running reports whether the timer is still going.
func (e Entry) Running() bool { return e.End.IsZero() }

// Duration is the time tracked, up to now for a running entry.
func (e Entry) Duration(now time.Time) time.Duration {
	end := e.End
	if end.IsZero() {
		end = now
	}
	if end.Before(e.Start) {
		return 0
	}
	return end.Sub(e.Start)
}

// Away reports whether the entry is waiting for the user to decide about
// time they were away.
func (e Entry) Away() bool { return !e.AwayFrom.IsZero() }

// Description is "<KEY> <title>", the form the screens group and match by.
func (e Entry) Description() string {
	if e.Summary == "" {
		return e.Key
	}
	return e.Key + " " + e.Summary
}

// Store is the database. It is safe for use by several goroutines.
type Store struct {
	db *sql.DB
}

// DefaultPath is ~/.inlex/clockwork/clockwork.db, beside the log file.
func DefaultPath(inlexDir string) string {
	return filepath.Join(inlexDir, "clockwork", "clockwork.db")
}

// Open opens (or creates) the database at path.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; keeps SQLite simple and safe
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("opening %s: %w", path, err)
	}
	return s, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS entries (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	issue_key  TEXT    NOT NULL,
	summary    TEXT    NOT NULL DEFAULT '',
	start_ms   INTEGER NOT NULL,
	end_ms     INTEGER,
	away_from_ms  INTEGER,
	away_until_ms INTEGER,
	worklog_id TEXT    NOT NULL DEFAULT '',
	send_error TEXT    NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS entries_start ON entries(start_ms);
CREATE TABLE IF NOT EXISTS meta (
	name  TEXT PRIMARY KEY,
	value TEXT NOT NULL
);`)
	return err
}

const cols = `id, issue_key, summary, start_ms, end_ms, away_from_ms, away_until_ms, worklog_id, send_error`

type scanner interface{ Scan(...any) error }

func scan(r scanner) (Entry, error) {
	var e Entry
	var start int64
	var end, awayFrom, awayUntil sql.NullInt64
	if err := r.Scan(&e.ID, &e.Key, &e.Summary, &start, &end, &awayFrom, &awayUntil, &e.WorklogID, &e.SendError); err != nil {
		return Entry{}, err
	}
	e.Start = time.UnixMilli(start)
	e.End = fromMS(end)
	e.AwayFrom = fromMS(awayFrom)
	e.AwayUntil = fromMS(awayUntil)
	return e, nil
}

func fromMS(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.UnixMilli(v.Int64)
}

func toMS(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixMilli()
}

func (s *Store) query(where string, args ...any) ([]Entry, error) {
	rows, err := s.db.Query(`SELECT `+cols+` FROM entries `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entry
	for rows.Next() {
		e, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Get returns one entry.
func (s *Store) Get(id int64) (Entry, error) {
	return scan(s.db.QueryRow(`SELECT `+cols+` FROM entries WHERE id = ?`, id))
}

// Running returns the running entry, or nil.
func (s *Store) Running() (*Entry, error) {
	es, err := s.query(`WHERE end_ms IS NULL ORDER BY start_ms DESC LIMIT 1`)
	if err != nil || len(es) == 0 {
		return nil, err
	}
	return &es[0], nil
}

// Start stops the running entry (if any) at now and starts a new one. It
// returns the stopped entry, or nil if nothing was running.
func (s *Store) Start(key, summary string, now time.Time) (stopped *Entry, started Entry, err error) {
	stopped, err = s.Stop(now)
	if err != nil {
		return nil, Entry{}, err
	}
	res, err := s.db.Exec(`INSERT INTO entries (issue_key, summary, start_ms) VALUES (?, ?, ?)`, key, summary, now.UnixMilli())
	if err != nil {
		return stopped, Entry{}, err
	}
	id, _ := res.LastInsertId()
	started, err = s.Get(id)
	return stopped, started, err
}

// Stop ends the running entry at now and returns it, or nil if nothing was
// running. An entry shorter than MinWorklog is deleted instead, and returned
// with no ID.
func (s *Store) Stop(now time.Time) (*Entry, error) {
	run, err := s.Running()
	if err != nil || run == nil {
		return nil, err
	}
	return s.end(*run, now)
}

// StopAt ends an entry (running or not) at t, which must not be before its
// start. Used when the user says the timer should have stopped when they
// left. Like Stop, a too-short entry is deleted.
func (s *Store) StopAt(id int64, t time.Time) (*Entry, error) {
	e, err := s.Get(id)
	if err != nil {
		return nil, err
	}
	if t.Before(e.Start) {
		t = e.Start
	}
	if _, err := s.db.Exec(`UPDATE entries SET away_from_ms = NULL, away_until_ms = NULL WHERE id = ?`, id); err != nil {
		return nil, err
	}
	e.AwayFrom, e.AwayUntil = time.Time{}, time.Time{}
	return s.end(e, t)
}

func (s *Store) end(e Entry, t time.Time) (*Entry, error) {
	e.End = t
	if e.Duration(t) < MinWorklog {
		if _, err := s.db.Exec(`DELETE FROM entries WHERE id = ?`, e.ID); err != nil {
			return nil, err
		}
		e.ID = 0
		return &e, nil
	}
	if _, err := s.db.Exec(`UPDATE entries SET end_ms = ? WHERE id = ?`, t.UnixMilli(), e.ID); err != nil {
		return nil, err
	}
	return &e, nil
}

// Entries returns the entries that started in [from, to), oldest first.
func (s *Store) Entries(from, to time.Time) ([]Entry, error) {
	return s.query(`WHERE start_ms >= ? AND start_ms < ? ORDER BY start_ms`, from.UnixMilli(), to.UnixMilli())
}

// LastTracked returns, for each task key, the latest time it was tracked
// (the end of its last entry, or now if it's running) since from.
func (s *Store) LastTracked(from, now time.Time) (map[string]time.Time, error) {
	rows, err := s.db.Query(`SELECT issue_key, MAX(COALESCE(end_ms, ?)) FROM entries WHERE start_ms >= ? GROUP BY issue_key`,
		now.UnixMilli(), from.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]time.Time{}
	for rows.Next() {
		var k string
		var ms int64
		if err := rows.Scan(&k, &ms); err != nil {
			return nil, err
		}
		out[k] = time.UnixMilli(ms)
	}
	return out, rows.Err()
}

// Unsent returns the stopped entries not yet in Jira and not waiting on an
// away decision, oldest first.
func (s *Store) Unsent() ([]Entry, error) {
	return s.query(`WHERE end_ms IS NOT NULL AND worklog_id = '' AND away_from_ms IS NULL ORDER BY start_ms`)
}

// AwayPending returns the entries waiting for an away decision, oldest first.
func (s *Store) AwayPending() ([]Entry, error) {
	return s.query(`WHERE away_from_ms IS NOT NULL ORDER BY start_ms`)
}

// MarkSent records the Jira worklog id for an entry.
func (s *Store) MarkSent(id int64, worklogID string) error {
	_, err := s.db.Exec(`UPDATE entries SET worklog_id = ?, send_error = '' WHERE id = ?`, worklogID, id)
	return err
}

// MarkFailed records why sending an entry to Jira failed. It is tried again
// later.
func (s *Store) MarkFailed(id int64, msg string) error {
	_, err := s.db.Exec(`UPDATE entries SET send_error = ? WHERE id = ?`, msg, id)
	return err
}

// SetAway marks the running entry as having run while the user was away,
// from from until until. An earlier away period that is still undecided is
// kept, and extended to until.
func (s *Store) SetAway(id int64, from, until time.Time) error {
	_, err := s.db.Exec(`UPDATE entries SET away_from_ms = COALESCE(away_from_ms, ?), away_until_ms = ? WHERE id = ?`,
		from.UnixMilli(), until.UnixMilli(), id)
	return err
}

// KeepAway clears the away mark: the user was working after all.
func (s *Store) KeepAway(id int64) error {
	_, err := s.db.Exec(`UPDATE entries SET away_from_ms = NULL, away_until_ms = NULL WHERE id = ?`, id)
	return err
}

// ErrNotRunning means the entry isn't the running one.
var ErrNotRunning = errors.New("that timer isn't running any more")

// SkipAway ends the running entry when the user left and starts the same task
// again from when they came back, so the away time is dropped.
func (s *Store) SkipAway(id int64) (stopped *Entry, started Entry, err error) {
	e, err := s.Get(id)
	if err != nil {
		return nil, Entry{}, err
	}
	if !e.Running() || !e.Away() {
		return nil, Entry{}, ErrNotRunning
	}
	back := e.AwayUntil
	stopped, err = s.StopAt(id, e.AwayFrom)
	if err != nil {
		return nil, Entry{}, err
	}
	res, err := s.db.Exec(`INSERT INTO entries (issue_key, summary, start_ms) VALUES (?, ?, ?)`, e.Key, e.Summary, back.UnixMilli())
	if err != nil {
		return stopped, Entry{}, err
	}
	nid, _ := res.LastInsertId()
	started, err = s.Get(nid)
	return stopped, started, err
}

// Meta reads a stored setting or marker, "" if unset.
func (s *Store) Meta(name string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM meta WHERE name = ?`, name).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetMeta stores a setting or marker.
func (s *Store) SetMeta(name, value string) error {
	_, err := s.db.Exec(`INSERT INTO meta (name, value) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET value = excluded.value`, name, value)
	return err
}

// MetaTime reads a time stored with SetMetaTime, zero if unset.
func (s *Store) MetaTime(name string) (time.Time, error) {
	v, err := s.Meta(name)
	if err != nil || v == "" {
		return time.Time{}, err
	}
	var ms int64
	if _, err := fmt.Sscan(v, &ms); err != nil {
		return time.Time{}, nil
	}
	return time.UnixMilli(ms), nil
}

// SetMetaTime stores a time.
func (s *Store) SetMetaTime(name string, t time.Time) error {
	return s.SetMeta(name, fmt.Sprint(t.UnixMilli()))
}

// Add records a block of time that wasn't tracked with the timer, for
// example when the user forgot to start it. It is sent to Jira like any
// stopped entry.
func (s *Store) Add(key, summary string, start, end time.Time) (Entry, error) {
	if end.Sub(start) < MinWorklog {
		return Entry{}, errors.New("an entry must be at least a minute long")
	}
	res, err := s.db.Exec(`INSERT INTO entries (issue_key, summary, start_ms, end_ms) VALUES (?, ?, ?, ?)`,
		key, summary, start.UnixMilli(), end.UnixMilli())
	if err != nil {
		return Entry{}, err
	}
	id, _ := res.LastInsertId()
	return s.Get(id)
}

// Update changes an entry's task, start and end (end is ignored while it is
// running). The caller deals with any Jira worklog it already has.
func (s *Store) Update(id int64, key, summary string, start, end time.Time) error {
	_, err := s.db.Exec(`UPDATE entries SET issue_key = ?, summary = ?, start_ms = ?,
		end_ms = CASE WHEN end_ms IS NULL THEN NULL ELSE ? END WHERE id = ?`,
		key, summary, start.UnixMilli(), end.UnixMilli(), id)
	return err
}

// ClearWorklog forgets an entry's Jira worklog, so it is sent again.
func (s *Store) ClearWorklog(id int64) error {
	_, err := s.db.Exec(`UPDATE entries SET worklog_id = '', send_error = '' WHERE id = ?`, id)
	return err
}

// Delete removes an entry.
func (s *Store) Delete(id int64) error {
	_, err := s.db.Exec(`DELETE FROM entries WHERE id = ?`, id)
	return err
}
