package notes

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"html"
	"html/template"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"chameth.com/chameth.com/features/media"
)

const (
	// Bluesky's limits on the images in a post.
	MaxImages     = 4
	MaxImageBytes = 2_000_000

	entityType = "note"
	// draftEntityType is the entity type of images whose note hasn't been
	// published. There's no note to refer to, so their entity ID is their own
	// media ID.
	draftEntityType = "note-draft"
)

// ErrImageUnavailable means an image isn't waiting to be published in a note.
var ErrImageUnavailable = errors.New("image doesn't exist, or is already in a note")

// ImageFile is an uploaded file that has been checked by ParseImage.
type ImageFile struct {
	data          []byte
	contentType   string
	extension     string
	width, height int
}

// ParseImage checks that data is an image that can be posted to Bluesky.
// Errors are suitable to show to the author.
func ParseImage(data []byte) (ImageFile, error) {
	if len(data) > MaxImageBytes {
		return ImageFile{}, fmt.Errorf("image is %d bytes, the limit is %d", len(data), MaxImageBytes)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return ImageFile{}, errors.New("image is not a valid jpeg or png")
	}
	file := ImageFile{
		data:        data,
		contentType: "image/" + format,
		extension:   ".png",
		width:       config.Width,
		height:      config.Height,
	}
	if format == "jpeg" {
		file.extension = ".jpg"
	}
	return file, nil
}

// StoreDraftImage stores an image for a note that is still being written. It
// is public as soon as this returns, at a path that can't be guessed and that
// it keeps once the note is published.
func StoreDraftImage(ctx context.Context, file ImageFile, filename string) (*Image, error) {
	id, err := media.CreateMedia(ctx, file.contentType, filename, file.data, &file.width, &file.height, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to store image: %w", err)
	}

	path := "/notes/images/" + strings.ToLower(rand.Text()) + file.extension
	if err := media.CreateMediaRelation(ctx, draftEntityType, id, id, path, nil, nil, nil); err != nil {
		return nil, fmt.Errorf("failed to publish image: %w", err)
	}
	return &Image{MediaID: id, Path: path, Width: file.width, Height: file.height}, nil
}

// ImagesHTML gives a note's images as plain HTML, for use away from the site.
func ImagesHTML(images []Image, baseURL string) template.HTML {
	var b strings.Builder
	for _, img := range images {
		fmt.Fprintf(
			&b,
			`<p><img src="%s" alt="%s" width="%d" height="%d"></p>`,
			html.EscapeString(baseURL+img.Path),
			html.EscapeString(img.Alt),
			img.Width,
			img.Height,
		)
	}
	return template.HTML(b.String())
}
