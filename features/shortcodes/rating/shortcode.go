package rating

import (
	"embed"

	"chameth.com/chameth.com/assets"
	"chameth.com/chameth.com/features/shortcodes"
)

//go:embed stars.png
var starImages embed.FS

func RegisterShortcodes(mgr *shortcodes.Manager) {
	mgr.Register("rating", RenderFromText)
	mgr.Register("star", RenderStar)
}

func RegisterAssets(mgr *assets.Manager) {
	mgr.AddStatic(starImages, "")
}
