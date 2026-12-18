package sitemap

import (
	"embed"
	"html/template"
	"io"
	textTemplate "text/template"

	parenttemplates "chameth.com/chameth.com/templates"
)

//go:embed sitemap.html.gotpl sitemap.xml.gotpl
var templateFS embed.FS

var siteMapHtmlTemplate = func() *template.Template {
	return template.Must(
		template.Must(
			template.
				New("page.html.gotpl").
				ParseFS(parenttemplates.FS, "page.html.gotpl"),
		).ParseFS(templateFS, "sitemap.html.gotpl"),
	)
}()

var siteMapXmlTemplate = textTemplate.Must(
	textTemplate.
		New("sitemap.xml.gotpl").
		ParseFS(templateFS, "sitemap.xml.gotpl"),
)

type SiteMapData struct {
	parenttemplates.PageData
	Poems     []parenttemplates.ContentDetails
	Posts     []parenttemplates.ContentDetails
	Snippets  []parenttemplates.ContentDetails
	Notes     []parenttemplates.ContentDetails
	Films     []parenttemplates.ContentDetails
	FilmLists []parenttemplates.ContentDetails
	Pages     []SiteMapPageDetails
	PageTree  []*SiteMapPageDetails
}

type SiteMapPageDetails struct {
	Title       string
	Path        string
	Frequency   string
	Priority    string
	CurrentPage bool
	Children    []*SiteMapPageDetails
}

func renderHtmlSiteMap(w io.Writer, data SiteMapData) error {
	return siteMapHtmlTemplate.ExecuteTemplate(w, "page.html.gotpl", data)
}

func renderXmlSiteMap(w io.Writer, data SiteMapData) error {
	return siteMapXmlTemplate.ExecuteTemplate(w, "sitemap.xml.gotpl", data)
}
