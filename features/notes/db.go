package notes

import (
	"context"
	"database/sql"
	"fmt"

	"chameth.com/chameth.com/db"
)

// CreateNote publishes a note with the given draft images, in order. It
// returns ErrImageUnavailable if any of them isn't a draft image.
func CreateNote(ctx context.Context, text string, images []Image) (int, error) {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to create note: %w", err)
	}
	defer tx.Rollback()

	var id int
	if err := tx.GetContext(ctx, &id, `INSERT INTO notes (text) VALUES ($1) RETURNING id`, text); err != nil {
		return 0, fmt.Errorf("failed to create note: %w", err)
	}

	for i, img := range images {
		res, err := tx.ExecContext(ctx,
			`
			UPDATE media_relations
			SET entity_type = $1, entity_id = $2, description = $3, position = $4
			WHERE entity_type = $5 AND media_id = $6
		`,
			entityType,
			id,
			img.Alt,
			i,
			draftEntityType,
			img.MediaID,
		)
		if err != nil {
			return 0, fmt.Errorf("failed to attach image %d: %w", img.MediaID, err)
		}
		if n, err := res.RowsAffected(); err != nil {
			return 0, fmt.Errorf("failed to attach image %d: %w", img.MediaID, err)
		} else if n == 0 {
			return 0, ErrImageUnavailable
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to create note: %w", err)
	}
	return id, nil
}

func GetNoteByID(ctx context.Context, id int) (*Note, error) {
	return getNote(ctx, `SELECT id, text, path, created_at FROM notes WHERE id = $1`, id)
}

func GetNoteByPath(ctx context.Context, path string) (*Note, error) {
	return getNote(ctx, `SELECT id, text, path, created_at FROM notes WHERE path = $1 OR path = $2`, path, path+"/")
}

func GetAllNotes(ctx context.Context) ([]Note, error) {
	return selectNotes(ctx, `SELECT id, text, path, created_at FROM notes ORDER BY created_at DESC`)
}

func GetRecentNotes(ctx context.Context, limit int) ([]Note, error) {
	return selectNotes(ctx, `SELECT id, text, path, created_at FROM notes ORDER BY created_at DESC LIMIT $1`, limit)
}

// GetDraftImage returns an image uploaded for a note that hasn't been
// published, or ErrImageUnavailable if there's no such image.
func GetDraftImage(ctx context.Context, mediaID int) (*Image, error) {
	images, err := getImages(ctx, draftEntityType, []int{mediaID})
	if err != nil {
		return nil, err
	}
	if len(images) == 0 {
		return nil, ErrImageUnavailable
	}
	return &images[0], nil
}

func getNote(ctx context.Context, query string, args ...any) (*Note, error) {
	found, err := selectNotes(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, sql.ErrNoRows
	}
	return &found[0], nil
}

// selectNotes runs a query for notes, and fills in their images.
func selectNotes(ctx context.Context, query string, args ...any) ([]Note, error) {
	found, err := db.Select[Note](ctx, query, args...)
	if err != nil || len(found) == 0 {
		return nil, err
	}

	ids := make([]int, len(found))
	indexes := make(map[int]int, len(found))
	for i, n := range found {
		ids[i] = n.ID
		indexes[n.ID] = i
	}

	images, err := getImages(ctx, entityType, ids)
	if err != nil {
		return nil, fmt.Errorf("failed to get note images: %w", err)
	}
	for _, img := range images {
		note := &found[indexes[img.NoteID]]
		note.Images = append(note.Images, img)
	}
	return found, nil
}

func getImages(ctx context.Context, entityType string, entityIDs []int) ([]Image, error) {
	return db.Select[Image](ctx,
		`
		SELECT
			mr.media_id, mr.entity_id AS note_id, mr.path, COALESCE(mr.description, '') AS alt,
			COALESCE(m.width, 0) AS width, COALESCE(m.height, 0) AS height
		FROM media_relations mr
		JOIN media m ON m.id = mr.media_id
		WHERE mr.entity_type = $1 AND mr.entity_id = ANY($2)
		ORDER BY mr.position, mr.media_id
	`,
		entityType,
		entityIDs,
	)
}
