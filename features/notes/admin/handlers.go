package admin

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"chameth.com/chameth.com/features/notes"
	"chameth.com/chameth.com/features/notes/admin/templates"
	"chameth.com/chameth.com/features/routing"
	"chameth.com/chameth.com/features/syndications"
	"go.temporal.io/sdk/client"
)

func RegisterRoutes(rm *routing.Manager, tc client.Client) {
	rm.Admin.HandleFunc("GET /notes", handleList)
	rm.Admin.HandleFunc("POST /notes", handleCreate(tc))
	rm.Admin.HandleFunc("POST /api/notes", handleAPICreate(tc))
}

func handleList(w http.ResponseWriter, r *http.Request) {
	renderList(w, r, http.StatusOK, templates.NotesData{})
}

func handleCreate(tc client.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		text := r.FormValue("text")
		_, err := publish(r.Context(), tc, text)
		if invalid := (invalidNoteError{}); errors.As(err, &invalid) {
			renderList(w, r, http.StatusBadRequest, templates.NotesData{Text: text, Error: invalid.Error()})
			return
		} else if err != nil {
			http.Error(w, "Failed to post note", http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, "/notes", http.StatusSeeOther)
	}
}

func handleAPICreate(tc client.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid JSON body", http.StatusBadRequest)
			return
		}

		id, err := publish(r.Context(), tc, req.Text)
		if invalid := (invalidNoteError{}); errors.As(err, &invalid) {
			http.Error(w, invalid.Error(), http.StatusBadRequest)
			return
		} else if err != nil {
			http.Error(w, "Failed to post note", http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		if err := json.NewEncoder(w).Encode(struct {
			ID int `json:"id"`
		}{id}); err != nil {
			slog.Error("Failed to write API response", "error", err)
		}
	}
}

type invalidNoteError struct {
	error
}

// publish saves a note and starts posting it to Bluesky. A note that fails to
// start syndicating is still published: syndication picks it up again when
// the worker next starts.
func publish(ctx context.Context, tc client.Client, text string) (int, error) {
	text, err := notes.Prepare(text)
	if err != nil {
		return 0, invalidNoteError{err}
	}

	id, err := notes.CreateNote(ctx, text)
	if err != nil {
		slog.Error("Failed to create note", "error", err)
		return 0, err
	}

	note, err := notes.GetNoteByID(ctx, id)
	if err != nil {
		slog.Error("Failed to get new note for syndication", "id", id, "error", err)
		return id, nil
	}
	if err := syndications.SyndicateNote(ctx, tc, note.ID, note.Path, note.CreatedAt); err != nil {
		slog.Error("Failed to start note syndication", "id", id, "error", err)
	}
	return id, nil
}

func renderList(w http.ResponseWriter, r *http.Request, status int, data templates.NotesData) {
	all, err := notes.GetAllNotes(r.Context())
	if err != nil {
		http.Error(w, "Failed to retrieve notes", http.StatusInternalServerError)
		return
	}
	data.Notes = all
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := templates.RenderNotes(w, data); err != nil {
		slog.Error("Failed to render notes admin page", "error", err)
	}
}
