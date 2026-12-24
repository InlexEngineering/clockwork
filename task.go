package main

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
)

// The task popup: a task's status, assignee, priority, description and
// comments, opened by clicking its title. Everything is read from Jira when it opens and written
// back when it is saved.

type taskView struct {
	jira.Task
	URL           string
	LinkTo        func(key string) string
	CanAddSubtask bool
	SubtaskError  string // why a subtask couldn't be added or changed
	Error         string
	Statuses      []string // it can be moved to, none if it can't be
	People        []jira.Person
	Comments      []jira.Comment // the latest, newest first
	Total         int
	CommentsError string
}

// Older is how many comments aren't shown.
func (v taskView) Older() int { return v.Total - len(v.Comments) }

// CanFinish says if Jira lets it be moved to Done from where it is.
func (v taskView) CanFinish() bool {
	return slices.ContainsFunc(v.Statuses, func(s string) bool { return strings.EqualFold(s, "Done") })
}

// handleTask answers with the popup's contents.
func (a *app) handleTask(w http.ResponseWriter, r *http.Request) {
	key := strings.ToUpper(r.PathValue("key"))
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Error(w, "Jira isn't set up", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, "task", readTask(a.newJira(jc), key))
}

// readTask reads everything the popup shows, at the same time. Only the task
// itself is essential: the rest is left out if it can't be read.
func readTask(api jiraAPI, key string) taskView {
	view := taskView{URL: api.URL(key), LinkTo: api.URL}
	var taskErr, statusErr, peopleErr, commentsErr, typeErr error
	var subtaskType string
	var wg sync.WaitGroup
	wg.Go(func() { view.Task, taskErr = api.Task(key) })
	wg.Go(func() { view.Statuses, statusErr = api.Statuses(key) })
	wg.Go(func() { view.People, peopleErr = api.Assignees(key) })
	wg.Go(func() { view.Comments, view.Total, commentsErr = api.Comments(key) })
	wg.Go(func() { space, _, _ := strings.Cut(key, "-"); subtaskType, typeErr = api.SubtaskType(space) })
	wg.Wait()
	view.Key = key
	for _, err := range []error{taskErr, statusErr, peopleErr, commentsErr, typeErr} {
		if err != nil {
			log.Printf("reading %s: %v", key, err)
		}
	}
	if taskErr != nil {
		view.Error = taskErr.Error()
	}
	if commentsErr != nil {
		view.CommentsError = commentsErr.Error()
	}
	// Some Jira spaces, such as service desks, have no subtasks.
	view.CanAddSubtask = subtaskType != "" && !view.Standing && !view.IsSubtask
	view.Statuses = slices.DeleteFunc(view.Statuses, func(s string) bool { return strings.EqualFold(s, view.Status) })
	if view.Standing { // stays open, and nobody's
		view.Statuses, view.People = nil, nil
	}
	if !view.CanAssign {
		view.People = nil
	}
	if len(view.People) > 0 && view.AssigneeID != "" && !slices.ContainsFunc(view.People, func(p jira.Person) bool { return p.ID == view.AssigneeID }) {
		view.People = append(view.People, jira.Person{ID: view.AssigneeID, Name: view.Assignee})
	}
	return view
}

type taskReply struct {
	Error string `json:"error,omitempty"`
	// Saved names the fields that are saved, also when a later one failed,
	// so that only the rest is tried again.
	Saved []string `json:"saved"`
	// Reload is set when the lists behind the popup are out of date.
	Reload bool   `json:"reload"`
	Text   string `json:"text,omitempty"` // what was saved
}

// handleTaskSave saves what was changed in the popup.
func (a *app) handleTaskSave(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	out := a.saveTask(r)
	if out.Error != "" {
		log.Printf("saving %s: %s", r.PathValue("key"), out.Error)
	} else if out.Reload {
		a.setFlash("ok", out.Text) // shown by the page as it loads again
	}
	if err := json.NewEncoder(w).Encode(out); err != nil {
		log.Printf("saving a task: %v", err)
	}
}

func (a *app) saveTask(r *http.Request) taskReply {
	key := strings.ToUpper(r.PathValue("key"))
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		return taskReply{Error: "Set up Jira in Settings first."}
	}
	if err := r.ParseForm(); err != nil {
		return taskReply{Error: "Couldn't read the form."}
	}
	api, form := a.newJira(jc), r.PostForm
	// changed returns a field's new value, if it has one.
	changed := func(name string) (string, bool) {
		v := form.Get(name)
		return v, form.Has(name) && form.Has("was_"+name) && v != form.Get("was_"+name)
	}
	var out taskReply
	fail := func(what string, err error) taskReply {
		out.Error = "Couldn't " + what + ": " + err.Error()
		if len(out.Saved) > 0 {
			out.Error = "Saved the " + wordList(out.Saved) + ", but couldn't " + what + ": " + err.Error()
		}
		return out
	}

	var edit jira.TaskEdit
	var fields []string
	if p, ok := changed("priority"); ok && p != "" {
		edit.Priority = &p
		fields = append(fields, "priority")
	}
	if id, ok := changed("assignee"); ok {
		edit.Assignee = &id
		fields = append(fields, "assignee")
	}
	if form.Has("description") && form.Has("was_description") {
		// Read it again: the parts the text box can't show are put back from
		// it, and somebody may have changed it in the meantime.
		task, err := api.Task(key)
		if err != nil {
			return fail("read the task from Jira", err)
		}
		text := strings.TrimSpace(strings.ReplaceAll(form.Get("description"), "\r\n", "\n"))
		if text != strings.TrimSpace(task.Desc.Text) {
			if task.Desc.ReadOnly || task.Desc.Version != form.Get("was_description") {
				return taskReply{Error: "The description was changed in Jira while this was open. Copy your text, close this and open the task again."}
			}
			if edit.Description, err = task.Desc.Write(text); err != nil {
				return fail("save the description", err)
			}
			fields = append(fields, "description")
		}
	}
	if len(fields) > 0 {
		if err := api.EditTask(key, edit); err != nil {
			return fail("save it in Jira", err)
		}
		out.Saved = append(out.Saved, fields...)
		if edit.Assignee != nil {
			out.Reload = true
		}
	}
	// The comment goes before the status, so that one saying why a task is
	// done is there by the time it is.
	if c := strings.TrimSpace(form.Get("comment")); c != "" {
		if err := api.AddComment(key, c); err != nil {
			a.refreshAfter(jc, out.Reload)
			return fail("add the comment", err)
		}
		out.Saved = append(out.Saved, "comment")
	}
	if status, ok := changed("status"); ok {
		project, _, _ := strings.Cut(key, "-")
		moved, err := api.TransitionTo(key, project, status)
		if err == nil && !moved {
			err = errors.New("Jira doesn't allow that from the status it has now")
		}
		if err != nil {
			a.refreshAfter(jc, out.Reload)
			return fail("move it to "+status, err)
		}
		out.Saved = append(out.Saved, "status")
		out.Reload = true
	}
	a.refreshAfter(jc, out.Reload)
	switch {
	case len(out.Saved) == 0:
		out.Text = "Nothing was changed on " + key + "."
	case len(out.Saved) == 1 && out.Saved[0] == "status":
		out.Text = "Moved " + key + " to " + form.Get("status") + " in Jira."
	default:
		out.Text = "Saved the " + wordList(out.Saved) + " on " + key + " in Jira."
	}
	return out
}

// refreshAfter reads the task lists again if a change made them out of date.
func (a *app) refreshAfter(jc config.Jira, changed bool) {
	if !changed {
		return
	}
	if _, err := a.cachedIssues(jc, true); err != nil {
		log.Printf("reading the tasks again: %v", err)
	}
}

// wordList writes "a", "a and b" or "a, b and c".
func wordList(words []string) string {
	last := len(words) - 1
	if last < 1 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:last], ", ") + " and " + words[last]
}
