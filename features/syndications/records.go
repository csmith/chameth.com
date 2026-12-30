package syndications

import (
	"fmt"
	"time"

	"chameth.com/x/atproto"
)

const (
	blueskyPostCollection             = "app.bsky.feed.post"
	standardSitePublicationCollection = "site.standard.publication"
	standardSiteDocumentCollection    = "site.standard.document"
)

func blueskyPostURL(handle, recordKey string) string {
	return fmt.Sprintf("https://bsky.app/profile/%s/post/%s", handle, recordKey)
}

type blueskyPost struct {
	Type      string         `json:"$type"`
	Text      string         `json:"text"`
	Languages []string       `json:"langs"`
	CreatedAt time.Time      `json:"createdAt"`
	Embed     any            `json:"embed,omitempty"`
	Facets    []blueskyFacet `json:"facets,omitempty"`
}

func newBlueskyPost(text string, languages []string, createdAt time.Time, embed any) *blueskyPost {
	return &blueskyPost{
		Type:      blueskyPostCollection,
		Text:      text,
		Languages: languages,
		CreatedAt: createdAt,
		Embed:     embed,
	}
}

type blueskyFacet struct {
	Index struct {
		ByteStart int `json:"byteStart"`
		ByteEnd   int `json:"byteEnd"`
	} `json:"index"`
	Features []blueskyFacetLink `json:"features"`
}

type blueskyFacetLink struct {
	Type string `json:"$type"`
	URI  string `json:"uri"`
}

// newBlueskyLinkFacet marks text[start:end] of a post, in bytes, as a link.
func newBlueskyLinkFacet(start, end int, uri string) blueskyFacet {
	facet := blueskyFacet{
		Features: []blueskyFacetLink{
			{Type: "app.bsky.richtext.facet#link", URI: uri},
		},
	}
	facet.Index.ByteStart = start
	facet.Index.ByteEnd = end
	return facet
}

type blueskyExternalEmbed struct {
	Type     string `json:"$type"`
	External struct {
		URI         string        `json:"uri"`
		Title       string        `json:"title"`
		Description string        `json:"description"`
		Thumb       *atproto.Blob `json:"thumb,omitempty"`
	} `json:"external"`
	AssociatedRefs []atproto.Ref `json:"associatedRefs,omitempty"`
}

func newBlueskyExternalEmbed(
	uri, title, description string,
	thumb *atproto.Blob,
	associatedRefs []atproto.Ref,
) *blueskyExternalEmbed {
	embed := &blueskyExternalEmbed{
		Type:           "app.bsky.embed.external",
		AssociatedRefs: associatedRefs,
	}
	embed.External.URI = uri
	embed.External.Title = title
	embed.External.Description = description
	embed.External.Thumb = thumb
	return embed
}

type blueskyImagesEmbed struct {
	Type   string         `json:"$type"`
	Images []blueskyImage `json:"images"`
}

type blueskyImage struct {
	Image       atproto.Blob        `json:"image"`
	Alt         string              `json:"alt"`
	AspectRatio *blueskyAspectRatio `json:"aspectRatio,omitempty"`
}

type blueskyAspectRatio struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

func newBlueskyImagesEmbed(images []blueskyImage) *blueskyImagesEmbed {
	return &blueskyImagesEmbed{Type: "app.bsky.embed.images", Images: images}
}

func newBlueskyImage(blob atproto.Blob, alt string, width, height int) blueskyImage {
	img := blueskyImage{Image: blob, Alt: alt}
	if width > 0 && height > 0 {
		img.AspectRatio = &blueskyAspectRatio{Width: width, Height: height}
	}
	return img
}

type standardSiteContributor struct {
	DID  string `json:"did"`
	Role string `json:"role"`
}

type standardSiteDocument struct {
	Type         string                    `json:"$type"`
	Site         string                    `json:"site"`
	Path         string                    `json:"path"`
	Title        string                    `json:"title"`
	Description  string                    `json:"description"`
	CoverImage   *atproto.Blob             `json:"coverImage,omitempty"`
	PublishedAt  time.Time                 `json:"publishedAt"`
	Contributors []standardSiteContributor `json:"contributors"`
}

func newStandardSiteDocument(
	site, path, title, description string,
	coverImage *atproto.Blob,
	publishedAt time.Time,
	authorDid string,
) *standardSiteDocument {
	return &standardSiteDocument{
		Type:        standardSiteDocumentCollection,
		Site:        site,
		Path:        path,
		Title:       title,
		Description: description,
		CoverImage:  coverImage,
		PublishedAt: publishedAt,
		Contributors: []standardSiteContributor{
			{DID: authorDid, Role: "author"},
		},
	}
}
