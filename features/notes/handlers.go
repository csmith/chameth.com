package notes

import (
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"

	"chameth.com/chameth.com/content"
	"chameth.com/chameth.com/features/notes/templates"
	"chameth.com/chameth.com/features/routing"
	"chameth.com/chameth.com/features/shortcodes"
	parenttemplates "chameth.com/chameth.com/templates"
)

func RegisterContentTypes(rm *routing.Manager) {
	rm.RegisterContentType("note", handleNote)
}

func RegisterRoutes(rm *routing.Manager) {
	rm.Public.HandleFunc("GET /notes/{$}", handleNotes)
}

func RegisterShortcodes(mgr *shortcodes.Manager) {
	mgr.Register("note", renderNoteShortcode)
}

func handleNote(w http.ResponseWriter, r *http.Request) {
	note, err := GetNoteByPath(r.Context(), r.URL.Path)
	if err != nil {
		slog.Error("Failed to find note by path", "error", err, "path", r.URL.Path)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	if note.Path != r.URL.Path {
		http.Redirect(w, r, note.Path, http.StatusPermanentRedirect)
		return
	}

	rendered, err := renderNote(note)
	if err != nil {
		slog.Error("Failed to render note", "error", err, "path", r.URL.Path)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	pageData := content.CreatePageData(
		r.Context(),
		"Note from "+friendlyDate(note),
		note.Path,
		parenttemplates.OpenGraphHeaders{Type: "article"},
	)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	err = templates.RenderNotePage(w, templates.NotePageData{
		PageData: pageData,
		Note:     rendered,
		Date:     friendlyDate(note),
	})
	if err != nil {
		slog.Error("Failed to render note template", "error", err, "path", r.URL.Path)
	}
}

func handleNotes(w http.ResponseWriter, r *http.Request) {
	all, err := GetAllNotes(r.Context())
	if err != nil {
		slog.Error("Failed to get notes", "error", err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	rendered := make([]template.HTML, len(all))
	for i := range all {
		rendered[i], err = renderNote(&all[i])
		if err != nil {
			slog.Error("Failed to render note", "error", err, "id", all[i].ID)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			return
		}
	}

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	err = templates.RenderNotes(w, templates.NotesData{
		PageData: content.CreatePageData(r.Context(), "Notes", "/notes/", parenttemplates.OpenGraphHeaders{}),
		Notes:    rendered,
	})
	if err != nil {
		slog.Error("Failed to render notes template", "error", err)
	}
}

func renderNoteShortcode(args []string, ctx *shortcodes.Context) (string, error) {
	if len(args) != 1 {
		return "", errors.New("note shortcode takes one argument, the note ID")
	}
	id, err := strconv.Atoi(args[0])
	if err != nil {
		return "", fmt.Errorf("invalid note ID %q: %w", args[0], err)
	}

	note, err := GetNoteByID(ctx, id)
	if err != nil {
		return "", fmt.Errorf("failed to get note %d: %w", id, err)
	}

	rendered, err := renderNote(note)
	return string(rendered), err
}

func renderNote(note *Note) (template.HTML, error) {
	images := make([]templates.NoteImage, len(note.Images))
	for i, img := range note.Images {
		images[i] = templates.NoteImage{Path: img.Path, Alt: img.Alt, Width: img.Width, Height: img.Height}
	}
	return templates.RenderNote(templates.NoteData{
		Content:  Render(note.Text),
		Path:     note.Path,
		Iso:      note.CreatedAt.Format("2006-01-02T15:04:05Z07:00"),
		Friendly: friendlyDate(note),
		Images:   images,
	})
}

func friendlyDate(note *Note) string {
	return note.CreatedAt.Format("Jan 2, 2006")
}
