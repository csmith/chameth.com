package templates

import (
	_ "embed"
	"net/http"

	admintemplates "chameth.com/chameth.com/features/admin/templates"
	"chameth.com/chameth.com/features/notes"
)

//go:embed notes.html.gotpl
var notesGotpl string

var notesTemplate = admintemplates.ParsePage(notesGotpl)

type NotesData struct {
	admintemplates.PageData
	Notes []notes.Note
	Text  string
	Error string
}

func RenderNotes(w http.ResponseWriter, data NotesData) error {
	return notesTemplate.Execute(w, data)
}
