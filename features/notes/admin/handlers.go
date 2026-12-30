package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"chameth.com/chameth.com/features/media"
	"chameth.com/chameth.com/features/notes"
	"chameth.com/chameth.com/features/notes/admin/templates"
	"chameth.com/chameth.com/features/routing"
	"chameth.com/chameth.com/features/syndications"
	parenttemplates "chameth.com/chameth.com/templates"
	"go.temporal.io/sdk/client"
)

func RegisterRoutes(rm *routing.Manager, tc client.Client) {
	rm.Admin.HandleFunc("GET /notes", handleList)
	rm.Admin.HandleFunc("POST /notes", handleCreate(tc))
	rm.Admin.HandleFunc("POST /notes/images", handleUploadImage)
	rm.Admin.HandleFunc("POST /notes/images/{id}/suggest-alt", handleSuggestAlt(tc))
	rm.Admin.HandleFunc("POST /notes/images/{id}/delete", handleDeleteImage)
	rm.Admin.HandleFunc("POST /api/notes", handleAPICreate(tc))
}

func handleList(w http.ResponseWriter, r *http.Request) {
	renderList(w, r, http.StatusOK, templates.NotesData{})
}

func handleCreate(tc client.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		text := r.FormValue("text")
		images, err := formImages(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		_, err = publish(r.Context(), tc, text, images)
		if invalid := (invalidNoteError{}); errors.As(err, &invalid) {
			renderList(
				w,
				r,
				http.StatusBadRequest,
				templates.NotesData{Text: text, Images: images, Error: invalid.Error()},
			)
			return
		} else if err != nil {
			http.Error(w, "Failed to post note", http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, "/notes", http.StatusSeeOther)
	}
}

// formImages reads the images submitted with a note. Each has one image_id
// and one image_alt, in the order they should appear.
func formImages(r *http.Request) ([]notes.Image, error) {
	ids, alts := r.Form["image_id"], r.Form["image_alt"]
	if len(ids) != len(alts) {
		return nil, errors.New("each image needs an image_id and an image_alt")
	}

	images := make([]notes.Image, len(ids))
	for i := range ids {
		id, err := strconv.Atoi(ids[i])
		if err != nil {
			return nil, fmt.Errorf("invalid image ID %q", ids[i])
		}
		images[i] = notes.Image{MediaID: id, Alt: strings.TrimSpace(alts[i])}
	}
	return images, nil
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

		id, err := publish(r.Context(), tc, req.Text, nil)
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
func publish(ctx context.Context, tc client.Client, text string, images []notes.Image) (int, error) {
	text, err := notes.Prepare(text)
	if err != nil {
		return 0, invalidNoteError{err}
	}
	if len(images) > notes.MaxImages {
		return 0, invalidNoteError{fmt.Errorf("note has %d images, the limit is %d", len(images), notes.MaxImages)}
	}

	id, err := notes.CreateNote(ctx, text, images)
	if errors.Is(err, notes.ErrImageUnavailable) {
		return 0, invalidNoteError{err}
	} else if err != nil {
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

// handleUploadImage stores the request's "image" file for the note being
// written, and responds with the HTML of its part of the form.
func handleUploadImage(w http.ResponseWriter, r *http.Request) {
	file, header, err := r.FormFile("image")
	if err != nil {
		http.Error(w, "No image uploaded", http.StatusBadRequest)
		return
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		http.Error(w, "Failed to read image", http.StatusInternalServerError)
		return
	}

	parsed, err := notes.ParseImage(data)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	image, err := notes.StoreDraftImage(r.Context(), parsed, header.Filename)
	if err != nil {
		slog.Error("Failed to store note image", "filename", header.Filename, "error", err)
		http.Error(w, "Failed to store image", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusCreated)
	if err := templates.RenderNoteImage(w, *image); err != nil {
		slog.Error("Failed to render note image", "error", err)
	}
}

// handleSuggestAlt responds with suggested alt text for a draft image, as
// plain text.
func handleSuggestAlt(tc client.Client) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		image, ok := draftImage(w, r)
		if !ok {
			return
		}

		alt, err := suggestAlt(r.Context(), tc, parenttemplates.SiteURL()+image.Path, r.FormValue("note"))
		if err != nil {
			slog.Error("Failed to suggest alt text", "id", image.MediaID, "error", err)
			http.Error(w, "Failed to suggest alt text", http.StatusBadGateway)
			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(alt))
	}
}

// suggestAlt asks German Mall to describe the image at the given public URL.
// The draft text, if there is any, tells it which details matter most.
func suggestAlt(ctx context.Context, tc client.Client, imageURL, draft string) (string, error) {
	type gmAttachment struct {
		URL string `json:"url"`
	}
	type gmRequest struct {
		Workflow    string            `json:"workflow"`
		Client      string            `json:"client"`
		Args        map[string]string `json:"args"`
		Attachments []gmAttachment    `json:"attachments"`
	}

	args := map[string]string{}
	if strings.TrimSpace(draft) != "" {
		args["note"] = draft
	}

	run, err := tc.ExecuteWorkflow(ctx,
		client.StartWorkflowOptions{
			TaskQueue: "germanmall",
			// Queueing included: above the five minutes German Mall allows its
			// provider call.
			WorkflowExecutionTimeout: 10 * time.Minute,
		},
		"germanmall.Execute",
		gmRequest{
			Workflow: "suggest-note-alt-text",
			Client:   "chameth.com",
			Args:     args,
			Attachments: []gmAttachment{
				{URL: imageURL},
			},
		},
	)
	if err != nil {
		return "", fmt.Errorf("failed to start workflow: %w", err)
	}

	var result struct {
		Status string `json:"status"`
		Output struct {
			Alt string `json:"alt"`
		} `json:"output"`
	}
	if err := run.Get(ctx, &result); err != nil {
		return "", err
	}
	if result.Status != "ok" {
		return "", fmt.Errorf("german mall returned status %q", result.Status)
	}
	alt := strings.TrimSpace(result.Output.Alt)
	if alt == "" {
		return "", errors.New("german mall returned no alt text")
	}
	return alt, nil
}

func handleDeleteImage(w http.ResponseWriter, r *http.Request) {
	image, ok := draftImage(w, r)
	if !ok {
		return
	}

	if err := media.DeleteMedia(r.Context(), image.MediaID); err != nil {
		slog.Error("Failed to delete note image", "id", image.MediaID, "error", err)
		http.Error(w, "Failed to delete image", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// draftImage returns the draft image the request's path refers to, writing an
// error response and returning false if there isn't one.
func draftImage(w http.ResponseWriter, r *http.Request) (*notes.Image, bool) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Invalid image ID", http.StatusBadRequest)
		return nil, false
	}

	image, err := notes.GetDraftImage(r.Context(), id)
	if errors.Is(err, notes.ErrImageUnavailable) {
		http.Error(w, err.Error(), http.StatusNotFound)
		return nil, false
	} else if err != nil {
		slog.Error("Failed to get note image", "id", id, "error", err)
		http.Error(w, "Failed to retrieve image", http.StatusInternalServerError)
		return nil, false
	}
	return image, true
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
