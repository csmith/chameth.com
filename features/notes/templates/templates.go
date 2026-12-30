package templates

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"

	parenttemplates "chameth.com/chameth.com/templates"
)

//go:embed *.gotpl
var templatesFS embed.FS

var noteTemplate = template.Must(template.ParseFS(templatesFS, "note.html.gotpl"))

type NoteData struct {
	Content  template.HTML
	Path     string
	Iso      string
	Friendly string
	Images   []NoteImage
}

type NoteImage struct {
	Path   string
	Alt    string
	Width  int
	Height int
}

func RenderNote(data NoteData) (template.HTML, error) {
	var buf bytes.Buffer
	if err := noteTemplate.Execute(&buf, data); err != nil {
		return "", err
	}
	return template.HTML(buf.String()), nil
}

func parsePage(name string) *template.Template {
	pageContent, err := parenttemplates.FS.ReadFile("page.html.gotpl")
	if err != nil {
		panic(fmt.Sprintf("failed to read page.html.gotpl: %v", err))
	}
	return template.Must(
		template.Must(template.New("page.html.gotpl").Parse(string(pageContent))).ParseFS(templatesFS, name),
	)
}

var notePageTemplate = parsePage("notepage.html.gotpl")

type NotePageData struct {
	parenttemplates.PageData
	Note template.HTML
	Date string
}

func RenderNotePage(w io.Writer, data NotePageData) error {
	return notePageTemplate.Execute(w, data)
}

var notesTemplate = parsePage("notes.html.gotpl")

type NotesData struct {
	parenttemplates.PageData
	Notes []template.HTML
}

func RenderNotes(w io.Writer, data NotesData) error {
	return notesTemplate.Execute(w, data)
}
