package main

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"github.com/InlexEngineering/clockwork/internal/config"
	"github.com/InlexEngineering/clockwork/internal/jira"
)

// The task popup: a task's priority, description and comments, opened by
// clicking its title. Everything is read from Jira when it opens and written
// back when it is saved.

type taskView struct {
	jira.Task
	URL           string
	Error         string
	Comments      []jira.Comment // the latest, newest first
	Total         int
	CommentsError string
}

// Older is how many comments aren't shown.
func (v taskView) Older() int { return v.Total - len(v.Comments) }

// handleTask answers with the popup's contents.
func (a *app) handleTask(w http.ResponseWriter, r *http.Request) {
	key := strings.ToUpper(r.PathValue("key"))
	jc, err := config.LoadJira()
	if err != nil || !jc.Complete() {
		http.Error(w, "Jira isn't set up", http.StatusServiceUnavailable)
		return
	}
	api := a.newJira(jc)
	view := taskView{URL: api.URL(key)}
	view.Task, err = api.Task(key)
	view.Key = key
	if err != nil {
		log.Printf("reading %s: %v", key, err)
		view.Error = err.Error()
	} else if view.Comments, view.Total, err = api.Comments(key); err != nil {
		log.Printf("reading comments on %s: %v", key, err)
		view.CommentsError = err.Error()
	}
	w.Header().Set("Cache-Control", "no-store")
	a.render(w, "task", view)
}

type taskReply struct {
	Error string `json:"error,omitempty"`
	// Edited reports that the priority and description are saved, even if
	// the comment then failed, so that only the comment is tried again.
	Edited bool   `json:"edited"`
	Text   string `json:"text,omitempty"` // what was saved
}

// handleTaskSave saves what was changed in the popup.
func (a *app) handleTaskSave(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	out := a.saveTask(r)
	if out.Error != "" {
		log.Printf("saving %s: %s", r.PathValue("key"), out.Error)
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
	api := a.newJira(jc)
	var edit jira.TaskEdit
	var saved []string
	if p := r.PostForm.Get("priority"); p != "" && p != r.PostForm.Get("was_priority") {
		edit.Priority = &p
		saved = append(saved, "priority")
	}
	if r.PostForm.Has("description") && r.PostForm.Has("was_description") {
		// Read it again: the parts the text box can't show are put back from
		// it, and somebody may have changed it in the meantime.
		task, err := api.Task(key)
		if err != nil {
			return taskReply{Error: "Couldn't read the task from Jira: " + err.Error()}
		}
		text := strings.TrimSpace(strings.ReplaceAll(r.PostForm.Get("description"), "\r\n", "\n"))
		if text != strings.TrimSpace(task.Desc.Text) {
			if task.Desc.ReadOnly || task.Desc.Version != r.PostForm.Get("was_description") {
				return taskReply{Error: "The description was changed in Jira while this was open. Copy your text, close this and open the task again."}
			}
			if edit.Description, err = task.Desc.Write(text); err != nil {
				return taskReply{Error: "Couldn't save the description: " + err.Error() + "."}
			}
			saved = append(saved, "description")
		}
	}
	if len(saved) > 0 {
		if err := api.EditTask(key, edit); err != nil {
			return taskReply{Error: "Couldn't save it in Jira: " + err.Error()}
		}
	}
	if c := strings.TrimSpace(r.PostForm.Get("comment")); c != "" {
		if err := api.AddComment(key, c); err != nil {
			problem := "Couldn't add the comment: " + err.Error()
			if len(saved) > 0 {
				problem = "Saved the " + strings.Join(saved, " and ") + ", but couldn't add the comment: " + err.Error()
			}
			return taskReply{Error: problem, Edited: true}
		}
		saved = append(saved, "comment")
	}
	if len(saved) == 0 {
		return taskReply{Edited: true, Text: "Nothing was changed on " + key + "."}
	}
	list := saved[len(saved)-1]
	if rest := saved[:len(saved)-1]; len(rest) > 0 {
		list = strings.Join(rest, ", ") + " and " + list
	}
	return taskReply{Edited: true, Text: "Saved the " + list + " on " + key + " in Jira."}
}
