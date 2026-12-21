// Package toggldesktop reads time entries and projects from Toggl Track
// Desktop's local SQLite database, so Clockwork can show Toggl data without
// spending the free plan's small API quota.
//
// The database lives at %LOCALAPPDATA%\Toggl Track\<id>\database.sqlite.
// Its layout is not documented by Toggl and may change when the app
// updates, so every read here is defensive and callers should be ready for
// an error.
//
// Clockwork never writes to this database. Each read copies the file (and
// its write-ahead log, if there is one) to a temporary folder first, so
// Toggl Desktop's own locks and sync are never disturbed.
package toggldesktop

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, no C compiler needed
)

// ErrNotFound means no Toggl Desktop database was found on this machine.
var ErrNotFound = errors.New("toggl desktop database not found")

// Entry is one time entry. Times are in UTC; Running entries have no End.
type Entry struct {
	ServerID    int64 // 0 if Toggl Desktop has not synced it yet
	Description string
	ProjectID   int64 // Toggl server project id, 0 if none
	ProjectName string
	Start       time.Time
	Duration    time.Duration // for a running entry, time elapsed so far
	Running     bool
}

// Project is a Toggl project.
type Project struct {
	ServerID int64
	Name     string
	Active   bool
}

// Snapshot is everything Clockwork reads from the database in one go.
type Snapshot struct {
	WorkspaceID int64 // Toggl server workspace id
	UserID      int64 // Toggl server user id
	APIToken    string
	Projects    []Project
	Entries     []Entry // entries starting on or after the requested time, newest first
	Running     *Entry  // the running entry, if any
	ReadAt      time.Time
}

// FindDatabase returns the path of the most recently modified Toggl
// Desktop database. CLOCKWORK_TOGGL_DB overrides the search (used by tests
// and for unusual installs).
func FindDatabase() (string, error) {
	if p := os.Getenv("CLOCKWORK_TOGGL_DB"); p != "" {
		return p, nil
	}
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return "", ErrNotFound
	}
	matches, _ := filepath.Glob(filepath.Join(local, "Toggl Track", "*", "database.sqlite"))
	var best string
	var bestMod time.Time
	for _, m := range matches {
		fi, err := os.Stat(m)
		if err != nil {
			continue
		}
		if fi.ModTime().After(bestMod) {
			best, bestMod = m, fi.ModTime()
		}
	}
	if best == "" {
		return "", ErrNotFound
	}
	return best, nil
}

// Read copies the database at path and reads the workspace, user, projects
// and every non-deleted entry that started at or after since.
func Read(path string, since time.Time, now time.Time) (*Snapshot, error) {
	dir, err := os.MkdirTemp("", "clockwork-toggl-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "database.sqlite")
	if err := copyFile(path, tmp); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	// Toggl Desktop uses SQLite's WAL mode, so recent changes may still be
	// in the -wal file. Copy it too so the copy is up to date.
	if err := copyFile(path+"-wal", tmp+"-wal"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}

	// The copy is ours, so it is opened read-write: SQLite needs that to
	// replay the WAL into it.
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(tmp))
	if err != nil {
		return nil, err
	}
	defer db.Close()

	s := &Snapshot{ReadAt: now}
	if err := readUser(db, s); err != nil {
		return nil, fmt.Errorf("reading user: %w", err)
	}
	if err := readProjects(db, s); err != nil {
		return nil, fmt.Errorf("reading projects: %w", err)
	}
	if err := readEntries(db, s, since, now); err != nil {
		return nil, fmt.Errorf("reading time entries: %w", err)
	}
	return s, nil
}

func copyFile(from, to string) error {
	src, err := os.Open(from)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	return dst.Close()
}

func readUser(db *sql.DB, s *Snapshot) error {
	var wid, uid sql.NullInt64
	err := db.QueryRow(`
		SELECT u.ServerId, u.ApiToken, w.ServerId
		FROM Users u
		LEFT JOIN Workspaces w ON w.Id = u.DefaultWorkspaceId
		LIMIT 1`).Scan(&uid, &s.APIToken, &wid)
	if err != nil {
		return err
	}
	s.UserID = uid.Int64
	s.WorkspaceID = wid.Int64
	if s.WorkspaceID == 0 {
		// No default workspace recorded: fall back to the only/first one.
		_ = db.QueryRow(`SELECT ServerId FROM Workspaces WHERE IsDeleted = 0 AND ServerId IS NOT NULL ORDER BY Id LIMIT 1`).Scan(&wid)
		s.WorkspaceID = wid.Int64
	}
	return nil
}

func readProjects(db *sql.DB, s *Snapshot) error {
	rows, err := db.Query(`
		SELECT ServerId, Name, IsActive FROM Projects
		WHERE IsDeleted = 0 AND ServerId IS NOT NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ServerID, &p.Name, &p.Active); err != nil {
			return err
		}
		s.Projects = append(s.Projects, p)
	}
	sort.Slice(s.Projects, func(i, j int) bool { return s.Projects[i].Name < s.Projects[j].Name })
	return rows.Err()
}

func readEntries(db *sql.DB, s *Snapshot, since, now time.Time) error {
	// Start is Unix milliseconds; Duration is seconds, and is NULL or
	// negative while the entry is running. Only the signed-in user's own
	// entries are read (shared entries can belong to other people).
	rows, err := db.Query(`
		SELECT t.ServerId, t.Description, p.ServerId, p.Name, t.Start, t.Duration
		FROM TimeEntries t
		LEFT JOIN Projects p ON p.Id = t.ProjectId
		WHERE t.IsDeleted = 0 AND t.UserServerId = ?
		  AND (t.Start >= ? OR t.Duration IS NULL OR t.Duration < 0)
		ORDER BY t.Start DESC`, s.UserID, since.UnixMilli())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			serverID, projID, dur sql.NullInt64
			projName              sql.NullString
			e                     Entry
			startMs               int64
		)
		if err := rows.Scan(&serverID, &e.Description, &projID, &projName, &startMs, &dur); err != nil {
			return err
		}
		e.ServerID = serverID.Int64
		e.ProjectID = projID.Int64
		e.ProjectName = projName.String
		e.Start = time.UnixMilli(startMs).UTC()
		if !dur.Valid || dur.Int64 < 0 {
			e.Running = true
			e.Duration = now.Sub(e.Start).Round(time.Second)
			if s.Running == nil || e.Start.After(s.Running.Start) {
				r := e
				s.Running = &r
			}
		} else {
			e.Duration = time.Duration(dur.Int64) * time.Second
		}
		if !e.Start.Before(since) {
			s.Entries = append(s.Entries, e)
		}
	}
	return rows.Err()
}
