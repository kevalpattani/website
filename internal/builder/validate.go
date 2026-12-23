package builder

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/net/html"
)

// ValidateOptions configures static output verification checks.
type ValidateOptions struct {
	StrictPublic bool
	Preview      bool
	BaseURL      string
	ExampleSlugs []string
}

var defaultKnownExampleSlugs = []string{
	"understanding-the-risc-v-pipeline",
	"practical-introduction-to-fpga-timing-closure",
	"mathematical-notes-on-quantum-transport",
}

// ValidateOutput verifies required files, well-formed HTML, internal link targets,
// strict public draft/example exclusion, and preview noindex directives.
func ValidateOutput(outputDir string, opts ValidateOptions) error {
	absOut, err := filepath.Abs(outputDir)
	if err != nil {
		return fmt.Errorf("resolve output dir: %w", err)
	}
	info, err := os.Stat(absOut)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("output directory %s does not exist or is not a directory", absOut)
	}

	var errs []string

	// 1. Required files exist and are non-empty.
	requiredFiles := []string{
		"index.html",
		filepath.Join("blog", "index.html"),
		"404.html",
		"feed.xml",
		"sitemap.xml",
		"robots.txt",
		"build-sha.txt",
	}
	for _, rel := range requiredFiles {
		p := filepath.Join(absOut, rel)
		fi, err := os.Stat(p)
		if err != nil {
			errs = append(errs, fmt.Sprintf("missing required file: %s", filepath.ToSlash(rel)))
			continue
		}
		if fi.IsDir() || fi.Size() == 0 {
			errs = append(errs, fmt.Sprintf("required file is empty: %s", filepath.ToSlash(rel)))
		}
	}

	// Build set of forbidden example slugs in StrictPublic mode.
	forbiddenSlugs := make(map[string]struct{})
	for _, s := range defaultKnownExampleSlugs {
		forbiddenSlugs[s] = struct{}{}
	}
	for _, s := range opts.ExampleSlugs {
		if s = strings.TrimSpace(s); s != "" {
			forbiddenSlugs[s] = struct{}{}
		}
	}

	// Determine optional URL subpath prefix (e.g., "/website" for GitHub Pages preview).
	basePath := extractBasePath(opts.BaseURL)
	if basePath == "" {
		basePath = detectBuildInfoBasePath(absOut)
	}

	// 2. Walk and validate every HTML page.
	walkErr := filepath.WalkDir(absOut, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if strings.HasPrefix(entry.Name(), ".") && path != absOut {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(entry.Name()), ".html") {
			return nil
		}

		rel, _ := filepath.Rel(absOut, path)
		relSlash := filepath.ToSlash(rel)

		rawBytes, err := os.ReadFile(path)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: read error: %v", relSlash, err))
			return nil
		}
		content := string(rawBytes)
		lower := strings.ToLower(content)

		// Basic HTML completeness checks.
		if !strings.Contains(lower, "<!doctype html>") {
			errs = append(errs, fmt.Sprintf("%s: missing <!DOCTYPE html>", relSlash))
		}
		if !strings.Contains(lower, "<html") {
			errs = append(errs, fmt.Sprintf("%s: missing <html> tag", relSlash))
		}
		if !strings.Contains(lower, "<title") || !strings.Contains(lower, "</title>") {
			errs = append(errs, fmt.Sprintf("%s: missing <title> tag", relSlash))
		}
		if !strings.Contains(lower, "<main") {
			errs = append(errs, fmt.Sprintf("%s: missing <main> landmark", relSlash))
		}
		if !strings.Contains(lower, "</html>") {
			errs = append(errs, fmt.Sprintf("%s: missing closing </html> tag", relSlash))
		}

		// No leftover internal markers.
		if strings.Contains(content, "<!--SITEGEN:") || strings.Contains(content, "data-sitegen=") || strings.Contains(content, `name="sitegen-head"`) {
			errs = append(errs, fmt.Sprintf("%s: contains unreplaced sitegen template marker", relSlash))
		}
		if strings.Contains(content, "<!--MATH_") || strings.Contains(content, "SITEGENMATH") {
			errs = append(errs, fmt.Sprintf("%s: contains unreplaced <!--MATH_ / SITEGENMATH placeholder", relSlash))
		}

		// StrictPublic draft/example leak checks.
		if opts.StrictPublic {
			if strings.Contains(content, "draft-banner") || strings.Contains(content, "draft-badge") {
				errs = append(errs, fmt.Sprintf("%s: contains draft/example banner or badge in strict public build", relSlash))
			}
			for slug := range forbiddenSlugs {
				if strings.HasPrefix(relSlash, "blog/"+slug+"/") || strings.Contains(content, "blog/"+slug+"/") {
					errs = append(errs, fmt.Sprintf("%s: references development example slug %q in strict public build", relSlash, slug))
				}
			}
		}

		// Parse DOM for internal link checking and preview robots meta verification.
		doc, parseErr := html.Parse(strings.NewReader(content))
		if parseErr != nil {
			errs = append(errs, fmt.Sprintf("%s: HTML parse error: %v", relSlash, parseErr))
			return nil
		}

		hasPreviewNoindex := false
		pageDir := filepath.Dir(path)

		var inspect func(*html.Node)
		inspect = func(n *html.Node) {
			if n.Type == html.ElementNode {
				switch n.Data {
				case "meta":
					if opts.Preview && isNoIndexRobotsMeta(n) {
						hasPreviewNoindex = true
					}
				case "a", "link":
					if href, ok := getAttr(n, "href"); ok {
						if errMsg := verifyInternalRef(absOut, pageDir, relSlash, n.Data, href, basePath); errMsg != "" {
							errs = append(errs, errMsg)
						}
					}
				case "img", "script":
					if src, ok := getAttr(n, "src"); ok {
						if errMsg := verifyInternalRef(absOut, pageDir, relSlash, n.Data, src, basePath); errMsg != "" {
							errs = append(errs, errMsg)
						}
					}
				}
			}
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				inspect(c)
			}
		}
		inspect(doc)

		if opts.Preview && !hasPreviewNoindex {
			errs = append(errs, fmt.Sprintf("%s: missing <meta name=\"robots\" content=\"noindex, nofollow\"> in preview build", relSlash))
		}
		return nil
	})
	if walkErr != nil {
		return fmt.Errorf("walk output dir %s: %w", absOut, walkErr)
	}

	// 3. In StrictPublic mode, ensure feed.xml and sitemap.xml never leak example slugs.
	if opts.StrictPublic {
		for _, metaFile := range []string{"feed.xml", "sitemap.xml"} {
			data, err := os.ReadFile(filepath.Join(absOut, metaFile))
			if err != nil {
				continue
			}
			text := string(data)
			for slug := range forbiddenSlugs {
				if strings.Contains(text, "/blog/"+slug+"/") {
					errs = append(errs, fmt.Sprintf("%s: leaks development example slug %q in strict public build", metaFile, slug))
				}
			}
		}
	}

	if len(errs) > 0 {
		return fmt.Errorf("validation failed with %d issue(s):\n  - %s", len(errs), strings.Join(errs, "\n  - "))
	}
	return nil
}

func isNoIndexRobotsMeta(n *html.Node) bool {
	name, hasName := getAttr(n, "name")
	content, hasContent := getAttr(n, "content")
	if !hasName || !hasContent {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(name), "robots") {
		return false
	}
	lc := strings.ToLower(content)
	return strings.Contains(lc, "noindex") && strings.Contains(lc, "nofollow")
}

func getAttr(n *html.Node, key string) (string, bool) {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val, true
		}
	}
	return "", false
}

func verifyInternalRef(absOut, pageDir, relPage, tag, rawRef, basePath string) string {
	ref := strings.TrimSpace(rawRef)
	if ref == "" || strings.HasPrefix(ref, "#") {
		return ""
	}
	lower := strings.ToLower(ref)
	for _, prefix := range []string{"http://", "https://", "//", "mailto:", "tel:", "javascript:", "data:"} {
		if strings.HasPrefix(lower, prefix) {
			return ""
		}
	}

	// Strip fragment and query string.
	u, err := url.Parse(ref)
	if err != nil {
		return fmt.Sprintf("%s: invalid URL %q in <%s>", relPage, rawRef, tag)
	}
	targetPath := u.Path
	if targetPath == "" {
		return ""
	}

	var resolved string
	if strings.HasPrefix(targetPath, "/") {
		relFromRoot := targetPath
		if basePath != "" {
			if relFromRoot == basePath {
				relFromRoot = "/"
			} else if strings.HasPrefix(relFromRoot, basePath+"/") {
				relFromRoot = strings.TrimPrefix(relFromRoot, basePath)
			} else {
				return fmt.Sprintf("%s: root-relative link %q in <%s> is missing required base path %q", relPage, rawRef, tag, basePath+"/")
			}
		}
		resolved = filepath.Join(absOut, filepath.FromSlash(strings.TrimPrefix(relFromRoot, "/")))
	} else {
		resolved = filepath.Join(pageDir, filepath.FromSlash(targetPath))
	}
	resolved = filepath.Clean(resolved)

	// Guard against escaping output root.
	relToOut, err := filepath.Rel(absOut, resolved)
	if err != nil || strings.HasPrefix(relToOut, "..") {
		return fmt.Sprintf("%s: internal link %q in <%s> escapes output directory", relPage, rawRef, tag)
	}

	fi, err := os.Stat(resolved)
	if err == nil {
		if !fi.IsDir() {
			return ""
		}
		// Clean directory URL must have an index.html inside.
		indexFile := filepath.Join(resolved, "index.html")
		if idxInfo, idxErr := os.Stat(indexFile); idxErr == nil && !idxInfo.IsDir() {
			return ""
		}
		return fmt.Sprintf("%s: broken directory link %q in <%s> (missing index.html)", relPage, rawRef, tag)
	}

	return fmt.Sprintf("%s: broken internal reference %q in <%s>", relPage, rawRef, tag)
}

func extractBasePath(rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return ""
	}
	p := strings.TrimRight(u.Path, "/")
	if p == "" || p == "/" {
		return ""
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

func detectBuildInfoBasePath(absOut string) string {
	data, err := os.ReadFile(filepath.Join(absOut, "build-info.json"))
	if err != nil {
		return ""
	}
	var info struct {
		BaseURL string `json:"base_url"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return ""
	}
	return extractBasePath(info.BaseURL)
}
