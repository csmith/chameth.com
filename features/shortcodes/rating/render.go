package rating

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"strconv"

	"chameth.com/chameth.com/features/shortcodes"
)

//go:embed *.gotpl
var templates embed.FS

var tmpl = template.Must(template.ParseFS(templates, "*.gotpl"))

func RenderFromText(args []string, _ *shortcodes.Context) (string, error) {
	if len(args) < 1 {
		return "", errors.New("rating requires at least 1 argument (value)")
	}

	numericRating, err := strconv.Atoi(args[0])
	if err != nil {
		return "", fmt.Errorf("invalid rating %s: %w", args[0], err)
	}

	return Render(numericRating)
}

func Render(rating int) (string, error) {
	return renderTemplate(
		"rating.html.gotpl",
		Data{
			FilledStars: rating / 2,
			HalfStar:    rating%2 == 1,
			EmptyStars:  5 - ((rating + 1) / 2),
		},
	)
}

func RenderStar(_ []string, _ *shortcodes.Context) (string, error) {
	return renderTemplate("star.html.gotpl", nil)
}

func renderTemplate(name string, data any) (string, error) {
	buf := &bytes.Buffer{}
	err := tmpl.ExecuteTemplate(buf, name, data)
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}
