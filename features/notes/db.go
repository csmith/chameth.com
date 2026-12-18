package notes

import (
	"context"
	"fmt"

	"chameth.com/chameth.com/db"
)

func CreateNote(ctx context.Context, text string) (int, error) {
	var id int
	err := db.QueryRow(ctx, `INSERT INTO notes (text) VALUES ($1) RETURNING id`, text).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("failed to create note: %w", err)
	}
	return id, nil
}

func GetNoteByID(ctx context.Context, id int) (*Note, error) {
	note, err := db.Get[Note](ctx, `SELECT id, text, path, created_at FROM notes WHERE id = $1`, id)
	if err != nil {
		return nil, err
	}
	return &note, nil
}

func GetNoteByPath(ctx context.Context, path string) (*Note, error) {
	note, err := db.Get[Note](ctx,
		`SELECT id, text, path, created_at FROM notes WHERE path = $1 OR path = $2`,
		path,
		path+"/",
	)
	if err != nil {
		return nil, err
	}
	return &note, nil
}

func GetAllNotes(ctx context.Context) ([]Note, error) {
	return db.Select[Note](ctx, `SELECT id, text, path, created_at FROM notes ORDER BY created_at DESC`)
}

func GetRecentNotes(ctx context.Context, limit int) ([]Note, error) {
	return db.Select[Note](ctx, `SELECT id, text, path, created_at FROM notes ORDER BY created_at DESC LIMIT $1`, limit)
}
