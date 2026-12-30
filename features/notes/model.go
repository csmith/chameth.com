package notes

import "time"

type Note struct {
	ID        int       `db:"id"`
	Text      string    `db:"text"`
	Path      string    `db:"path"`
	CreatedAt time.Time `db:"created_at"`
	Images    []Image   `db:"-"`
}

// Image is an image attached to a note, or uploaded for one that hasn't been
// published yet.
type Image struct {
	MediaID int    `db:"media_id"`
	NoteID  int    `db:"note_id"`
	Path    string `db:"path"`
	Alt     string `db:"alt"`
	Width   int    `db:"width"`
	Height  int    `db:"height"`
}
