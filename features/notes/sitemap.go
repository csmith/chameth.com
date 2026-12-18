package notes

import (
	"context"
	"fmt"

	parenttemplates "chameth.com/chameth.com/templates"
)

func SitemapEntries(ctx context.Context) ([]parenttemplates.ContentDetails, error) {
	allNotes, err := GetAllNotes(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get all notes: %w", err)
	}

	details := make([]parenttemplates.ContentDetails, len(allNotes))
	for i, n := range allNotes {
		details[i] = parenttemplates.ContentDetails{
			Title: "Note from " + friendlyDate(&n),
			Path:  n.Path,
			Date: parenttemplates.ContentDate{
				Iso:      n.CreatedAt.Format("2006-01-02"),
				Friendly: friendlyDate(&n),
			},
		}
	}
	return details, nil
}
