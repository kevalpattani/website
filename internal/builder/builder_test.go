package builder

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kevalpattani/website/internal/article"
	"github.com/kevalpattani/website/internal/config"
)

func TestRenderHomeMarkdown(t *testing.T) {
	site := &config.SiteConfig{
		Site: config.SiteMeta{
			Title:   "Keval Pattani",
			Tagline: "Notes",
		},
		Author: config.AuthorInfo{
			Name:      "Keval Pattani",
			Greeting:  "Hey, I'm Keval.",
			Intro:     []string{"Paragraph one.", "Paragraph two."},
			Interests: []string{"Computer architecture & RISC-V"},
			Exploring: []string{"FPGA timing closure"},
		},
		Social: config.SocialLinks{
			GitHub:    "https://github.com/kevalpattani",
			LinkedIn:  "https://linkedin.com/in/keval-p-742164338",
			Instagram: "https://instagram.com/keval_p1",
			Email:     "kevalpattani123@gmail.com",
			Resume:    "https://kvlp.in/resume",
		},
		Typography: config.Typography{
			DefaultFont:      "serif",
			RecentPostsCount: 2,
		},
	}

	arts := []*article.Article{
		{Title: "Post 1", Description: "Desc 1", Slug: "post-1", Date: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), DateStr: "2026-04-01", ReadingTime: 3},
	}

	homeMD := renderHomeMarkdown(site, arts)
	for _, want := range []string{
		`class="home-intro"`,
		`class="social-icons"`,
		`https://github.com/kevalpattani`,
		`https://linkedin.com/in/keval-p-742164338`,
		`https://instagram.com/keval_p1`,
		`<svg `,
		`class="home-meta-links"`,
		`mailto:kevalpattani123@gmail.com`,
		`Contact me here`,
		`https://kvlp.in/resume`,
		`Resume`,
	} {
		if !strings.Contains(homeMD, want) {
			t.Errorf("home markdown missing %q", want)
		}
	}
	for _, unwanted := range []string{
		"Technical Interests",
		"Currently",
		"Recent Writing",
		"Elsewhere",
		"feed.xml",
		"RSS",
		"post-1",
	} {
		if strings.Contains(homeMD, unwanted) {
			t.Errorf("home markdown should not contain %q", unwanted)
		}
	}
}

func TestRenderBlogArchiveMarkdown(t *testing.T) {
	emptyMD := renderBlogArchiveMarkdown(nil)
	if !strings.Contains(emptyMD, `class="archive-header"`) || !strings.Contains(emptyMD, `class="empty-archive"`) {
		t.Fatalf("unexpected empty archive markdown:\n%s", emptyMD)
	}
	if strings.Contains(emptyMD, "feed.xml") || strings.Contains(emptyMD, "RSS") {
		t.Fatalf("blog archive should not contain RSS link:\n%s", emptyMD)
	}

	arts := []*article.Article{
		{Title: "Newer Post", Description: "D1", Slug: "newer", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), DateStr: "2026-05-01", Tags: []string{"RISC-V", "FPGA"}, ReadingTime: 4},
		{Title: "Older Post", Description: "D2", Slug: "older", Date: time.Date(2025, 11, 10, 0, 0, 0, 0, time.UTC), DateStr: "2025-11-10", Tags: []string{"FPGA"}, ReadingTime: 2, IsExample: true},
	}
	md := renderBlogArchiveMarkdown(arts)
	for _, want := range []string{
		`class="archive-controls"`,
		`class="archive-year-group"`,
		`<h2 class="archive-year">2026</h2>`,
		`<h2 class="archive-year">2025</h2>`,
		`data-tags="risc-v,fpga"`,
		`data-search="`,
		`href="newer/"`,
		`href="older/"`,
		`<span class="draft-badge">Example</span>`,
	} {
		if !strings.Contains(md, want) {
			t.Errorf("blog archive markdown missing %q", want)
		}
	}
	if strings.Contains(md, `class="tag-filter-collapse"`) {
		t.Errorf("archive with <= 8 tags should not collapse topic filters")
	}

	manyTagArts := []*article.Article{
		{Title: "A", Description: "D", Slug: "a", Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), DateStr: "2026-05-01", Tags: []string{"t1", "t2", "t3", "t4", "t5", "t6", "t7", "t8", "t9"}, ReadingTime: 3},
	}
	manyMD := renderBlogArchiveMarkdown(manyTagArts)
	if !strings.Contains(manyMD, `<details class="tag-filter-collapse">`) || !strings.Contains(manyMD, `Filter by topic (9)`) {
		t.Errorf("archive with > 8 tags should render collapsible Filter by topic control")
	}
}

func TestValidateOutputChecks(t *testing.T) {
	makeValidSite := func(t *testing.T, preview bool) string {
		t.Helper()
		dir := t.TempDir()
		robotsMeta := ""
		if preview {
			robotsMeta = `<meta name="robots" content="noindex, nofollow">`
		}
		write := func(rel, content string) {
			p := filepath.Join(dir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(content), 0644); err != nil {
				t.Fatal(err)
			}
		}

		write("assets/css/style.css", "body{}")
		write("feed.xml", "<rss></rss>")
		write("sitemap.xml", "<urlset></urlset>")
		write("robots.txt", "User-agent: *\nAllow: /\n")
		write("build-sha.txt", "abc123\n")
		write("index.html", "<!DOCTYPE html><html><head><title>Home</title>"+robotsMeta+`<link rel="stylesheet" href="assets/css/style.css"></head><body><main><a href="blog/">Blog</a></main></body></html>`)
		write("blog/index.html", "<!DOCTYPE html><html><head><title>Blog</title>"+robotsMeta+`<link rel="stylesheet" href="../assets/css/style.css"></head><body><main><a href="../feed.xml">RSS</a></main></body></html>`)
		write("404.html", "<!DOCTYPE html><html><head><title>404</title>"+robotsMeta+`</head><body><main><a href="./">Home</a></main></body></html>`)
		return dir
	}

	t.Run("valid production site", func(t *testing.T) {
		dir := makeValidSite(t, false)
		if err := ValidateOutput(dir, ValidateOptions{StrictPublic: true}); err != nil {
			t.Fatalf("expected valid site to pass, got: %v", err)
		}
	})

	t.Run("valid preview site", func(t *testing.T) {
		dir := makeValidSite(t, true)
		if err := ValidateOutput(dir, ValidateOptions{StrictPublic: true, Preview: true}); err != nil {
			t.Fatalf("expected valid preview site to pass, got: %v", err)
		}
	})

	t.Run("preview missing noindex fails", func(t *testing.T) {
		dir := makeValidSite(t, false)
		err := ValidateOutput(dir, ValidateOptions{StrictPublic: true, Preview: true})
		if err == nil || !strings.Contains(err.Error(), "noindex") {
			t.Fatalf("expected preview noindex error, got: %v", err)
		}
	})

	t.Run("broken internal link fails", func(t *testing.T) {
		dir := makeValidSite(t, false)
		p := filepath.Join(dir, "index.html")
		bad := `<!DOCTYPE html><html><head><title>Home</title></head><body><main><a href="blog/missing/">Broken</a></main></body></html>`
		if err := os.WriteFile(p, []byte(bad), 0644); err != nil {
			t.Fatal(err)
		}
		err := ValidateOutput(dir, ValidateOptions{StrictPublic: true})
		if err == nil || !strings.Contains(err.Error(), "blog/missing/") {
			t.Fatalf("expected broken link error, got: %v", err)
		}
	})

	t.Run("leftover marker fails", func(t *testing.T) {
		dir := makeValidSite(t, false)
		p := filepath.Join(dir, "index.html")
		bad := `<!DOCTYPE html><html><head><title>Home</title></head><body><main><!--MATH_1--></main></body></html>`
		if err := os.WriteFile(p, []byte(bad), 0644); err != nil {
			t.Fatal(err)
		}
		err := ValidateOutput(dir, ValidateOptions{StrictPublic: true})
		if err == nil || !strings.Contains(err.Error(), "<!--MATH_") {
			t.Fatalf("expected leftover math marker error, got: %v", err)
		}
	})

	t.Run("strict public rejects draft banner and example slug", func(t *testing.T) {
		dir := makeValidSite(t, false)
		p := filepath.Join(dir, "blog", "index.html")
		bad := `<!DOCTYPE html><html><head><title>Blog</title></head><body><main><div class="draft-banner">Draft</div></main></body></html>`
		if err := os.WriteFile(p, []byte(bad), 0644); err != nil {
			t.Fatal(err)
		}
		err := ValidateOutput(dir, ValidateOptions{StrictPublic: true})
		if err == nil || !strings.Contains(err.Error(), "draft") {
			t.Fatalf("expected strict public draft error, got: %v", err)
		}
	})
}

func TestServeStaticFileCleanURLsAnd404(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "blog"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>Home</h1>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "blog", "index.html"), []byte("<h1>Blog</h1>"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "404.html"), []byte("<h1>Custom 404</h1>"), 0644); err != nil {
		t.Fatal(err)
	}

	// Clean root URL.
	rr := httptest.NewRecorder()
	serveStaticFile(rr, httptest.NewRequest(http.MethodGet, "/", nil), dir)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Home") {
		t.Fatalf("GET / failed: code=%d body=%q", rr.Code, rr.Body.String())
	}
	if rr.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", rr.Header().Get("Cache-Control"))
	}

	// Directory redirect /blog -> /blog/.
	rr = httptest.NewRecorder()
	serveStaticFile(rr, httptest.NewRequest(http.MethodGet, "/blog", nil), dir)
	if rr.Code != http.StatusFound || rr.Header().Get("Location") != "/blog/" {
		t.Fatalf("GET /blog expected 302 -> /blog/, got code=%d loc=%q", rr.Code, rr.Header().Get("Location"))
	}

	// Clean directory URL /blog/.
	rr = httptest.NewRecorder()
	serveStaticFile(rr, httptest.NewRequest(http.MethodGet, "/blog/", nil), dir)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), "Blog") {
		t.Fatalf("GET /blog/ failed: code=%d body=%q", rr.Code, rr.Body.String())
	}

	// Custom 404 page.
	rr = httptest.NewRecorder()
	serveStaticFile(rr, httptest.NewRequest(http.MethodGet, "/does-not-exist", nil), dir)
	if rr.Code != http.StatusNotFound || !strings.Contains(rr.Body.String(), "Custom 404") {
		t.Fatalf("GET /does-not-exist failed: code=%d body=%q", rr.Code, rr.Body.String())
	}
}

func TestSnapshotDetectsChanges(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "post.md")
	if err := os.WriteFile(f, []byte("v1"), 0644); err != nil {
		t.Fatal(err)
	}
	s1 := takeSnapshot([]string{dir})
	s2 := takeSnapshot([]string{dir})
	if !snapshotsEqual(s1, s2) {
		t.Fatal("identical snapshots should be equal")
	}

	if err := os.WriteFile(f, []byte("version 2 longer"), 0644); err != nil {
		t.Fatal(err)
	}
	s3 := takeSnapshot([]string{dir})
	if snapshotsEqual(s1, s3) {
		t.Fatal("modified file should change snapshot")
	}
}

func TestBuildEndToEndWithPinnedSnoopy(t *testing.T) {
	snoopyBin, err := filepath.Abs(filepath.Join("..", "..", ".tools", "bin", "snoopy"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(snoopyBin); err != nil {
		t.Skipf("pinned snoopy binary not installed at %s", snoopyBin)
	}

	repoRoot := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		p := filepath.Join(repoRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	write("site.yaml", `
site:
  title: "Keval Pattani"
  tagline: "Systems & hardware notes."
  language: "en"
  production_url: "https://kvlp.in"
  preview_url: "https://kevalpattani.github.io/website"
author:
  name: "Keval Pattani"
  greeting: "Hey, I'm Keval."
  intro:
    - "Building hardware and systems."
  interests:
    - "RISC-V"
  exploring:
    - "FPGAs"
social:
  github: "https://github.com/kevalpattani"
  linkedin: "[TO BE PROVIDED]"
  email: "[TO BE PROVIDED]"
typography:
  default_font: "serif"
  recent_posts_count: 5
`)

	write("templates/default.html", `<!DOCTYPE html>
<html lang="{{.Site.Language}}">
<head>
  <meta charset="utf-8">
  <!--SITEGEN:HEAD_START-->
  <title>{{.Title}} — {{.Site.Title}}</title>
  <!--SITEGEN:HEAD_END-->
  <link rel="stylesheet" href="{{.Root}}assets/css/style.css">
</head>
<body class="font-serif">
  <header><a data-nav="home" href="{{.Root}}./">{{.Site.Title}}</a> <a data-nav="blog" href="{{.Root}}blog/">Blog</a></header>
  <main id="main">
    <!--SITEGEN:ARTICLE_HEADER-->
    <!--SITEGEN:ARTICLE_TOC-->
    <div class="prose">
    {{.Content}}
    </div>
    <!--SITEGEN:ARTICLE_FOOTER-->
  </main>
</body>
</html>
`)
	write("assets/css/style.css", "body { font-family: serif; }\n")
	write("articles/hello-world/index.md", "---\ntitle: Hello World\ndescription: First technical post.\ndate: 2026-04-01\ntags:\n  - systems\ndraft: false\nmath: false\nfont: serif\n---\n\n## Section One\n\n![Diagram](images/fig.svg)\n")
	write("articles/hello-world/images/fig.svg", "<svg></svg>")
	write("drafts/secret-draft/index.md", "---\ntitle: Secret Draft\ndescription: Not ready.\ndate: 2026-04-02\ndraft: true\n---\nWIP\n")
	write("examples/understanding-the-risc-v-pipeline/index.md", "---\ntitle: RISC-V Example\ndescription: Dev example.\ndate: 2026-01-01\n---\nExample\n")

	outDir := filepath.Join(repoRoot, "dist")
	res, err := Build(BuildOptions{
		RepoRoot:  repoRoot,
		OutputDir: outDir,
		SnoopyBin: snoopyBin,
		CommitSHA: "testsha123",
		Validate:  true,
	})
	if err != nil {
		t.Fatalf("public Build failed: %v", err)
	}
	if res.PublishedCount != 1 || res.DraftCount != 0 || res.ExampleCount != 0 {
		t.Fatalf("unexpected build counts: %+v", res)
	}

	// Verify Snoopy marker kept, article asset copied, and drafts/examples excluded.
	for _, mustExist := range []string{
		".snoopy-output",
		"index.html",
		"blog/index.html",
		"blog/hello-world/index.html",
		"blog/hello-world/images/fig.svg",
		"404.html",
		"feed.xml",
		"sitemap.xml",
		"robots.txt",
		"build-sha.txt",
		"build-info.json",
	} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(mustExist))); err != nil {
			t.Errorf("expected output file %s: %v", mustExist, err)
		}
	}
	for _, mustNotExist := range []string{
		"blog/secret-draft",
		"blog/understanding-the-risc-v-pipeline",
	} {
		if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(mustNotExist))); !os.IsNotExist(err) {
			t.Errorf("public build leaked %s", mustNotExist)
		}
	}
}

func TestMultiArticleMathIsolationAndPreviewSubpathValidation(t *testing.T) {
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	repoRoot := filepath.Clean(filepath.Join(cwd, "..", ".."))
	snoopyBin := filepath.Join(repoRoot, ".tools", "bin", "snoopy")
	if _, err := os.Stat(snoopyBin); err != nil {
		t.Skipf("pinned snoopy binary not installed at %s", snoopyBin)
	}

	outDir := filepath.Join(t.TempDir(), "dist-dev")
	res, err := Build(BuildOptions{
		RepoRoot:        repoRoot,
		OutputDir:       outDir,
		SnoopyBin:       snoopyBin,
		CommitSHA:       "mathisolationtest",
		IncludeExamples: true,
		Validate:        false,
	})
	if err != nil {
		t.Fatalf("dev Build failed: %v", err)
	}
	if res.MathCount < 50 {
		t.Fatalf("expected many math expressions rendered, got %d", res.MathCount)
	}

	riscvHTML, err := os.ReadFile(filepath.Join(outDir, "blog", "understanding-the-risc-v-pipeline", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	quantumHTML, err := os.ReadFile(filepath.Join(outDir, "blog", "mathematical-notes-on-quantum-transport", "index.html"))
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(string(riscvHTML), `t_{\text{comb}}`) {
		t.Errorf("RISC-V article missing its own equation t_{\\text{comb}}")
	}
	if strings.Contains(string(riscvHTML), `C_B = L + (B-1)I`) {
		t.Errorf("RISC-V article was corrupted by Quantum Transport math placeholder collision")
	}
	if !strings.Contains(string(quantumHTML), `C_B = L + (B-1)I`) || !strings.Contains(string(quantumHTML), `\Gamma_L`) {
		t.Errorf("Quantum Transport article missing its own equations")
	}

	// Verify ValidateOutput catches root-relative links missing preview base path (/website/).
	badDir := t.TempDir()
	mustWrite := func(rel, content string) {
		p := filepath.Join(badDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	mustWrite("assets/css/site.css", "body{}")
	mustWrite("index.html", `<!DOCTYPE html><html><head><title>Home</title><meta name="robots" content="noindex, nofollow"><link rel="stylesheet" href="/assets/css/site.css"></head><body><main>Hi</main></body></html>`)
	mustWrite("blog/index.html", `<!DOCTYPE html><html><head><title>Blog</title><meta name="robots" content="noindex, nofollow"></head><body><main>Blog</main></body></html>`)
	mustWrite("404.html", `<!DOCTYPE html><html><head><title>404</title><meta name="robots" content="noindex, nofollow"></head><body><main>404</main></body></html>`)
	mustWrite("feed.xml", "<rss/>")
	mustWrite("sitemap.xml", "<urlset/>")
	mustWrite("robots.txt", "User-agent: *\nDisallow: /\n")
	mustWrite("build-sha.txt", "abc\n")

	err = ValidateOutput(badDir, ValidateOptions{
		StrictPublic: true,
		Preview:      true,
		BaseURL:      "https://kevalpattani.github.io/website",
	})
	if err == nil || !strings.Contains(err.Error(), "missing required base path") {
		t.Fatalf("expected missing preview base path error, got: %v", err)
	}
}
