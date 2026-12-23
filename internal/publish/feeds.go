package publish

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/kevalpattani/website/internal/article"
	"github.com/kevalpattani/website/internal/config"
)

// FeedOptions configures RSS, sitemap, robots.txt, and build provenance generation.
type FeedOptions struct {
	OutputDir string
	BaseURL   string
	Site      *config.SiteConfig
	Articles  []*article.Article
	CommitSHA string
	BuildTime time.Time
	Preview   bool
}

type rssDocument struct {
	XMLName xml.Name   `xml:"rss"`
	Version string     `xml:"version,attr"`
	AtomNS  string     `xml:"xmlns:atom,attr"`
	Channel rssChannel `xml:"channel"`
}

type rssChannel struct {
	Title         string      `xml:"title"`
	Link          string      `xml:"link"`
	Description   string      `xml:"description"`
	Language      string      `xml:"language,omitempty"`
	LastBuildDate string      `xml:"lastBuildDate"`
	AtomLink      rssAtomLink `xml:"atom:link"`
	Items         []rssItem   `xml:"item"`
}

type rssAtomLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
}

type rssItem struct {
	Title       string   `xml:"title"`
	Link        string   `xml:"link"`
	GUID        rssGUID  `xml:"guid"`
	PubDate     string   `xml:"pubDate"`
	Description string   `xml:"description"`
	Categories  []string `xml:"category,omitempty"`
}

type rssGUID struct {
	IsPermaLink string `xml:"isPermaLink,attr"`
	Value       string `xml:",chardata"`
}

type sitemapDocument struct {
	XMLName xml.Name     `xml:"urlset"`
	Xmlns   string       `xml:"xmlns,attr"`
	URLs    []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

type buildInfo struct {
	Commit  string `json:"commit"`
	BuiltAt string `json:"built_at"`
	Preview bool   `json:"preview"`
	BaseURL string `json:"base_url"`
}

// GenerateFeeds writes feed.xml (RSS 2.0), sitemap.xml, robots.txt, build-sha.txt,
// and build-info.json into opts.OutputDir. Drafts and development examples are always excluded
// from feed.xml and sitemap.xml.
func GenerateFeeds(opts FeedOptions) error {
	if opts.OutputDir == "" {
		return fmt.Errorf("generate feeds: OutputDir is required")
	}
	if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	baseURL := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	buildTime := opts.BuildTime
	if buildTime.IsZero() {
		buildTime = time.Now().UTC()
	} else {
		buildTime = buildTime.UTC()
	}

	siteTitle := "Keval Pattani"
	siteDesc := ""
	siteLang := "en"
	if opts.Site != nil {
		if strings.TrimSpace(opts.Site.Site.Title) != "" {
			siteTitle = opts.Site.Site.Title
		}
		siteDesc = opts.Site.Site.Tagline
		if strings.TrimSpace(opts.Site.Site.Language) != "" {
			siteLang = opts.Site.Site.Language
		}
	}

	// Filter strictly to published, non-draft, non-example articles.
	published := make([]*article.Article, 0, len(opts.Articles))
	for _, a := range opts.Articles {
		if a == nil || a.Draft || a.IsExample {
			continue
		}
		published = append(published, a)
	}

	sort.Slice(published, func(i, j int) bool {
		if !published[i].Date.Equal(published[j].Date) {
			return published[i].Date.After(published[j].Date)
		}
		return published[i].Slug < published[j].Slug
	})

	if err := writeRSS(opts.OutputDir, baseURL, siteTitle, siteDesc, siteLang, buildTime, published); err != nil {
		return err
	}
	if err := writeSitemap(opts.OutputDir, baseURL, buildTime, published); err != nil {
		return err
	}
	if err := writeRobots(opts.OutputDir, baseURL, opts.Preview); err != nil {
		return err
	}
	if err := writeBuildProvenance(opts.OutputDir, baseURL, opts.CommitSHA, buildTime, opts.Preview); err != nil {
		return err
	}

	return nil
}

func writeRSS(outputDir, baseURL, title, desc, lang string, buildTime time.Time, articles []*article.Article) error {
	items := make([]rssItem, 0, len(articles))
	for _, a := range articles {
		articleURL := fmt.Sprintf("%s/blog/%s/", baseURL, a.Slug)
		pubTime := a.Date.UTC()
		if pubTime.IsZero() {
			pubTime = buildTime
		}
		items = append(items, rssItem{
			Title: a.Title,
			Link:  articleURL,
			GUID: rssGUID{
				IsPermaLink: "true",
				Value:       articleURL,
			},
			PubDate:     pubTime.Format(time.RFC1123Z),
			Description: a.Description,
			Categories:  a.Tags,
		})
	}

	doc := rssDocument{
		Version: "2.0",
		AtomNS:  "http://www.w3.org/2005/Atom",
		Channel: rssChannel{
			Title:         title,
			Link:          baseURL + "/",
			Description:   desc,
			Language:      lang,
			LastBuildDate: buildTime.Format(time.RFC1123Z),
			AtomLink: rssAtomLink{
				Href: baseURL + "/feed.xml",
				Rel:  "self",
				Type: "application/rss+xml",
			},
			Items: items,
		},
	}

	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal rss feed: %w", err)
	}
	content := append([]byte(xml.Header), raw...)
	content = append(content, '\n')

	if err := os.WriteFile(filepath.Join(outputDir, "feed.xml"), content, 0o644); err != nil {
		return fmt.Errorf("write feed.xml: %w", err)
	}
	return nil
}

func writeSitemap(outputDir, baseURL string, buildTime time.Time, articles []*article.Article) error {
	latestMod := buildTime.Format("2006-01-02")
	if len(articles) > 0 {
		if lm := articleLastMod(articles[0], buildTime); lm != "" {
			latestMod = lm
		}
	}

	urls := make([]sitemapURL, 0, len(articles)+2)
	urls = append(urls,
		sitemapURL{
			Loc:     baseURL + "/",
			LastMod: latestMod,
		},
		sitemapURL{
			Loc:     baseURL + "/blog/",
			LastMod: latestMod,
		},
	)

	for _, a := range articles {
		urls = append(urls, sitemapURL{
			Loc:     fmt.Sprintf("%s/blog/%s/", baseURL, a.Slug),
			LastMod: articleLastMod(a, buildTime),
		})
	}

	doc := sitemapDocument{
		Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9",
		URLs:  urls,
	}

	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal sitemap: %w", err)
	}
	content := append([]byte(xml.Header), raw...)
	content = append(content, '\n')

	if err := os.WriteFile(filepath.Join(outputDir, "sitemap.xml"), content, 0o644); err != nil {
		return fmt.Errorf("write sitemap.xml: %w", err)
	}
	return nil
}

func articleLastMod(a *article.Article, fallback time.Time) string {
	if !a.Updated.IsZero() {
		return a.Updated.UTC().Format("2006-01-02")
	}
	if a.UpdatedStr != "" {
		return a.UpdatedStr
	}
	if !a.Date.IsZero() {
		return a.Date.UTC().Format("2006-01-02")
	}
	if a.DateStr != "" {
		return a.DateStr
	}
	return fallback.UTC().Format("2006-01-02")
}

func writeRobots(outputDir, baseURL string, preview bool) error {
	var content string
	if preview {
		content = "User-agent: *\nDisallow: /\n"
	} else {
		content = fmt.Sprintf("User-agent: *\nAllow: /\nSitemap: %s/sitemap.xml\n", baseURL)
	}
	if err := os.WriteFile(filepath.Join(outputDir, "robots.txt"), []byte(content), 0o644); err != nil {
		return fmt.Errorf("write robots.txt: %w", err)
	}
	return nil
}

func writeBuildProvenance(outputDir, baseURL, commitSHA string, buildTime time.Time, preview bool) error {
	sha := strings.TrimSpace(commitSHA)
	if err := os.WriteFile(filepath.Join(outputDir, "build-sha.txt"), []byte(sha+"\n"), 0o644); err != nil {
		return fmt.Errorf("write build-sha.txt: %w", err)
	}

	info := buildInfo{
		Commit:  sha,
		BuiltAt: buildTime.UTC().Format(time.RFC3339),
		Preview: preview,
		BaseURL: baseURL,
	}
	raw, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal build-info.json: %w", err)
	}
	raw = append(raw, '\n')
	if err := os.WriteFile(filepath.Join(outputDir, "build-info.json"), raw, 0o644); err != nil {
		return fmt.Errorf("write build-info.json: %w", err)
	}
	return nil
}
