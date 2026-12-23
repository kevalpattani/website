package article

import "time"

// Article holds parsed metadata, content, and computed publishing properties for a blog post.
type Article struct {
	Title       string
	Description string
	Date        time.Time
	DateStr     string // YYYY-MM-DD
	Updated     time.Time
	UpdatedStr  string // YYYY-MM-DD or ""
	Slug        string
	Tags        []string
	Draft       bool
	Math        bool
	Font        string // "serif" | "sans" | "mono"
	TOC         *bool  // nil = automatic (show if >= 3 headings)
	Body        string // Markdown body with front matter removed
	SourcePath  string
	SourceDir   string
	AssetsDir   string // Optional article images/ directory path
	ReadingTime int    // Estimated minutes (>= 1)
	WordCount   int
	IsExample   bool
	Prev        *Article // Chronologically older article
	Next        *Article // Chronologically newer article
}
