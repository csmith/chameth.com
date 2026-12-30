package admin

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"chameth.com/chameth.com/features/media"
	"chameth.com/chameth.com/features/media/admin/templates"
	"chameth.com/chameth.com/features/notes"
	"chameth.com/chameth.com/features/pages"
	"chameth.com/chameth.com/features/poems"
	"chameth.com/chameth.com/features/posts"
	"chameth.com/chameth.com/features/snippets"
	"chameth.com/chameth.com/features/videogames"
)

func MediaHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		mediaList, err := media.GetAllMedia(r.Context())
		if err != nil {
			http.Error(w, "Failed to retrieve media", http.StatusInternalServerError)
			return
		}

		items := make([]templates.MediaItem, len(mediaList))
		for i, m := range mediaList {
			items[i] = templates.MediaItem{
				ID:               m.ID,
				OriginalFilename: m.OriginalFilename,
				ParentMediaID:    m.ParentMediaID,
				Width:            m.Width,
				Height:           m.Height,
				ContentType:      m.ContentType,
			}
		}

		data := templates.MediaData{
			MediaItems: items,
		}
		if err := templates.RenderMedia(w, data); err != nil {
			http.Error(w, "Failed to render template", http.StatusInternalServerError)
		}
	}
}

func UploadMediaHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if storeUploadedFiles(w, r) {
			http.Redirect(w, r, "/media", http.StatusSeeOther)
		}
	}
}

func APIUploadMediaHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if storeUploadedFiles(w, r) {
			w.WriteHeader(http.StatusNoContent)
		}
	}
}

// storeUploadedFiles stores the request's "files" parts as media, writing an
// error response and returning false if that fails.
func storeUploadedFiles(w http.ResponseWriter, r *http.Request) bool {
	files, ok := uploadedFiles(w, r)
	if !ok {
		return false
	}

	for baseName, group := range groupFilesByBaseName(files) {
		if err := processMediaGroup(r.Context(), group); err != nil {
			slog.Error("Failed to process media group", "baseName", baseName, "error", err)
			http.Error(
				w,
				fmt.Sprintf("Failed to store uploaded files for %q", baseName),
				http.StatusInternalServerError,
			)
			return false
		}
	}
	return true
}

// uploadedFiles returns the request's "files" parts, writing an error response
// and returning false if there are none.
func uploadedFiles(w http.ResponseWriter, r *http.Request) ([]*multipart.FileHeader, bool) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		http.Error(w, "Failed to parse form", http.StatusBadRequest)
		return nil, false
	}

	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		http.Error(w, "No files uploaded", http.StatusBadRequest)
		return nil, false
	}
	return files, true
}

type fileInfo struct {
	header *multipart.FileHeader
	ext    string
}

func groupFilesByBaseName(files []*multipart.FileHeader) map[string][]fileInfo {
	groups := make(map[string][]fileInfo)
	for _, file := range files {
		ext := strings.ToLower(filepath.Ext(file.Filename))
		baseName := strings.TrimSuffix(file.Filename, ext)
		groups[baseName] = append(
			groups[baseName],
			fileInfo{
				header: file,
				ext:    ext,
			},
		)
	}
	return groups
}

func isOriginalImage(ext string) bool {
	return ext == ".png" || ext == ".jpg" || ext == ".jpeg"
}

func isImage(ext string) bool {
	return isOriginalImage(ext) || ext == ".webp" || ext == ".avif"
}

func processMediaGroup(ctx context.Context, files []fileInfo) error {
	var originalFile *fileInfo
	for i := range files {
		if isOriginalImage(files[i].ext) {
			originalFile = &files[i]
			break
		}
	}

	var width, height *int
	if originalFile != nil {
		w, h, err := getImageDimensions(originalFile.header)
		if err != nil {
			slog.Error("Failed to get image dimensions", "filename", originalFile.header.Filename, "error", err)
		} else {
			width, height = &w, &h
		}
	}

	var parentMediaID *int
	if originalFile != nil {
		id, err := createMediaFromFile(ctx, originalFile.header, width, height, nil)
		if err != nil {
			return err
		}
		parentMediaID = &id
		slog.Info("Created original media", "id", id, "filename", originalFile.header.Filename)
	}

	for i := range files {
		if originalFile != nil && &files[i] == originalFile {
			continue
		}

		var w, h *int
		if isImage(files[i].ext) {
			w, h = width, height
		}

		id, err := createMediaFromFile(ctx, files[i].header, w, h, parentMediaID)
		if err != nil {
			return err
		}
		slog.Info(
			"Created media variant/file",
			"id", id,
			"filename", files[i].header.Filename,
			"parent_id", parentMediaID,
		)
	}

	return nil
}

func getImageDimensions(fileHeader *multipart.FileHeader) (int, int, error) {
	data, err := readUploadedFile(fileHeader)
	if err != nil {
		return 0, 0, err
	}

	img, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0, err
	}

	return img.Width, img.Height, nil
}

func createMediaFromFile(
	ctx context.Context,
	fileHeader *multipart.FileHeader,
	width, height, parentMediaID *int,
) (int, error) {
	data, err := readUploadedFile(fileHeader)
	if err != nil {
		return 0, err
	}

	contentType := fileHeader.Header.Get("Content-Type")
	if contentType == "" {
		contentType = "application/octet-stream"
	}

	return media.CreateMedia(ctx, contentType, fileHeader.Filename, data, width, height, parentMediaID)
}

func EditMediaHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			http.Error(w, "Invalid media ID", http.StatusBadRequest)
			return
		}

		m, err := media.GetMediaByID(r.Context(), id)
		if err != nil {
			http.Error(w, "Media not found", http.StatusNotFound)
			return
		}

		variants, err := media.GetMediaVariants(r.Context(), id)
		if err != nil {
			slog.Error("Failed to get media variants", "id", id, "error", err)
			http.Error(w, "Failed to retrieve media variants", http.StatusInternalServerError)
			return
		}

		relations, err := media.GetMediaRelationsForMedia(r.Context(), id)
		if err != nil {
			slog.Error("Failed to get media usages", "id", id, "error", err)
			http.Error(w, "Failed to retrieve media usages", http.StatusInternalServerError)
			return
		}

		variantItems := make([]templates.MediaVariantItem, len(variants))
		for i, v := range variants {
			variantItems[i] = templates.MediaVariantItem{
				ID:               v.ID,
				OriginalFilename: v.OriginalFilename,
			}
		}

		usages := make([]templates.MediaUsageItem, len(relations))
		for i, rel := range relations {
			usages[i] = templates.MediaUsageItem{
				Path:       rel.Path,
				EntityType: rel.EntityType,
				EntityID:   rel.EntityID,
				Role:       orEmpty(rel.Role),
			}
		}

		data := templates.EditMediaData{
			Variants:         variantItems,
			Usages:           usages,
			ID:               m.ID,
			OriginalFilename: m.OriginalFilename,
			ParentMediaID:    m.ParentMediaID,
			Width:            m.Width,
			Height:           m.Height,
			ContentType:      m.ContentType,
		}
		if err := templates.RenderEditMedia(w, data); err != nil {
			http.Error(w, "Failed to render template", http.StatusInternalServerError)
		}
	}
}

func ReplaceMediaHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			http.Error(w, "Invalid media ID", http.StatusBadRequest)
			return
		}

		file, header, err := r.FormFile("replacement")
		if err != nil {
			http.Error(w, "No replacement file provided", http.StatusBadRequest)
			return
		}
		defer file.Close()

		data, err := io.ReadAll(file)
		if err != nil {
			http.Error(w, "Failed to read file", http.StatusInternalServerError)
			return
		}

		contentType := header.Header.Get("Content-Type")
		if contentType == "" {
			contentType = "application/octet-stream"
		}

		var width, height *int
		if isImage(strings.ToLower(filepath.Ext(header.Filename))) {
			config, _, err := image.DecodeConfig(bytes.NewReader(data))
			if err != nil {
				slog.Error("Failed to get image dimensions", "filename", header.Filename, "error", err)
			} else {
				cw, ch := config.Width, config.Height
				width, height = &cw, &ch
			}
		}

		if err := media.UpdateMedia(r.Context(), id, contentType, header.Filename, data, width, height); err != nil {
			slog.Error("Failed to update media", "id", id, "error", err)
			http.Error(w, "Failed to update media", http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, "/media", http.StatusSeeOther)
	}
}

func APIReplaceMediaGroupHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			http.Error(w, "Invalid media ID", http.StatusBadRequest)
			return
		}

		original, err := media.GetMediaByID(r.Context(), id)
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "Media not found", http.StatusNotFound)
			return
		} else if err != nil {
			slog.Error("Failed to get media to replace", "id", id, "error", err)
			http.Error(w, "Failed to retrieve media", http.StatusInternalServerError)
			return
		}
		if original.ParentMediaID != nil {
			http.Error(
				w,
				fmt.Sprintf("Media %d is a variant; replace its original, %d, instead", id, *original.ParentMediaID),
				http.StatusBadRequest,
			)
			return
		}

		variants, err := media.GetMediaVariants(r.Context(), id)
		if err != nil {
			slog.Error("Failed to get media variants to replace", "id", id, "error", err)
			http.Error(w, "Failed to retrieve media variants", http.StatusInternalServerError)
			return
		}

		files, ok := uploadedFiles(w, r)
		if !ok {
			return
		}

		filesByType, err := readImageGroup(files)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		replacements, err := matchReplacements(
			append([]media.MediaMetadata{original.MediaMetadata}, variants...),
			filesByType,
		)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		config, _, err := image.DecodeConfig(bytes.NewReader(filesByType[original.ContentType]))
		if err != nil {
			http.Error(w, fmt.Sprintf("Failed to read the original's dimensions: %v", err), http.StatusBadRequest)
			return
		}

		if err := media.ReplaceMediaData(r.Context(), replacements, config.Width, config.Height); err != nil {
			slog.Error("Failed to replace media group", "id", id, "error", err)
			http.Error(w, "Failed to replace media", http.StatusInternalServerError)
			return
		}

		w.WriteHeader(http.StatusNoContent)
	}
}

// readImageGroup reads the files of a single image group, keyed by the content
// type detected from their data.
func readImageGroup(files []*multipart.FileHeader) (map[string][]byte, error) {
	group := make(map[string][]byte, len(files))
	for _, header := range files {
		data, err := readUploadedFile(header)
		if err != nil {
			return nil, fmt.Errorf("failed to read %q: %w", header.Filename, err)
		}

		contentType := detectImageType(data)
		if contentType == "" {
			return nil, fmt.Errorf("%q is not a png, jpeg, webp or avif image", header.Filename)
		}
		if _, exists := group[contentType]; exists {
			return nil, fmt.Errorf("more than one %s file uploaded", contentType)
		}
		group[contentType] = data
	}
	return group, nil
}

// matchReplacements pairs each existing item with the uploaded file of the same
// type. Both sides must match completely, so that no item is left with its old
// content and no file is ignored.
func matchReplacements(
	existing []media.MediaMetadata,
	filesByType map[string][]byte,
) ([]media.MediaReplacement, error) {
	replacements := make([]media.MediaReplacement, 0, len(existing))
	existingTypes := make(map[string]bool, len(existing))
	for _, m := range existing {
		data, ok := filesByType[m.ContentType]
		if !ok {
			return nil, fmt.Errorf("no %s file uploaded to replace media %d", m.ContentType, m.ID)
		}
		existingTypes[m.ContentType] = true
		replacements = append(replacements, media.MediaReplacement{ID: m.ID, Data: data})
	}

	for contentType := range filesByType {
		if !existingTypes[contentType] {
			return nil, fmt.Errorf("the existing image has no %s file to replace", contentType)
		}
	}
	return replacements, nil
}

func detectImageType(data []byte) string {
	if len(data) >= 12 && string(data[4:12]) == "ftypavif" {
		return "image/avif"
	}
	switch contentType := http.DetectContentType(data); contentType {
	case "image/png", "image/jpeg", "image/webp":
		return contentType
	default:
		return ""
	}
}

func readUploadedFile(header *multipart.FileHeader) ([]byte, error) {
	file, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()

	return io.ReadAll(file)
}

func DeleteMediaHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			http.Error(w, "Invalid media ID", http.StatusBadRequest)
			return
		}

		if err := media.DeleteMedia(r.Context(), id); err != nil {
			slog.Error("Failed to delete media", "id", id, "error", err)
			http.Error(w, "Failed to delete media", http.StatusInternalServerError)
			return
		}

		http.Redirect(w, r, "/media", http.StatusSeeOther)
	}
}

func ViewMediaHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.Atoi(r.PathValue("id"))
		if err != nil {
			http.Error(w, "Invalid media ID", http.StatusBadRequest)
			return
		}

		m, err := media.GetMediaByID(r.Context(), id)
		if err != nil {
			http.Error(w, "Media not found", http.StatusNotFound)
			return
		}

		w.Header().Set("Content-Type", m.ContentType)
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", m.OriginalFilename))
		w.Write(m.Data)
	}
}

func EditMediaRelationsHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		entityType := r.URL.Query().Get("entity_type")
		entityIDStr := r.URL.Query().Get("entity_id")

		if entityType == "" || entityIDStr == "" {
			http.Error(w, "Missing entity_type or entity_id", http.StatusBadRequest)
			return
		}

		entityID, err := strconv.Atoi(entityIDStr)
		if err != nil {
			http.Error(w, "Invalid entity_id", http.StatusBadRequest)
			return
		}

		entityPath, ok := entityPathFor(w, r, entityType, entityID)
		if !ok {
			return
		}

		mediaRelations, err := media.GetMediaRelationsForEntity(r.Context(), entityType, entityID)
		if err != nil {
			http.Error(w, "Failed to retrieve media relations", http.StatusInternalServerError)
			return
		}

		availableMedia, err := media.GetAvailableMediaForEntity(r.Context(), entityType, entityID)
		if err != nil {
			http.Error(w, "Failed to retrieve available media", http.StatusInternalServerError)
			return
		}

		data := templates.EditMediaRelationsData{
			EntityType:     entityType,
			EntityID:       entityID,
			EntityPath:     entityPath,
			Media:          orderedMediaItems(mediaRelations),
			AvailableMedia: availableMediaItems(availableMedia),
		}

		if err := templates.RenderEditMediaRelations(w, data); err != nil {
			http.Error(w, "Failed to render template", http.StatusInternalServerError)
		}
	}
}

// entityPathFor resolves the canonical path of the entity, writing an error
// response when the type is unsupported or the entity does not exist.
func entityPathFor(w http.ResponseWriter, r *http.Request, entityType string, entityID int) (string, bool) {
	var entityPath string
	switch entityType {
	case "post":
		post, err := posts.GetPostByID(r.Context(), entityID)
		if err != nil {
			http.Error(w, "Entity not found", http.StatusNotFound)
			return "", false
		}
		entityPath = post.Path
	case "poem":
		poem, err := poems.GetPoemByID(r.Context(), entityID)
		if err != nil {
			http.Error(w, "Entity not found", http.StatusNotFound)
			return "", false
		}
		entityPath = poem.Path
	case "snippet":
		snippet, err := snippets.GetSnippetByID(r.Context(), entityID)
		if err != nil {
			http.Error(w, "Entity not found", http.StatusNotFound)
			return "", false
		}
		entityPath = snippet.Path
	case "staticpage":
		page, err := pages.GetStaticPageByID(r.Context(), entityID)
		if err != nil {
			http.Error(w, "Entity not found", http.StatusNotFound)
			return "", false
		}
		entityPath = page.Path
	case "videogame":
		game, err := videogames.GetVideoGameByID(r.Context(), entityID)
		if err != nil {
			http.Error(w, "Entity not found", http.StatusNotFound)
			return "", false
		}
		entityPath = game.Path
	case "note":
		note, err := notes.GetNoteByID(r.Context(), entityID)
		if err != nil {
			http.Error(w, "Entity not found", http.StatusNotFound)
			return "", false
		}
		entityPath = note.Path
	default:
		http.Error(w, "Unsupported entity type", http.StatusBadRequest)
		return "", false
	}
	return entityPath, true
}

// orderedMediaItems maps relations to template items, placing each variant
// directly after its parent media.
func orderedMediaItems(mediaRelations []media.MediaRelationWithDetails) []templates.MediaRelationItem {
	primaryMedia := make([]templates.MediaRelationItem, 0)
	variantsByParent := make(map[int][]templates.MediaRelationItem)

	for _, rel := range mediaRelations {
		item := templates.MediaRelationItem{
			Path:        rel.Path,
			Title:       orEmpty(rel.Caption),
			AltText:     orEmpty(rel.Description),
			Width:       rel.Width,
			Height:      rel.Height,
			Role:        orEmpty(rel.Role),
			ContentType: rel.ContentType,
			MediaID:     rel.MediaID,
			IsVariant:   rel.ParentMediaID != nil,
		}

		if rel.ParentMediaID == nil {
			primaryMedia = append(primaryMedia, item)
		} else {
			variantsByParent[*rel.ParentMediaID] = append(variantsByParent[*rel.ParentMediaID], item)
		}
	}

	items := make([]templates.MediaRelationItem, 0, len(mediaRelations))
	for _, primary := range primaryMedia {
		items = append(items, primary)
		items = append(items, variantsByParent[primary.MediaID]...)
	}
	return items
}

func availableMediaItems(availableMedia []media.MediaMetadata) []templates.AvailableMediaItem {
	items := make([]templates.AvailableMediaItem, 0, len(availableMedia))
	for _, m := range availableMedia {
		items = append(
			items,
			templates.AvailableMediaItem{
				MediaID:          m.ID,
				OriginalFilename: m.OriginalFilename,
				ContentType:      m.ContentType,
				Width:            m.Width,
				Height:           m.Height,
				IsVariant:        m.ParentMediaID != nil,
			},
		)
	}
	return items
}

func orEmpty(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func UpdateMediaRelationHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Failed to parse form", http.StatusBadRequest)
			return
		}

		entityType := r.FormValue("entity_type")
		entityIDStr := r.FormValue("entity_id")
		mediaIDStr := r.FormValue("media_id")
		path := r.FormValue("path")
		title := r.FormValue("title")
		altText := r.FormValue("alt_text")
		role := r.FormValue("role")

		entityID, err := strconv.Atoi(entityIDStr)
		if err != nil {
			http.Error(w, "Invalid entity_id", http.StatusBadRequest)
			return
		}

		mediaID, err := strconv.Atoi(mediaIDStr)
		if err != nil {
			http.Error(w, "Invalid media_id", http.StatusBadRequest)
			return
		}

		var titlePtr, altTextPtr, rolePtr *string
		if title != "" {
			titlePtr = &title
		}
		if altText != "" {
			altTextPtr = &altText
		}
		if role != "" {
			rolePtr = &role
		}

		if err := media.UpdateMediaRelation(
			r.Context(),
			entityType,
			entityID,
			path,
			titlePtr,
			altTextPtr,
			rolePtr,
		); err != nil {
			http.Error(w, "Failed to update media relation", http.StatusInternalServerError)
			return
		}

		if err := media.UpdateMediaRelationVariants(
			r.Context(),
			entityType,
			entityID,
			mediaID,
			titlePtr,
			altTextPtr,
		); err != nil {
			http.Error(w, "Failed to update variant media relations", http.StatusInternalServerError)
			return
		}

		http.Redirect(
			w,
			r,
			fmt.Sprintf("/media-relations/edit?entity_type=%s&entity_id=%d", entityType, entityID),
			http.StatusSeeOther,
		)
	}
}

func RemoveMediaRelationHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Failed to parse form", http.StatusBadRequest)
			return
		}

		entityType := r.FormValue("entity_type")
		entityIDStr := r.FormValue("entity_id")
		path := r.FormValue("path")

		entityID, err := strconv.Atoi(entityIDStr)
		if err != nil {
			http.Error(w, "Invalid entity_id", http.StatusBadRequest)
			return
		}

		if err := media.DeleteMediaRelation(r.Context(), entityType, entityID, path); err != nil {
			http.Error(w, "Failed to remove media relation", http.StatusInternalServerError)
			return
		}

		http.Redirect(
			w,
			r,
			fmt.Sprintf("/media-relations/edit?entity_type=%s&entity_id=%d", entityType, entityID),
			http.StatusSeeOther,
		)
	}
}

func AddMediaRelationsHandler() func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, "Failed to parse form", http.StatusBadRequest)
			return
		}

		entityType := r.FormValue("entity_type")
		entityIDStr := r.FormValue("entity_id")
		entityPath := r.FormValue("entity_path")
		selectedMedia := r.Form["media_ids"]

		entityID, err := strconv.Atoi(entityIDStr)
		if err != nil {
			http.Error(w, "Invalid entity_id", http.StatusBadRequest)
			return
		}

		for _, mediaIDStr := range selectedMedia {
			mediaID, err := strconv.Atoi(mediaIDStr)
			if err != nil {
				continue
			}

			m, err := media.GetMediaByID(r.Context(), mediaID)
			if err != nil {
				continue
			}

			path := entityPath + m.OriginalFilename

			var rolePtr *string
			if m.ParentMediaID != nil {
				role := "alternative"
				rolePtr = &role
			}

			if err := media.CreateMediaRelation(
				r.Context(),
				entityType,
				entityID,
				mediaID,
				path,
				nil,
				nil,
				rolePtr,
			); err != nil {
				http.Error(w, "Failed to create media relation", http.StatusInternalServerError)
				return
			}
		}

		http.Redirect(
			w,
			r,
			fmt.Sprintf("/media-relations/edit?entity_type=%s&entity_id=%d", entityType, entityID),
			http.StatusSeeOther,
		)
	}
}
