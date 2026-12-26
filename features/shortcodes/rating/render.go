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
	var stars []Star
	for range rating / 2 {
		stars = append(stars, Star{Kind: "full", Alt: "Full star"})
	}
	if rating%2 == 1 {
		stars = append(stars, Star{Kind: "half", Alt: "Half star"})
	}
	for len(stars) < 5 {
		stars = append(stars, Star{Kind: "empty", Alt: "Empty star"})
	}

	return renderTemplate("rating.html.gotpl", Data{Stars: stars})
}

func RenderStar(args []string, _ *shortcodes.Context) (string, error) {
	star := Star{Kind: "full", Alt: "Star sticker"}
	if len(args) > 0 {
		star.Title = args[0]
	}
	return renderTemplate("star.html.gotpl", star)
}

func renderTemplate(name string, data any) (string, error) {
	buf := &bytes.Buffer{}
	err := tmpl.ExecuteTemplate(buf, name, data)
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}
