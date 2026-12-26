package rating

type Data struct {
	Stars []Star
}

type Star struct {
	// Kind is the CSS class that picks the artwork: full, half or empty.
	Kind  string
	Alt   string
	Title string
}
