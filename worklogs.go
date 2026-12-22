package main

import (
	"log"
	"time"

	"github.com/InlexEngineering/clockwork/internal/config"
)

// retryEvery is how often entries that couldn't be sent to Jira are tried
// again in the background.
const retryEvery = 5 * time.Minute

// sendWorklogs sends every stopped entry that isn't in Jira yet as a worklog
// on its task, and returns how many were sent and how many failed. Failed
// ones keep their error and are tried again later.
func (a *app) sendWorklogs(jc config.Jira) (sent, failed int) {
	if !jc.Complete() {
		return 0, 0
	}
	a.sendMu.Lock()
	defer a.sendMu.Unlock()
	un, err := a.store.Unsent()
	if err != nil {
		log.Printf("reading unsent entries: %v", err)
		return 0, 0
	}
	if len(un) == 0 {
		return 0, 0
	}
	a.jiraTimeChanged()
	defer a.jiraTimeChanged()
	jcl := a.newJira(jc)
	for _, e := range un {
		id, err := jcl.AddWorklog(e.Key, e.Start, e.Duration(e.End))
		if err != nil {
			failed++
			log.Printf("logging %s in Jira: %v", e.Key, err)
			a.store.MarkFailed(e.ID, err.Error())
			continue
		}
		sent++
		a.store.MarkSent(e.ID, id)
	}
	return sent, failed
}

// retryWorklogs keeps trying to send entries that couldn't be sent, for
// example because the PC was offline when the timer stopped.
func (a *app) retryWorklogs() {
	for {
		time.Sleep(retryEvery)
		if jc, err := config.LoadJira(); err == nil {
			a.sendWorklogs(jc)
		}
	}
}
