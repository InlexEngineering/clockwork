package main

import (
	"log"
	"sync"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
	"github.com/InlexEngineering/clockwork/internal/timelog"
)

const (
	// syncEvery is how long time read back from Jira is good for before a
	// page reads it again.
	syncEvery = time.Minute
	// jiraSettles is how long to leave Jira alone after changing a worklog.
	// Its search takes a moment to catch up, and until then it would undo
	// the change here.
	jiraSettles = time.Minute
)

// syncState is what syncEntries remembers between reads.
type syncState struct {
	mu      sync.Mutex
	read    map[string]time.Time // when each period was last read
	changed time.Time            // when Clockwork last changed a worklog
}

// jiraTimeChanged notes that Clockwork is changing worklogs, so a read of
// Jira from around now isn't trusted.
func (a *app) jiraTimeChanged() {
	a.sync.mu.Lock()
	a.sync.changed = a.now()
	a.sync.mu.Unlock()
}

// forgetSync makes the next page read the user's time from Jira again.
func (a *app) forgetSync() {
	a.sync.mu.Lock()
	a.sync.read = nil
	a.sync.mu.Unlock()
}

// syncEntries brings the entries that started in [from, to) in step with the
// user's worklogs in Jira, so time logged from another computer shows here
// too. Entries that aren't in Jira yet are left alone. It never changes
// anything in Jira. If Jira can't be read, the entries stay as they are.
func (a *app) syncEntries(jc config.Jira, from, to time.Time) {
	period := from.Format("2006-01-02") + " " + to.Format("2006-01-02")
	a.sync.mu.Lock()
	now := a.now()
	if now.Sub(a.sync.changed) < jiraSettles || now.Sub(a.sync.read[period]) < syncEvery {
		a.sync.mu.Unlock()
		return
	}
	if a.sync.read == nil {
		a.sync.read = map[string]time.Time{}
	}
	a.sync.read[period] = now
	a.sync.mu.Unlock()

	found, gone, err := a.readJiraTime(jc, from, to)
	if err != nil {
		log.Printf("reading your time from Jira: %v", err)
		return
	}

	a.sync.mu.Lock()
	defer a.sync.mu.Unlock()
	if a.now().Sub(a.sync.changed) < jiraSettles {
		delete(a.sync.read, period) // changed while reading: read it again later
		return
	}
	n, err := a.store.Sync(found, gone)
	if err != nil {
		log.Printf("saving your time from Jira: %v", err)
	} else if n > 0 {
		log.Printf("updated %d %s from Jira", n, plural(n, "entry", "entries"))
	}
}

// readJiraTime reads the user's worklogs that started in [from, to), and
// which of the entries here have had their worklog deleted.
func (a *app) readJiraTime(jc config.Jira, from, to time.Time) (found []timelog.Logged, gone []string, err error) {
	jcl := a.newJira(jc)
	ws, err := jcl.MyWorklogs(from, to)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	add := func(w jira.MyWorklog) {
		seen[w.ID] = true
		found = append(found, timelog.Logged{WorklogID: w.ID, Key: w.Key, Summary: w.Summary,
			Start: w.Started, End: w.Started.Add(w.Duration)})
	}
	for _, w := range ws {
		add(w)
	}

	entries, err := a.store.Entries(from, to)
	if err != nil {
		return nil, nil, err
	}
	// A sent entry that the search didn't find may be deleted, or moved to
	// another day, or just not in the search yet. Its task knows which.
	missing := map[string][]string{}
	for _, e := range entries {
		if e.WorklogID != "" && !seen[e.WorklogID] {
			missing[e.Key] = append(missing[e.Key], e.WorklogID)
		}
	}
	for key, ids := range missing {
		on, err := jcl.WorklogsOn(key)
		if err != nil {
			// The task may be deleted or hidden: keep the entries.
			log.Printf("checking your time on %s: %v", key, err)
			continue
		}
		there := map[string]jira.MyWorklog{}
		for _, w := range on {
			there[w.ID] = w
		}
		for _, id := range ids {
			if w, ok := there[id]; ok {
				add(w)
			} else {
				gone = append(gone, id)
			}
		}
	}
	return found, gone, nil
}
