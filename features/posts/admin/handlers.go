package admin

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"chameth.com/chameth.com/content"
	"chameth.com/chameth.com/features/admin/crud"
	"chameth.com/chameth.com/features/media"
	"chameth.com/chameth.com/features/posts"
	"chameth.com/chameth.com/features/posts/admin/templates"
	"chameth.com/chameth.com/features/posts/admin/wordclouds"
	"chameth.com/chameth.com/features/routing"
	"chameth.com/chameth.com/features/syndications"
	"go.temporal.io/sdk/client"
)

func RegisterRoutes(rm *routing.Manager, tc client.Client) {
	registerAPIRoutes(rm)
	crud.Register(
		rm.Admin,
		"/posts",
		crud.Routes{
			List: crud.List(
				"post",
				crud.DraftsAndAll(posts.GetDraftPosts, posts.GetAllPosts),
				toSummary,
				templates.RenderListPosts,
			),
			Create: crud.Create("post", "/posts", crud.GeneratePath("/%s/", posts.CreatePost)),
			Edit:   crud.Edit("post", posts.GetPostByID, toEditData, templates.RenderEditPost),
			Update: crud.Update("post", "/posts", applyUpdate(tc)),
		},
	)
	rm.Admin.HandleFunc("POST /posts/delete/{id}", DeletePostHandler())
	rm.Admin.HandleFunc("POST /posts/generate-wordcloud/{id}", GenerateWordcloudHandler())
}

func DeletePostHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			http.Error(w, "Invalid post ID", http.StatusBadRequest)
			return
		}

		post, err := posts.GetPostByID(r.Context(), id)
		if err != nil {
			http.Error(w, "Post not found", http.StatusNotFound)
			return
		}

		if post.Published {
			http.Error(w, "Cannot delete published post", http.StatusBadRequest)
			return
		}

		if err := posts.DeletePost(r.Context(), id); err != nil {
			slog.Error("Failed to delete post", "error", err, "id", id)
			http.Error(w, "Failed to delete post", http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, "/posts", http.StatusSeeOther)
	}
}

func toSummary(post posts.PostMetadata) templates.PostSummary {
	return templates.PostSummary{
		ID:    post.ID,
		Title: post.Title,
		Path:  post.Path,
		Date:  post.Date.Format("2006-01-02"),
		Words: post.Words,
	}
}

func toEditData(ctx context.Context, post *posts.Post) (templates.EditPostData, error) {
	mediaRelations, err := media.GetMediaRelationsForEntity(ctx, "post", post.ID)
	if err != nil {
		return templates.EditPostData{}, err
	}

	return templates.EditPostData{
		ID:        post.ID,
		Title:     post.Title,
		Path:      post.Path,
		Date:      post.Date.Format("2006-01-02"),
		Content:   post.Content,
		Format:    post.Format,
		Published: post.Published,
		Media:     media.GroupByPrimary(mediaRelations),
	}, nil
}

func applyUpdate(tc client.Client) func(context.Context, int, url.Values) error {
	return func(ctx context.Context, id int, form url.Values) error {
		path := form.Get("path")
		published := form.Get("published") == "true"

		if err := posts.UpdatePost(
			ctx,
			id,
			path,
			form.Get("title"),
			form.Get("content"),
			form.Get("date"),
			form.Get("format"),
			published,
		); err != nil {
			return err
		}

		content.PreWarm("post", id, form.Get("content"), path)

		if published {
			go func() {
				if err := posts.EmbedPost(context.Background(), tc, path); err != nil {
					slog.Error("Failed to start embedding for updated post", "path", path, "error", err)
				}
			}()

			go func() {
				if err := syndications.SyndicateAllPosts(context.Background(), tc); err != nil {
					slog.Error("Failed to start post syndication", "error", err)
				}
			}()
		}

		return nil
	}
}

func GenerateWordcloudHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			http.Error(w, "Invalid post ID", http.StatusBadRequest)
			return
		}

		imageData, usedWords, err := wordclouds.GenerateWordcloud(r.Context(), id)
		if err != nil {
			slog.Error("Failed to generate wordcloud", "post_id", id, "error", err)
			http.Error(w, "Failed to generate wordcloud", http.StatusInternalServerError)
			return
		}

		description := "Word cloud featuring: " + strings.Join(usedWords, ", ")
		width := 400
		height := 300

		existing, err := media.GetOpenGraphDetailsForEntity(r.Context(), "post", id)
		if err != nil {
			slog.Error("Failed to check for existing wordcloud", "error", err)
			http.Error(w, "Failed to check for existing wordcloud", http.StatusInternalServerError)
			return
		}

		if existing != nil && existing.OriginalFilename == "wordcloud.png" {
			if !updateWordcloud(w, r, id, existing, imageData, description, width, height) {
				return
			}
		} else if !createWordcloud(w, r, id, imageData, description, width, height) {
			return
		}

		http.Redirect(w, r, fmt.Sprintf("/posts/edit/%d", id), http.StatusSeeOther)
	}
}

func updateWordcloud(
	w http.ResponseWriter,
	r *http.Request,
	postID int,
	existing *media.MediaRelationWithDetails,
	imageData []byte,
	description string,
	width, height int,
) bool {
	if err := media.UpdateMediaData(r.Context(), existing.MediaID, imageData, &width, &height); err != nil {
		slog.Error("Failed to update wordcloud", "error", err)
		http.Error(w, "Failed to update wordcloud", http.StatusInternalServerError)
		return false
	}
	if err := media.UpdateMediaRelation(
		r.Context(),
		"post",
		postID,
		existing.Path,
		nil,
		&description,
		existing.Role,
	); err != nil {
		slog.Error("Failed to update wordcloud description", "error", err)
		http.Error(w, "Failed to update wordcloud description", http.StatusInternalServerError)
		return false
	}
	return true
}

func createWordcloud(
	w http.ResponseWriter,
	r *http.Request,
	postID int,
	imageData []byte,
	description string,
	width, height int,
) bool {
	post, err := posts.GetPostByID(r.Context(), postID)
	if err != nil {
		http.Error(w, "Post not found", http.StatusNotFound)
		return false
	}

	mediaID, err := media.CreateMedia(r.Context(), "image/png", "wordcloud.png", imageData, &width, &height, nil)
	if err != nil {
		slog.Error("Failed to create media", "error", err)
		http.Error(w, "Failed to save wordcloud", http.StatusInternalServerError)
		return false
	}

	mediaPath := post.Path + "wordcloud.png"
	role := "opengraph"
	if err := media.CreateMediaRelation(
		r.Context(),
		"post",
		postID,
		mediaID,
		mediaPath,
		nil,
		&description,
		&role,
	); err != nil {
		slog.Error("Failed to create media relation", "error", err)
		http.Error(w, "Failed to attach wordcloud to post", http.StatusInternalServerError)
		return false
	}
	return true
}
