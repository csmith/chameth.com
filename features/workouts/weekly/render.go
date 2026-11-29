package weekly

import (
	"bytes"
	"embed"
	"html/template"
	"math"
	"time"

	"chameth.com/chameth.com/features/workouts"
)

//go:embed weekly.html.gotpl
var templates embed.FS

var tmpl = template.Must(template.New("weekly.html.gotpl").ParseFS(templates, "weekly.html.gotpl"))

// Bars are drawn in a 0–100 viewBox, as the CSP prevents inline styles.
const barScale = 100

func buildData(weeks []week) Data {
	var most float64
	for _, w := range weeks {
		most = max(most, w.DistanceM)
	}

	data := Data{Weeks: make([]Week, 0, len(weeks))}
	for _, w := range weeks {
		var height float64
		if most > 0 {
			height = math.Round(w.DistanceM/most*barScale*10) / 10
		}
		view := Week{
			Label:    w.Start,
			Date:     w.Start,
			Distance: workouts.FormatKm(w.DistanceM),
			Height:   height,
			Y:        barScale - height,
		}
		if start, err := time.Parse("2006-01-02", w.Start); err == nil {
			view.Label = start.Format("2 Jan")
		}
		data.Weeks = append(data.Weeks, view)
	}
	return data
}

func renderTemplate(data Data) (string, error) {
	buf := &bytes.Buffer{}
	if err := tmpl.Execute(buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}
