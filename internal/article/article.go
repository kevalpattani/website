package article

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kevalpattani/website/internal/config"
	"gopkg.in/yaml.v3"
)

// DiscoverOptions controls where and how articles are discovered.
type DiscoverOptions struct {
	ArticlesDir     string
	DraftsDir       string
	ExamplesDir     string
	DefaultFont     string
	IncludeDrafts   bool
	IncludeExamples bool
	StrictPublic    bool
}

type frontMatter struct {
	Title       string          `yaml:"title"`
	Description string          `yaml:"description"`
	Date        frontMatterDate `yaml:"date"`
	Updated     frontMatterDate `yaml:"updated"`
	Slug        string          `yaml:"slug"`
	Tags        []string        `yaml:"tags"`
	Draft       bool            `yaml:"draft"`
	Math        bool            `yaml:"math"`
	Font        string          `yaml:"font"`
	TOC         *bool           `yaml:"toc"`
}

type frontMatterDate struct {
	Time time.Time
	Raw  string
	Set  bool
}

func (d *frontMatterDate) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == 0 || value.Tag == "!!null" {
		return nil
	}
	if value.Kind != yaml.ScalarNode {
		return fmt.Errorf("must be a YYYY-MM-DD date string")
	}
	raw := strings.TrimSpace(value.Value)
	if raw == "" {
		return nil
	}

	// Strict YYYY-MM-DD check works identically for quoted strings ("2026-03-15")
	// and unquoted YAML timestamps (2026-03-15), which yaml.v3 tags as !!timestamp.
	if len(raw) == 10 {
		t, err := time.Parse("2006-01-02", raw)
		if err == nil && t.Format("2006-01-02") == raw {
			d.Time = t.UTC()
			d.Raw = raw
			d.Set = true
			return nil
		}
	}

	// Reject YAML timestamps with time components or malformed date formats cleanly.
	var parsedTime time.Time
	if value.Tag == "!!timestamp" && value.Decode(&parsedTime) == nil {
		return fmt.Errorf("date %q must use YYYY-MM-DD format without time component", raw)
	}
	return fmt.Errorf("invalid date %q: expected YYYY-MM-DD", raw)
}

// Slugify converts an arbitrary title into a clean lowercase ASCII URL slug ([a-z0-9-]).
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	b.Grow(len(s))
	lastDash := true // prevents leading dash

	for _, r := range s {
		switch {
		case r == '\'' || r == '’':
			// Drop apostrophes rather than splitting contractions/possessives.
			continue
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastDash = false
		default:
			if !lastDash {
				b.WriteByte('-')
				lastDash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

// IsValidSlug reports whether s is already a clean lowercase ASCII slug ([a-z0-9-]).
func IsValidSlug(s string) bool {
	return s != "" && Slugify(s) == s
}

// ParseFile reads and validates a single Markdown article file with YAML front matter.
func ParseFile(path, defaultFont string, isExample bool) (*Article, error) {
	cleanPath := filepath.Clean(path)
	rawBytes, err := os.ReadFile(cleanPath)
	if err != nil {
		return nil, fmt.Errorf("read article %s: %w", cleanPath, err)
	}

	fmRaw, body, err := splitFrontMatter(string(rawBytes))
	if err != nil {
		return nil, fmt.Errorf("article %s: %w", cleanPath, err)
	}

	var fm frontMatter
	dec := yaml.NewDecoder(bytes.NewReader([]byte(fmRaw)))
	dec.KnownFields(true)
	if err := dec.Decode(&fm); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("article %s: front matter is empty", cleanPath)
		}
		return nil, fmt.Errorf("article %s: invalid front matter: %w", cleanPath, err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("article %s: front matter must contain a single YAML document", cleanPath)
	}

	title := strings.TrimSpace(fm.Title)
	if title == "" {
		return nil, fmt.Errorf("article %s: front matter field 'title' is required", cleanPath)
	}
	desc := strings.TrimSpace(fm.Description)
	if desc == "" {
		return nil, fmt.Errorf("article %s: front matter field 'description' is required", cleanPath)
	}
	if !fm.Date.Set {
		return nil, fmt.Errorf("article %s: front matter field 'date' (YYYY-MM-DD) is required", cleanPath)
	}

	slug := strings.TrimSpace(fm.Slug)
	if slug == "" {
		slug = Slugify(title)
		if slug == "" {
			return nil, fmt.Errorf("article %s: could not derive slug from title %q; specify 'slug' explicitly", cleanPath, title)
		}
	} else if !IsValidSlug(slug) {
		return nil, fmt.Errorf("article %s: front matter field 'slug' %q must match lowercase ASCII [a-z0-9-] (e.g. %q)", cleanPath, slug, Slugify(slug))
	}

	font := strings.ToLower(strings.TrimSpace(fm.Font))
	if font == "" {
		font = strings.ToLower(strings.TrimSpace(defaultFont))
		if font == "" {
			font = "serif"
		}
	}
	if !config.IsValidFont(font) {
		return nil, fmt.Errorf("article %s: front matter field 'font' must be one of serif, sans, mono (got %q)", cleanPath, font)
	}

	tags := normalizeTags(fm.Tags)
	words := len(strings.Fields(body))
	readingTime := int(math.Round(float64(words) / 220.0))
	if readingTime < 1 {
		readingTime = 1
	}

	sourceDir := filepath.Dir(cleanPath)
	assetsDir := detectAssetsDir(cleanPath, sourceDir, slug)

	art := &Article{
		Title:       title,
		Description: desc,
		Date:        fm.Date.Time,
		DateStr:     fm.Date.Raw,
		Slug:        slug,
		Tags:        tags,
		Draft:       fm.Draft,
		Math:        fm.Math,
		Font:        font,
		TOC:         fm.TOC,
		Body:        body,
		SourcePath:  cleanPath,
		SourceDir:   sourceDir,
		AssetsDir:   assetsDir,
		ReadingTime: readingTime,
		WordCount:   words,
		IsExample:   isExample,
	}
	if fm.Updated.Set {
		art.Updated = fm.Updated.Time
		art.UpdatedStr = fm.Updated.Raw
	}
	return art, nil
}

// Discover scans configured content directories, validates slugs and draft rules,
// sorts newest-to-oldest (tie-breaking by slug ascending), and populates Prev/Next links.
func Discover(opts DiscoverOptions) ([]*Article, error) {
	defaultFont := opts.DefaultFont
	if defaultFont == "" {
		defaultFont = "serif"
	}

	var articles []*Article
	seenSlugs := make(map[string]string)

	addArticle := func(art *Article) error {
		if prevPath, exists := seenSlugs[art.Slug]; exists {
			return fmt.Errorf("duplicate article slug %q found in %s and %s", art.Slug, prevPath, art.SourcePath)
		}
		seenSlugs[art.Slug] = art.SourcePath
		articles = append(articles, art)
		return nil
	}

	// 1. Published articles directory.
	if opts.ArticlesDir != "" {
		files, err := collectMarkdownFiles(opts.ArticlesDir)
		if err != nil {
			return nil, fmt.Errorf("scan articles dir %s: %w", opts.ArticlesDir, err)
		}
		for _, path := range files {
			art, err := ParseFile(path, defaultFont, false)
			if err != nil {
				return nil, err
			}
			if art.Draft {
				if opts.StrictPublic {
					return nil, fmt.Errorf("draft article %s found inside public articles directory %s (move to drafts/ or set draft: false)", art.SourcePath, opts.ArticlesDir)
				}
				if !opts.IncludeDrafts {
					continue
				}
			}
			if err := addArticle(art); err != nil {
				return nil, err
			}
		}
	}

	// 2. Drafts directory (only when IncludeDrafts is enabled).
	if opts.IncludeDrafts && opts.DraftsDir != "" {
		files, err := collectMarkdownFiles(opts.DraftsDir)
		if err != nil {
			return nil, fmt.Errorf("scan drafts dir %s: %w", opts.DraftsDir, err)
		}
		for _, path := range files {
			art, err := ParseFile(path, defaultFont, false)
			if err != nil {
				return nil, err
			}
			// Any article residing in drafts/ is always treated as a draft.
			art.Draft = true
			if err := addArticle(art); err != nil {
				return nil, err
			}
		}
	}

	// 3. Examples directory (only when IncludeExamples is enabled).
	if opts.IncludeExamples && opts.ExamplesDir != "" {
		files, err := collectMarkdownFiles(opts.ExamplesDir)
		if err != nil {
			return nil, fmt.Errorf("scan examples dir %s: %w", opts.ExamplesDir, err)
		}
		for _, path := range files {
			art, err := ParseFile(path, defaultFont, true)
			if err != nil {
				return nil, err
			}
			if err := addArticle(art); err != nil {
				return nil, err
			}
		}
	}

	// Sort newest-to-oldest by Date, tie-break by Slug ascending for determinism.
	sort.Slice(articles, func(i, j int) bool {
		if !articles[i].Date.Equal(articles[j].Date) {
			return articles[i].Date.After(articles[j].Date)
		}
		return articles[i].Slug < articles[j].Slug
	})

	// Populate Prev (chronologically older: i+1) and Next (chronologically newer: i-1).
	for i := range articles {
		if i > 0 {
			articles[i].Next = articles[i-1]
		}
		if i+1 < len(articles) {
			articles[i].Prev = articles[i+1]
		}
	}

	return articles, nil
}

// collectMarkdownFiles supports both <dir>/<slug>.md and <dir>/<slug>/index.md.
func collectMarkdownFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var files []string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(dir, name)
		if entry.IsDir() {
			indexPath := filepath.Join(full, "index.md")
			info, err := os.Stat(indexPath)
			if err == nil && !info.IsDir() {
				files = append(files, indexPath)
			}
			continue
		}
		if strings.EqualFold(filepath.Ext(name), ".md") {
			files = append(files, full)
		}
	}
	sort.Strings(files)
	return files, nil
}

func splitFrontMatter(raw string) (string, string, error) {
	// Strip optional UTF-8 BOM and normalize CRLF.
	raw = strings.TrimPrefix(raw, "\xef\xbb\xbf")
	raw = strings.ReplaceAll(raw, "\r\n", "\n")

	if !strings.HasPrefix(raw, "---\n") {
		return "", "", fmt.Errorf("missing YAML front matter opening delimiter '---'")
	}

	rest := raw[len("---\n"):]
	lines := strings.Split(rest, "\n")
	endIdx := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			endIdx = i
			break
		}
	}
	if endIdx == -1 {
		return "", "", fmt.Errorf("missing YAML front matter closing delimiter '---'")
	}

	fm := strings.Join(lines[:endIdx], "\n")
	body := strings.Join(lines[endIdx+1:], "\n")
	body = strings.TrimLeft(body, "\n")
	return fm, body, nil
}

func normalizeTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, t := range tags {
		v := strings.TrimSpace(t)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, v)
	}
	return out
}

func detectAssetsDir(cleanPath, sourceDir, slug string) string {
	base := filepath.Base(cleanPath)
	candidates := []string{}
	if strings.EqualFold(base, "index.md") {
		candidates = append(candidates, filepath.Join(sourceDir, "images"))
	} else {
		candidates = append(candidates, filepath.Join(sourceDir, slug, "images"))
		stem := strings.TrimSuffix(base, filepath.Ext(base))
		if stem != slug {
			candidates = append(candidates, filepath.Join(sourceDir, stem, "images"))
		}
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate
		}
	}
	return ""
}
