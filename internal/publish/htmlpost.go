package publish

import (
	"fmt"
	stdhtml "html"
	"net/url"
	"regexp"
	"strings"

	"github.com/kevalpattani/website/internal/article"
)

// PageMeta supplies page-level metadata for HTML post-processing after Snoopy renders a page.
type PageMeta struct {
	Kind         string // "home" | "blog" | "article" | "404"
	Title        string
	Description  string
	CanonicalURL string
	BaseURL      string
	RootPrefix   string // "", "../", "../../"
	Font         string // "serif" | "sans" | "mono"
	HasMath      bool
	Preview      bool
	SiteTitle    string
	AuthorName   string
	Article      *article.Article
	MathHTML     map[string]string
}

type tocHeading struct {
	Level int
	ID    string
	Text  string
}

var (
	headBlockRe    = regexp.MustCompile(`(?s)(?:<!--SITEGEN:HEAD_START-->|<meta\s+name="sitegen-head"\s+content="start"\s*/?>).*?(?:<!--SITEGEN:HEAD_END-->|<meta\s+name="sitegen-head"\s+content="end"\s*/?>)`)
	bodyClassRe    = regexp.MustCompile(`<body([^>]*?)\sclass="[^"]*"`)
	bodyOpenRe     = regexp.MustCompile(`<body([^>]*)>`)
	navHomeRe      = regexp.MustCompile(`(<a\b[^>]*\bdata-nav="home")([^>]*>)`)
	navBlogRe      = regexp.MustCompile(`(<a\b[^>]*\bdata-nav="blog")([^>]*>)`)
	tableRe        = regexp.MustCompile(`(?s)<table\b[^>]*>.*?</table>`)
	leadingH1Re    = regexp.MustCompile(`(?s)^\s*<h1\b[^>]*>.*?</h1>\s*`)
	proseHeadingRe = regexp.MustCompile(`(?s)<h([2-4])([^>]*)\bid="([^"]+)"([^>]*)>(.*?)</h[2-4]>`)
	katexMathMLRe  = regexp.MustCompile(`(?s)<span class="katex-mathml">.*?</span>`)
	htmlTagRe      = regexp.MustCompile(`<[^>]+>`)
	relAttrRe      = regexp.MustCompile(`\b(href|src)="([^"]*)"`)
)

// PostProcessPage applies metadata injection, typography/nav attributes, 404 path rewriting,
// build-time Chroma syntax highlighting, KaTeX placeholder substitution, table wrapping,
// heading anchor links, TOC generation, and article header/footer chrome.
func PostProcessPage(htmlStr string, meta PageMeta) (string, error) {
	out := htmlStr

	// (a) Replace head metadata block.
	headHTML := buildHeadMeta(meta)
	if headBlockRe.MatchString(out) {
		out = headBlockRe.ReplaceAllStringFunc(out, func(string) string {
			return headHTML
		})
	}

	// (b) Update <body> class for font and page kind.
	font := normalizeFont(meta.Font)
	kind := meta.Kind
	if kind == "" {
		kind = "default"
	}
	bodyClass := fmt.Sprintf("font-%s page-%s", font, kind)
	if bodyClassRe.MatchString(out) {
		out = bodyClassRe.ReplaceAllString(out, fmt.Sprintf(`<body$1 class="%s"`, bodyClass))
	} else if bodyOpenRe.MatchString(out) {
		out = bodyOpenRe.ReplaceAllString(out, fmt.Sprintf(`<body$1 class="%s">`, bodyClass))
	}

	// (c) Set aria-current="page" on active primary nav link.
	switch meta.Kind {
	case "home":
		out = setAriaCurrent(out, navHomeRe)
	case "blog", "article":
		out = setAriaCurrent(out, navBlogRe)
	}

	// (d) Rewrite relative asset and navigation links on 404 pages using BaseURL path prefix.
	if meta.Kind == "404" {
		out = rewrite404Links(out, meta.BaseURL)
	}

	// (e) Build-time Chroma syntax highlighting.
	var err error
	out, err = HighlightCodeBlocks(out)
	if err != nil {
		return "", fmt.Errorf("highlight code blocks: %w", err)
	}

	// (f) Substitute rendered KaTeX math HTML without double-wrapping .math-display.
	if len(meta.MathHTML) > 0 {
		out = substituteMathHTML(out, meta.MathHTML)
	}

	// (g) Wrap <table>...</table> in <div class="table-wrap">...</div> idempotently.
	out = wrapTables(out)

	// (h) Process .prose: strip duplicate leading <h1> on articles, add heading anchors, collect TOC.
	var headings []tocHeading
	if start, contentStart, contentEnd, ok := findProseDiv(out); ok {
		_ = start
		proseHTML := out[contentStart:contentEnd]
		if meta.Kind == "article" && meta.Article != nil {
			proseHTML = leadingH1Re.ReplaceAllString(proseHTML, "")
		}
		proseHTML, headings = enhanceHeadings(proseHTML)
		out = out[:contentStart] + proseHTML + out[contentEnd:]
	}

	// (i) Inject article header, TOC, and prev/next footer on article pages.
	if meta.Kind == "article" && meta.Article != nil {
		headerHTML := buildArticleHeader(meta.Article)
		out = replaceSlot(out, "article-header", "<!--SITEGEN:ARTICLE_HEADER-->", headerHTML)

		tocHTML := buildArticleTOC(meta.Article, headings)
		out = replaceSlot(out, "article-toc", "<!--SITEGEN:ARTICLE_TOC-->", tocHTML)

		footerHTML := buildArticleFooter(meta.Article)
		out = replaceSlot(out, "article-footer", "<!--SITEGEN:ARTICLE_FOOTER-->", footerHTML)
	}

	// (j) Remove any remaining SITEGEN markers cleanly.
	out = replaceSlot(out, "article-header", "<!--SITEGEN:ARTICLE_HEADER-->", "")
	out = replaceSlot(out, "article-toc", "<!--SITEGEN:ARTICLE_TOC-->", "")
	out = replaceSlot(out, "article-footer", "<!--SITEGEN:ARTICLE_FOOTER-->", "")

	return out, nil
}

func replaceSlot(htmlStr, slotName, commentMarker, replacement string) string {
	tmplMarker := fmt.Sprintf(`<template data-sitegen="%s"></template>`, slotName)
	if strings.Contains(htmlStr, tmplMarker) {
		return strings.ReplaceAll(htmlStr, tmplMarker, replacement)
	}
	return strings.ReplaceAll(htmlStr, commentMarker, replacement)
}

func normalizeFont(font string) string {
	switch strings.ToLower(strings.TrimSpace(font)) {
	case "sans":
		return "sans"
	case "mono":
		return "mono"
	default:
		return "serif"
	}
}

func buildHeadMeta(meta PageMeta) string {
	var b strings.Builder

	siteTitle := strings.TrimSpace(meta.SiteTitle)
	pageTitle := strings.TrimSpace(meta.Title)

	fullTitle := pageTitle
	if meta.Kind == "home" || pageTitle == "" || pageTitle == siteTitle {
		if siteTitle != "" {
			fullTitle = siteTitle
		}
	} else if siteTitle != "" {
		fullTitle = pageTitle + " — " + siteTitle
	}

	b.WriteString("<title>")
	b.WriteString(stdhtml.EscapeString(fullTitle))
	b.WriteString("</title>\n")

	desc := strings.TrimSpace(meta.Description)
	if desc != "" {
		b.WriteString(`  <meta name="description" content="`)
		b.WriteString(stdhtml.EscapeString(desc))
		b.WriteString("\">\n")
	}

	canonical := cleanCanonicalURL(meta.CanonicalURL)
	if canonical != "" {
		b.WriteString(`  <link rel="canonical" href="`)
		b.WriteString(stdhtml.EscapeString(canonical))
		b.WriteString("\">\n")
	}

	ogTitle := pageTitle
	if ogTitle == "" {
		ogTitle = fullTitle
	}
	ogType := "website"
	if meta.Kind == "article" {
		ogType = "article"
	}

	b.WriteString(`  <meta property="og:title" content="`)
	b.WriteString(stdhtml.EscapeString(ogTitle))
	b.WriteString("\">\n")

	if desc != "" {
		b.WriteString(`  <meta property="og:description" content="`)
		b.WriteString(stdhtml.EscapeString(desc))
		b.WriteString("\">\n")
	}

	b.WriteString(`  <meta property="og:type" content="`)
	b.WriteString(ogType)
	b.WriteString("\">\n")

	if canonical != "" {
		b.WriteString(`  <meta property="og:url" content="`)
		b.WriteString(stdhtml.EscapeString(canonical))
		b.WriteString("\">\n")
	}

	if siteTitle != "" {
		b.WriteString(`  <meta property="og:site_name" content="`)
		b.WriteString(stdhtml.EscapeString(siteTitle))
		b.WriteString("\">\n")
	}

	if meta.Preview {
		b.WriteString(`  <meta name="robots" content="noindex, nofollow">` + "\n")
	}

	if meta.HasMath {
		href := meta.RootPrefix + "assets/vendor/katex/katex.min.css"
		b.WriteString(`  <link rel="stylesheet" href="`)
		b.WriteString(stdhtml.EscapeString(href))
		b.WriteString("\">\n")
	}

	return strings.TrimRight(b.String(), "\n")
}

// cleanCanonicalURL removes trailing index.html while preserving trailing slashes for directories.
func cleanCanonicalURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		if strings.HasSuffix(raw, "/index.html") {
			return strings.TrimSuffix(raw, "index.html")
		}
		return strings.TrimSuffix(raw, "index.html")
	}

	path := u.Path
	for strings.Contains(path, "//") {
		path = strings.ReplaceAll(path, "//", "/")
	}
	if strings.HasSuffix(path, "/index.html") {
		path = strings.TrimSuffix(path, "index.html")
	} else if path == "index.html" {
		path = "/"
	}
	if path == "" && u.Host != "" {
		path = "/"
	}
	u.Path = path
	return u.String()
}

func setAriaCurrent(htmlStr string, re *regexp.Regexp) string {
	return re.ReplaceAllStringFunc(htmlStr, func(m string) string {
		if strings.Contains(m, "aria-current=") {
			return m
		}
		return re.ReplaceAllString(m, `$1 aria-current="page"$2`)
	})
}

func basePathPrefix(baseURL string) string {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "/"
	}
	u, err := url.Parse(baseURL)
	if err != nil {
		return "/"
	}
	p := strings.TrimRight(u.Path, "/")
	if p == "" {
		return "/"
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p + "/"
}

// rewrite404Links rewrites root-relative asset/navigation paths on 404.html to use the
// site's BaseURL path prefix (e.g., "/" on kvlp.in, "/website/" on GitHub Pages preview).
func rewrite404Links(htmlStr, baseURL string) string {
	prefix := basePathPrefix(baseURL)
	return relAttrRe.ReplaceAllStringFunc(htmlStr, func(m string) string {
		sub := relAttrRe.FindStringSubmatch(m)
		if len(sub) != 3 {
			return m
		}
		attr, val := sub[1], sub[2]
		switch {
		case val == "./" || val == ".":
			return fmt.Sprintf(`%s="%s"`, attr, prefix)
		case strings.HasPrefix(val, "assets/"):
			return fmt.Sprintf(`%s="%s%s"`, attr, prefix, val)
		case strings.HasPrefix(val, "blog/"):
			return fmt.Sprintf(`%s="%s%s"`, attr, prefix, val)
		case val == "blog":
			return fmt.Sprintf(`%s="%sblog/"`, attr, prefix)
		case val == "feed.xml":
			return fmt.Sprintf(`%s="%sfeed.xml"`, attr, prefix)
		default:
			return m
		}
	})
}

func substituteMathHTML(htmlStr string, mathHTML map[string]string) string {
	out := htmlStr
	for ph, rendered := range mathHTML {
		wrappedPlaceholder := `<div class="math-display">` + ph + `</div>`
		trimmedRendered := strings.TrimSpace(rendered)
		if strings.HasPrefix(trimmedRendered, `<div class="math-display">`) && strings.Contains(out, wrappedPlaceholder) {
			out = strings.ReplaceAll(out, wrappedPlaceholder, rendered)
		}
		out = strings.ReplaceAll(out, ph, rendered)
	}
	// Guard against accidental <p><div class="math-display">...</div></p> nesting.
	out = strings.ReplaceAll(out, `<p><div class="math-display">`, `<div class="math-display">`)
	out = strings.ReplaceAll(out, `</div></p>`, `</div>`)
	return out
}

func wrapTables(htmlStr string) string {
	locs := tableRe.FindAllStringIndex(htmlStr, -1)
	if len(locs) == 0 {
		return htmlStr
	}

	var b strings.Builder
	last := 0
	for _, loc := range locs {
		start, end := loc[0], loc[1]
		before := htmlStr[last:start]
		b.WriteString(before)

		// Idempotency check: skip wrapping if already wrapped or if this is Chroma's line-number table.
		trimmedBefore := strings.TrimSpace(htmlStr[:start])
		tableHTML := htmlStr[start:end]
		if strings.HasSuffix(trimmedBefore, `<div class="table-wrap">`) || strings.Contains(tableHTML[:min(40, len(tableHTML))], `class="lntable"`) {
			b.WriteString(tableHTML)
		} else {
			b.WriteString(`<div class="table-wrap">`)
			b.WriteString(tableHTML)
			b.WriteString(`</div>`)
		}
		last = end
	}
	b.WriteString(htmlStr[last:])
	return b.String()
}

// findProseDiv locates `<div class="prose">` and its balanced closing `</div>`.
func findProseDiv(htmlStr string) (openStart, contentStart, contentEnd int, ok bool) {
	marker := `<div class="prose">`
	idx := strings.Index(htmlStr, marker)
	if idx == -1 {
		return 0, 0, 0, false
	}
	contentStart = idx + len(marker)
	depth := 1
	i := contentStart
	n := len(htmlStr)

	for i < n {
		nextOpen := strings.Index(htmlStr[i:], "<div")
		nextClose := strings.Index(htmlStr[i:], "</div>")

		if nextClose == -1 {
			return 0, 0, 0, false
		}

		if nextOpen != -1 && nextOpen < nextClose {
			absOpen := i + nextOpen
			// Confirm `<div` is followed by whitespace or `>` (not e.g. `<divider`).
			after := absOpen + 4
			if after < n && (htmlStr[after] == ' ' || htmlStr[after] == '>' || htmlStr[after] == '\t' || htmlStr[after] == '\n') {
				depth++
			}
			i = after
			continue
		}

		absClose := i + nextClose
		depth--
		if depth == 0 {
			return idx, contentStart, absClose, true
		}
		i = absClose + len("</div>")
	}
	return 0, 0, 0, false
}

func enhanceHeadings(proseHTML string) (string, []tocHeading) {
	var headings []tocHeading

	updated := proseHeadingRe.ReplaceAllStringFunc(proseHTML, func(match string) string {
		sub := proseHeadingRe.FindStringSubmatch(match)
		if len(sub) != 6 {
			return match
		}
		levelStr, preAttrs, id, postAttrs, inner := sub[1], sub[2], sub[3], sub[4], sub[5]
		level := int(levelStr[0] - '0')

		// Strip any existing anchor when computing heading text.
		plain := extractHeadingPlainText(inner)
		if (level == 2 || level == 3) && plain != "" {
			headings = append(headings, tocHeading{
				Level: level,
				ID:    id,
				Text:  plain,
			})
		}

		if strings.Contains(inner, `class="heading-anchor"`) {
			return match
		}

		anchor := fmt.Sprintf(
			` <a class="heading-anchor" href="#%s" aria-label="Link to section">#</a>`,
			stdhtml.EscapeString(id),
		)
		return fmt.Sprintf(`<h%s%sid="%s"%s>%s%s</h%s>`,
			levelStr, preAttrs, id, postAttrs, inner, anchor, levelStr)
	})

	return updated, headings
}

func extractHeadingPlainText(innerHTML string) string {
	// Remove KaTeX MathML duplicate branch if heading contains inline math.
	cleaned := katexMathMLRe.ReplaceAllString(innerHTML, "")
	cleaned = htmlTagRe.ReplaceAllString(cleaned, "")
	cleaned = stdhtml.UnescapeString(cleaned)
	cleaned = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(cleaned), "#"))
	return strings.Join(strings.Fields(cleaned), " ")
}

func buildArticleHeader(a *article.Article) string {
	var b strings.Builder
	b.WriteString("<header class=\"article-header\">\n")

	if a.IsExample {
		b.WriteString("  <div class=\"draft-banner\" role=\"note\">Development Example — included in local/preview builds only and excluded from public production releases.</div>\n")
	} else if a.Draft {
		b.WriteString("  <div class=\"draft-banner\" role=\"note\">Draft — preview only, excluded from public production builds and feeds.</div>\n")
	}

	b.WriteString("  <h1 class=\"article-title\">")
	b.WriteString(stdhtml.EscapeString(a.Title))
	b.WriteString("</h1>\n")

	if desc := strings.TrimSpace(a.Description); desc != "" {
		b.WriteString("  <p class=\"article-description\">")
		b.WriteString(stdhtml.EscapeString(desc))
		b.WriteString("</p>\n")
	}

	b.WriteString("  <div class=\"article-meta\">\n")

	dateDisplay := a.DateStr
	dateAttr := a.DateStr
	if !a.Date.IsZero() {
		dateDisplay = a.Date.Format("January 2, 2006")
		if dateAttr == "" {
			dateAttr = a.Date.Format("2006-01-02")
		}
	}
	if dateDisplay != "" {
		b.WriteString(fmt.Sprintf("    <time datetime=\"%s\">%s</time>\n",
			stdhtml.EscapeString(dateAttr), stdhtml.EscapeString(dateDisplay)))
	}

	if !a.Updated.IsZero() && a.UpdatedStr != "" && a.UpdatedStr != a.DateStr {
		updDisplay := a.Updated.Format("January 2, 2006")
		b.WriteString(fmt.Sprintf("    <span>Updated <time datetime=\"%s\">%s</time></span>\n",
			stdhtml.EscapeString(a.UpdatedStr), stdhtml.EscapeString(updDisplay)))
	}

	if a.ReadingTime > 0 {
		b.WriteString(fmt.Sprintf("    <span>%d min read</span>\n", a.ReadingTime))
	}

	if len(a.Tags) > 0 {
		b.WriteString("    <ul class=\"tag-list\" aria-label=\"Topics\">\n")
		for _, tag := range a.Tags {
			t := strings.TrimSpace(tag)
			if t == "" {
				continue
			}
			b.WriteString("      <li class=\"tag\">")
			b.WriteString(stdhtml.EscapeString(t))
			b.WriteString("</li>\n")
		}
		b.WriteString("    </ul>\n")
	}

	b.WriteString("  </div>\n")
	b.WriteString("</header>")
	return b.String()
}

func buildArticleTOC(a *article.Article, headings []tocHeading) string {
	show := false
	if a.TOC != nil {
		show = *a.TOC && len(headings) > 0
	} else {
		show = len(headings) >= 3
	}
	if !show {
		return ""
	}

	var b strings.Builder
	b.WriteString("<details class=\"article-toc\">\n")
	b.WriteString("  <summary>Contents</summary>\n")
	b.WriteString("  <nav aria-label=\"Table of contents\">\n")
	b.WriteString("    <ol>\n")
	for _, h := range headings {
		if h.Level == 3 {
			b.WriteString(fmt.Sprintf("      <li class=\"toc-sub\"><a href=\"#%s\">%s</a></li>\n",
				stdhtml.EscapeString(h.ID), stdhtml.EscapeString(h.Text)))
		} else {
			b.WriteString(fmt.Sprintf("      <li><a href=\"#%s\">%s</a></li>\n",
				stdhtml.EscapeString(h.ID), stdhtml.EscapeString(h.Text)))
		}
	}
	b.WriteString("    </ol>\n")
	b.WriteString("  </nav>\n")
	b.WriteString("</details>")
	return b.String()
}

func buildArticleFooter(a *article.Article) string {
	var b strings.Builder
	b.WriteString("<nav class=\"article-nav\" aria-label=\"Article navigation\">\n")

	if a.Prev != nil || a.Next != nil {
		b.WriteString("  <div class=\"article-nav-links\">\n")
		if a.Prev != nil {
			b.WriteString(fmt.Sprintf(
				"    <a class=\"article-nav-prev\" href=\"../%s/\"><span class=\"article-nav-label\">Previous</span><span class=\"article-nav-title\">%s</span></a>\n",
				stdhtml.EscapeString(a.Prev.Slug),
				stdhtml.EscapeString(a.Prev.Title),
			))
		}
		if a.Next != nil {
			b.WriteString(fmt.Sprintf(
				"    <a class=\"article-nav-next\" href=\"../%s/\"><span class=\"article-nav-label\">Next</span><span class=\"article-nav-title\">%s</span></a>\n",
				stdhtml.EscapeString(a.Next.Slug),
				stdhtml.EscapeString(a.Next.Title),
			))
		}
		b.WriteString("  </div>\n")
	}

	b.WriteString("  <div class=\"article-back\"><a href=\"../\">&larr; Back to Blog</a></div>\n")
	b.WriteString("</nav>")
	return b.String()
}
