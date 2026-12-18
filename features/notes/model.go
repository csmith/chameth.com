package notes

import "time"

type Note struct {
	ID        int       `db:"id"`
	Text      string    `db:"text"`
	Path      string    `db:"path"`
	CreatedAt time.Time `db:"created_at"`
}
