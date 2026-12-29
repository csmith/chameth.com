package admin

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"chameth.com/chameth.com/content"
	"chameth.com/chameth.com/features/posts"
	"chameth.com/chameth.com/features/routing"
	"github.com/csmith/aca"
)

const apiDescription = `Admin API

Requests need "Authorization: Bearer <token>", an access token from the admin
login's OpenID Connect issuer whose audience is this site's base URL.

GET /api/posts
    Every post, drafts included, newest first within drafts then published.
    Add ?drafts=true for drafts only. Each post has id, path, title, date
    (YYYY-MM-DD), format ("long" or "short"), published and words.

GET /api/posts/{id}
    One post, with the same fields plus content: the stored source, with
    shortcodes unrendered.

POST /api/posts
    Creates an unpublished draft from a JSON body:
        {"title": "...", "content": "...", "format": "long", "date": "2026-11-29"}
    title is required. format defaults to "long", date to today. Responds
    201 with {"id": ..., "edit_url": "..."}, the draft's edit page.

Posts can't be updated, published or deleted through the API.

POST /api/notes
    Publishes a note immediately from a JSON body:
        {"text": "..."}
    text is required, and must fit in a Bluesky post (300 characters). Responds
    201 with {"id": ...}; the note is then posted to Bluesky in the background.
    Invalid text gets a 400 with the reason as plain text.

POST /api/media/upload
    Stores media from a multipart/form-data body with one or more "files"
    parts, each with a filename and Content-Type. Files whose names differ
    only by extension are grouped, with the png or jpeg as the original and
    the rest as its variants. Responds 204 with no body. Errors have the
    reason as plain text; files stored before an error are kept.

POST /api/media/{id}/replace
    Replaces the content of an existing image and its variants, keeping their
    IDs, filenames and paths. {id} is the original's media ID. Takes "files"
    parts as for upload, for one image. Files are matched to the existing ones
    by format, detected from their data, so there must be exactly one for each
    format the image already has. Responds 204 with no body. Errors have the
    reason as plain text, and leave everything unchanged.
`

func registerAPIRoutes(rm *routing.Manager) {
	rm.Admin.HandleFunc("GET /api/{$}", handleAPIDescription)
	rm.Admin.HandleFunc("GET /api/posts", handleAPIListPosts)
	rm.Admin.HandleFunc("GET /api/posts/{id}", handleAPIGetPost)
	rm.Admin.HandleFunc("POST /api/posts", handleAPICreateDraft)
}

type apiPost struct {
	ID        int    `json:"id"`
	Path      string `json:"path"`
	Title     string `json:"title"`
	Date      string `json:"date"`
	Format    string `json:"format"`
	Published bool   `json:"published"`
	Words     int    `json:"words"`
	Content   string `json:"content,omitempty"`
}

func toAPIPost(p posts.PostMetadata) apiPost {
	return apiPost{
		ID:        p.ID,
		Path:      p.Path,
		Title:     p.Title,
		Date:      p.Date.Format(time.DateOnly),
		Format:    p.Format,
		Published: p.Published,
		Words:     p.Words,
	}
}

func handleAPIDescription(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte(apiDescription))
}

func handleAPIListPosts(w http.ResponseWriter, r *http.Request) {
	list, err := posts.GetDraftPosts(r.Context())
	if err == nil && r.URL.Query().Get("drafts") != "true" {
		var published []posts.PostMetadata
		published, err = posts.GetAllPosts(r.Context())
		list = append(list, published...)
	}
	if err != nil {
		slog.Error("Failed to list posts for API", "error", err)
		http.Error(w, "Failed to list posts", http.StatusInternalServerError)
		return
	}

	res := make([]apiPost, len(list))
	for i, p := range list {
		res[i] = toAPIPost(p)
	}
	writeJSON(w, http.StatusOK, res)
}

func handleAPIGetPost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.Error(w, "Invalid post ID", http.StatusBadRequest)
		return
	}

	post, err := posts.GetPostByID(r.Context(), id)
	if errors.Is(err, sql.ErrNoRows) {
		http.Error(w, "Post not found", http.StatusNotFound)
		return
	} else if err != nil {
		slog.Error("Failed to get post for API", "id", id, "error", err)
		http.Error(w, "Failed to get post", http.StatusInternalServerError)
		return
	}

	res := toAPIPost(post.PostMetadata)
	res.Content = post.Content
	writeJSON(w, http.StatusOK, res)
}

func handleAPICreateDraft(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Format  string `json:"format"`
		Date    string `json:"date"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Invalid JSON body", http.StatusBadRequest)
		return
	}
	if req.Title == "" {
		http.Error(w, "A title is required", http.StatusBadRequest)
		return
	}
	switch req.Format {
	case "":
		req.Format = "long"
	case "long", "short":
	default:
		http.Error(w, `Format must be "long" or "short"`, http.StatusBadRequest)
		return
	}
	if req.Date == "" {
		req.Date = time.Now().Format(time.DateOnly)
	} else if _, err := time.Parse(time.DateOnly, req.Date); err != nil {
		http.Error(w, "Date must be YYYY-MM-DD", http.StatusBadRequest)
		return
	}

	gen, err := aca.NewDefaultGenerator()
	if err != nil {
		slog.Error("Failed to create name generator", "error", err)
		http.Error(w, "Failed to create draft", http.StatusInternalServerError)
		return
	}
	path := fmt.Sprintf("/%s/", gen.Generate())

	id, err := posts.CreateDraftPost(r.Context(), path, req.Title, req.Content, req.Date, req.Format)
	if err != nil {
		slog.Error("Failed to create draft post from API", "error", err)
		http.Error(w, "Failed to create draft", http.StatusInternalServerError)
		return
	}

	content.PreWarm("post", id, req.Content, path)

	scheme := "https"
	if r.TLS == nil {
		scheme = "http"
	}
	writeJSON(w, http.StatusCreated, struct {
		ID      int    `json:"id"`
		EditURL string `json:"edit_url"`
	}{id, fmt.Sprintf("%s://%s/posts/edit/%d", scheme, r.Host, id)})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("Failed to write API response", "error", err)
	}
}
