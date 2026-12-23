package jira

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// subtaskJira has ENG-3, a subtask of ENG-2 "Design work" in epic ENG-1.
func subtaskJira(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/rest/api/3/myself" {
			io.WriteString(w, `{"accountId":"me"}`)
			return
		}
		var req struct{ JQL string }
		json.NewDecoder(r.Body).Decode(&req)
		task := `{"key":"ENG-2","fields":{"summary":"Design work","project":{"key":"ENG"},"issuetype":{"name":"Task","hierarchyLevel":0},
			"subtasks":[{"key":"ENG-3","fields":{"status":{"statusCategory":{"key":"new"}}}},{"key":"ENG-4","fields":{"status":{"statusCategory":{"key":"done"}}}}],
			"parent":{"key":"ENG-1","fields":{"summary":"EP-82 Pump upgrade","issuetype":{"hierarchyLevel":1}}}}}`
		sub := `{"key":"ENG-3","fields":{"summary":"Draw it","project":{"key":"ENG"},"issuetype":{"name":"Sub-task","subtask":true,"hierarchyLevel":-1},
			"parent":{"key":"ENG-2","fields":{"summary":"Design work","issuetype":{"hierarchyLevel":0}}},
			"worklog":{"total":1,"worklogs":[{"author":{"accountId":"me","displayName":"Sam"},"started":"2026-12-22T09:00:00.000+0000","timeSpentSeconds":3600}]}}}`
		issues := task + "," + sub
		switch {
		case strings.Contains(req.JQL, "worklogDate"):
			issues = sub
		case strings.HasPrefix(req.JQL, "key"):
			issues = task
		}
		io.WriteString(w, `{"isLast":true,"issues":[`+issues+`]}`)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, "a@b.c", "t")
}

func TestSubtasksAreNotListed(t *testing.T) {
	c := subtaskJira(t)
	for name, list := range map[string]func() ([]Issue, error){"mine": c.MyOpenWork, "team": c.TeamOpenWork} {
		if is, err := list(); err != nil || len(is) != 1 || is[0].Key != "ENG-2" || is[0].Subtasks != 2 || is[0].SubtasksDone != 1 {
			t.Errorf("%s = %+v, %v", name, is, err)
		}
	}
}

func TestTimeOnSubtaskCountsForItsTask(t *testing.T) {
	c := subtaskJira(t)
	from := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	ws, err := c.TeamWorklogs(from, from.AddDate(0, 0, 7))
	if err != nil || len(ws) != 1 {
		t.Fatalf("worklogs = %+v, %v", ws, err)
	}
	if w := ws[0]; w.Key != "ENG-2" || w.Summary != "Design work" || w.ParentKey != "ENG-1" || w.ParentSummary != "EP-82 Pump upgrade" || !w.ParentIsEpic || w.Duration != time.Hour || w.Author != "Sam" {
		t.Errorf("worklog = %+v", w)
	}
	last, err := c.MyLastWorklogs(from)
	if err != nil || len(last) != 1 || last["ENG-2"].IsZero() {
		t.Errorf("last worked on = %v, %v", last, err)
	}
}

func TestAddSubtask(t *testing.T) {
	var sent []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			b, _ := io.ReadAll(r.Body)
			sent = append(sent, r.Method+" "+r.URL.Path+" "+string(b))
		case r.URL.Path == "/rest/api/3/issue/createmeta/ENG/issuetypes":
			io.WriteString(w, `{"issueTypes":[{"id":"6","name":"Task","subtask":false},{"id":"7","name":"Sub-task","subtask":true}]}`)
		default:
			io.WriteString(w, `{"issueTypes":[{"id":"6","name":"Task","subtask":false}]}`)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "t")
	if err := c.AddSubtask("ENG-5", " Draw it "); err != nil {
		t.Fatal(err)
	}
	want := `POST /rest/api/3/issue {"fields":{"issuetype":{"id":"7"},"parent":{"key":"ENG-5"},"project":{"key":"ENG"},"summary":"Draw it"}}`
	if len(sent) != 1 || sent[0] != want {
		t.Errorf("sent %q", sent)
	}
	for _, bad := range [][2]string{{"ENG-5", " "}, {"EP-17", "x"}, {"DESK-1", "x"}, {"../x", "x"}} {
		if c.AddSubtask(bad[0], bad[1]) == nil || len(sent) != 1 {
			t.Errorf("%q must be refused", bad)
		}
	}
}

func TestSetSubtaskDone(t *testing.T) {
	var moves []string
	names := `{"id":"1","to":{"name":"Rejected","statusCategory":{"key":"done"}}},{"id":"2","to":{"name":"Inbox","statusCategory":{"key":"new"}}}`
	extra := `,{"id":"3","to":{"name":"Done","statusCategory":{"key":"done"}}},{"id":"4","to":{"name":"To Do","statusCategory":{"key":"new"}}}`
	now := "new"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method != http.MethodGet:
			b, _ := io.ReadAll(r.Body)
			moves = append(moves, string(b))
		case strings.HasSuffix(r.URL.Path, "/transitions"):
			io.WriteString(w, `{"transitions":[`+names+extra+`]}`)
		default:
			io.WriteString(w, `{"key":"ENG-6","fields":{"status":{"statusCategory":{"key":"`+now+`"}},"issuetype":{"subtask":true,"hierarchyLevel":-1},"parent":{"key":"ENG-5"}}}`)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "a@b.c", "t")
	try := func(task string, done, ok bool, want string) {
		t.Helper()
		moves = nil
		if err := c.SetSubtaskDone(task, "ENG-6", done); (err == nil) != ok || strings.Join(moves, "") != want {
			t.Errorf("SetSubtaskDone(%s, %v): %v, sent %q", task, done, err, moves)
		}
	}
	try("ENG-5", true, true, `{"transition":{"id":"3"}}`)
	try("ENG-5", false, true, "") // isn't done anyway
	try("ENG-9", true, false, "") // another task's
	now = "done"
	try("ENG-5", false, true, `{"transition":{"id":"4"}}`)
	extra = ""
	try("ENG-5", false, true, `{"transition":{"id":"2"}}`)
	now = "new"
	try("ENG-5", true, false, "") // never Rejected instead
}
