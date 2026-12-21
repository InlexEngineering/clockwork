package toggldesktop

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"
)

// makeDB builds a cut-down copy of Toggl Desktop's schema with the columns
// Clockwork reads.
func makeDB(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "database.sqlite")
	db, err := sql.Open("sqlite", p)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stmts := []string{
		`CREATE TABLE Workspaces (Id INTEGER PRIMARY KEY, ServerId INTEGER, IsDeleted INTEGER NOT NULL DEFAULT 0, Name TEXT)`,
		`CREATE TABLE Users (Id INTEGER PRIMARY KEY, ApiToken TEXT NOT NULL, DefaultWorkspaceId INTEGER, ServerId INTEGER)`,
		`CREATE TABLE Projects (Id INTEGER PRIMARY KEY, ServerId INTEGER, Name TEXT NOT NULL, IsActive INTEGER NOT NULL, IsDeleted INTEGER NOT NULL)`,
		`CREATE TABLE TimeEntries (Id INTEGER PRIMARY KEY, ServerId INTEGER, Description TEXT NOT NULL, ProjectId INTEGER, Start INTEGER NOT NULL, Duration INTEGER, IsDeleted INTEGER NOT NULL, UserServerId INTEGER NOT NULL DEFAULT 3000001)`,
		`INSERT INTO Workspaces VALUES (1, 1000001, 0, 'Inlex')`,
		`INSERT INTO Users VALUES (1, 'tok', 1, 3000001)`,
		`INSERT INTO Projects VALUES (10, 214645568, 'EP-82 Pump upgrade', 1, 0), (11, 5, 'Old', 0, 0), (12, 6, 'Gone', 1, 1)`,
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	return p
}

func TestRead(t *testing.T) {
	p := makeDB(t)
	db, _ := sql.Open("sqlite", p)
	day := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	now := day.Add(10 * time.Hour)
	ins := func(id int64, desc string, proj any, start time.Time, dur any, deleted int) {
		if _, err := db.Exec(`INSERT INTO TimeEntries (ServerId, Description, ProjectId, Start, Duration, IsDeleted) VALUES (?,?,?,?,?,?)`,
			id, desc, proj, start.UnixMilli(), dur, deleted); err != nil {
			t.Fatal(err)
		}
	}
	ins(1, "yesterday", 10, day.Add(-2*time.Hour), 600, 0)
	ins(2, "PMP-2", 10, day.Add(8*time.Hour), 3600, 0)
	ins(3, "deleted", 10, day.Add(8*time.Hour), 3600, 1)
	ins(4, "ENG-1 running", nil, day.Add(9*time.Hour), nil, 0)
	if _, err := db.Exec(`INSERT INTO TimeEntries (ServerId, Description, Start, Duration, IsDeleted, UserServerId) VALUES (5, 'someone else', ?, 60, 0, 999)`, day.Add(8*time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	db.Close()

	s, err := Read(p, day, now)
	if err != nil {
		t.Fatal(err)
	}
	if s.WorkspaceID != 1000001 || s.UserID != 3000001 || s.APIToken != "tok" {
		t.Errorf("user/workspace = %+v", s)
	}
	if len(s.Projects) != 2 {
		t.Errorf("want 2 non-deleted projects, got %d", len(s.Projects))
	}
	if len(s.Entries) != 2 {
		t.Fatalf("want 2 entries today, got %+v", s.Entries)
	}
	if s.Entries[1].ProjectName != "EP-82 Pump upgrade" || s.Entries[1].Duration != time.Hour {
		t.Errorf("entry = %+v", s.Entries[1])
	}
	if s.Running == nil || s.Running.ServerID != 4 || s.Running.Duration != time.Hour {
		t.Errorf("running = %+v", s.Running)
	}
}

func TestRunningNegativeDuration(t *testing.T) {
	p := makeDB(t)
	db, _ := sql.Open("sqlite", p)
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	// A running entry that started yesterday must still be found.
	db.Exec(`INSERT INTO TimeEntries (ServerId, Description, Start, Duration, IsDeleted) VALUES (9, 'late', ?, -1, 0)`, now.Add(-20*time.Hour).UnixMilli())
	db.Close()
	s, err := Read(p, now.Add(-time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if s.Running == nil || s.Running.ServerID != 9 {
		t.Errorf("running = %+v", s.Running)
	}
	if len(s.Entries) != 0 {
		t.Errorf("entry started before 'since' shouldn't be listed: %+v", s.Entries)
	}
}

func TestMissing(t *testing.T) {
	if _, err := Read(filepath.Join(t.TempDir(), "nope.sqlite"), time.Now(), time.Now()); err != ErrNotFound {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestReadSeesUncheckpointedWAL(t *testing.T) {
	p := makeDB(t)
	db, _ := sql.Open("sqlite", p)
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0`); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	if _, err := db.Exec(`INSERT INTO TimeEntries (ServerId, Description, Start, Duration, IsDeleted) VALUES (1, 'in wal', ?, 60, 0)`, now.Add(-time.Hour).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	// db is still open, so the insert lives only in the -wal file.
	s, err := Read(p, now.Add(-2*time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Entries) != 1 || s.Entries[0].Description != "in wal" {
		t.Errorf("entries = %+v", s.Entries)
	}
}
