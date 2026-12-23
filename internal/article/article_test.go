package article

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSlugify(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"Understanding the RISC-V Pipeline!", "understanding-the-risc-v-pipeline"},
		{"Keval's Hardware & FPGA Notes", "kevals-hardware-fpga-notes"},
		{"  Hello,   World!  ", "hello-world"},
		{"C++ / SystemVerilog 101", "c-systemverilog-101"},
		{"---already-clean---", "already-clean"},
		{"!!!", ""},
	}
	for _, tc := range cases {
		if got := Slugify(tc.in); got != tc.want {
			t.Errorf("Slugify(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestParseFileValidAndDefaults(t *testing.T) {
	dir := t.TempDir()
	postDir := filepath.Join(dir, "my-post")
	imgDir := filepath.Join(postDir, "images")
	if err := os.MkdirAll(imgDir, 0755); err != nil {
		t.Fatal(err)
	}

	words := strings.Repeat("pipeline ", 440) // 440 words -> 2 min read
	md := "---\n" +
		"title: \"Understanding RISC-V\"\n" +
		"description: \"A practical overview of pipelining.\"\n" +
		"date: 2026-03-15\n" +
		"updated: \"2026-03-20\"\n" +
		"tags:\n  - RISC-V\n  - Hardware\n  - risc-v\n" +
		"math: true\n" +
		"toc: false\n" +
		"---\n\n" +
		"## Overview\n\n" + words + "\n"

	postPath := filepath.Join(postDir, "index.md")
	if err := os.WriteFile(postPath, []byte(md), 0644); err != nil {
		t.Fatal(err)
	}

	art, err := ParseFile(postPath, "sans", false)
	if err != nil {
		t.Fatalf("ParseFile failed: %v", err)
	}

	if art.Title != "Understanding RISC-V" {
		t.Errorf("unexpected title: %q", art.Title)
	}
	if art.Slug != "understanding-risc-v" {
		t.Errorf("unexpected default slug: %q", art.Slug)
	}
	if art.DateStr != "2026-03-15" || art.Date.Year() != 2026 || art.Date.Month() != 3 || art.Date.Day() != 15 {
		t.Errorf("unexpected date: %q / %v", art.DateStr, art.Date)
	}
	if art.UpdatedStr != "2026-03-20" || art.Updated.Day() != 20 {
		t.Errorf("unexpected updated date: %q / %v", art.UpdatedStr, art.Updated)
	}
	if art.Font != "sans" {
		t.Errorf("expected defaultFont sans, got %q", art.Font)
	}
	if !art.Math {
		t.Errorf("expected math=true")
	}
	if art.TOC == nil || *art.TOC != false {
		t.Errorf("expected toc=false, got %v", art.TOC)
	}
	if len(art.Tags) != 2 || art.Tags[0] != "RISC-V" || art.Tags[1] != "Hardware" {
		t.Errorf("unexpected deduplicated tags: %v", art.Tags)
	}
	if art.AssetsDir != imgDir {
		t.Errorf("expected AssetsDir=%q, got %q", imgDir, art.AssetsDir)
	}
	if art.ReadingTime != 2 {
		t.Errorf("expected ReadingTime=2 for ~442 words, got %d (words=%d)", art.ReadingTime, art.WordCount)
	}
}

func TestParseFileErrors(t *testing.T) {
	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{
			name:    "missing front matter",
			content: "# No front matter\nHello",
			wantErr: "opening delimiter",
		},
		{
			name:    "unclosed front matter",
			content: "---\ntitle: A\n",
			wantErr: "closing delimiter",
		},
		{
			name:    "unknown field",
			content: "---\ntitle: A\ndescription: B\ndate: 2026-01-01\nauthor_typo: me\n---\nBody",
			wantErr: "author_typo",
		},
		{
			name:    "missing title",
			content: "---\ndescription: B\ndate: 2026-01-01\n---\nBody",
			wantErr: "title",
		},
		{
			name:    "missing description",
			content: "---\ntitle: A\ndate: 2026-01-01\n---\nBody",
			wantErr: "description",
		},
		{
			name:    "missing date",
			content: "---\ntitle: A\ndescription: B\n---\nBody",
			wantErr: "date",
		},
		{
			name:    "invalid date format",
			content: "---\ntitle: A\ndescription: B\ndate: 15-03-2026\n---\nBody",
			wantErr: "YYYY-MM-DD",
		},
		{
			name:    "timestamp with time component rejected",
			content: "---\ntitle: A\ndescription: B\ndate: 2026-03-15T10:00:00Z\n---\nBody",
			wantErr: "YYYY-MM-DD",
		},
		{
			name:    "invalid font",
			content: "---\ntitle: A\ndescription: B\ndate: 2026-03-15\nfont: papyrus\n---\nBody",
			wantErr: "font",
		},
		{
			name:    "invalid explicit slug",
			content: "---\ntitle: A\ndescription: B\ndate: 2026-03-15\nslug: Bad/Slug\n---\nBody",
			wantErr: "slug",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "test.md")
			if err := os.WriteFile(p, []byte(tc.content), 0644); err != nil {
				t.Fatal(err)
			}
			_, err := ParseFile(p, "serif", false)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestDiscoverLayoutsSortingAndPrevNext(t *testing.T) {
	root := t.TempDir()
	articlesDir := filepath.Join(root, "articles")
	draftsDir := filepath.Join(root, "drafts")
	examplesDir := filepath.Join(root, "examples")

	writeMD := func(path, title, date, extra string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		content := "---\ntitle: \"" + title + "\"\ndescription: \"Desc\"\ndate: " + date + "\n" + extra + "---\nBody text.\n"
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}

	// Flat file layout + folder layout + tie-breaking on same date.
	writeMD(filepath.Join(articlesDir, "beta.md"), "Beta Post", "2026-03-10", "slug: beta\n")
	writeMD(filepath.Join(articlesDir, "alpha", "index.md"), "Alpha Post", "2026-03-10", "slug: alpha\n")
	writeMD(filepath.Join(articlesDir, "newest", "index.md"), "Newest Post", "2026-04-01", "slug: newest\n")
	writeMD(filepath.Join(draftsDir, "wip", "index.md"), "WIP Draft", "2026-05-01", "slug: wip\ndraft: true\n")
	writeMD(filepath.Join(examplesDir, "demo", "index.md"), "Demo Example", "2026-01-01", "slug: demo\n")

	// Public discovery excludes drafts and examples.
	pub, err := Discover(DiscoverOptions{
		ArticlesDir:  articlesDir,
		DraftsDir:    draftsDir,
		ExamplesDir:  examplesDir,
		DefaultFont:  "serif",
		StrictPublic: true,
	})
	if err != nil {
		t.Fatalf("public Discover failed: %v", err)
	}
	if len(pub) != 3 {
		t.Fatalf("expected 3 public articles, got %d", len(pub))
	}
	wantOrder := []string{"newest", "alpha", "beta"}
	for i, slug := range wantOrder {
		if pub[i].Slug != slug {
			t.Fatalf("position %d: got %q, want %q", i, pub[i].Slug, slug)
		}
	}

	// Verify Prev (older = i+1) and Next (newer = i-1).
	if pub[0].Next != nil || pub[0].Prev != pub[1] {
		t.Fatalf("unexpected links for newest: next=%v prev=%v", pub[0].Next, pub[0].Prev)
	}
	if pub[1].Next != pub[0] || pub[1].Prev != pub[2] {
		t.Fatalf("unexpected links for alpha: next=%v prev=%v", pub[1].Next, pub[1].Prev)
	}
	if pub[2].Next != pub[1] || pub[2].Prev != nil {
		t.Fatalf("unexpected links for beta: next=%v prev=%v", pub[2].Next, pub[2].Prev)
	}

	// Dev discovery includes drafts and examples.
	dev, err := Discover(DiscoverOptions{
		ArticlesDir:     articlesDir,
		DraftsDir:       draftsDir,
		ExamplesDir:     examplesDir,
		DefaultFont:     "serif",
		IncludeDrafts:   true,
		IncludeExamples: true,
		StrictPublic:    false,
	})
	if err != nil {
		t.Fatalf("dev Discover failed: %v", err)
	}
	if len(dev) != 5 {
		t.Fatalf("expected 5 dev articles, got %d", len(dev))
	}
	if dev[0].Slug != "wip" || !dev[0].Draft {
		t.Fatalf("expected newest dev item to be draft wip, got %+v", dev[0])
	}
	if dev[4].Slug != "demo" || !dev[4].IsExample {
		t.Fatalf("expected oldest dev item to be example demo, got %+v", dev[4])
	}
}

func TestDiscoverStrictPublicRejectsDraftInArticles(t *testing.T) {
	root := t.TempDir()
	articlesDir := filepath.Join(root, "articles")
	if err := os.MkdirAll(articlesDir, 0755); err != nil {
		t.Fatal(err)
	}
	content := "---\ntitle: Oops\ndescription: Accidental draft\ndate: 2026-03-01\ndraft: true\n---\nSecret\n"
	if err := os.WriteFile(filepath.Join(articlesDir, "oops.md"), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := Discover(DiscoverOptions{
		ArticlesDir:  articlesDir,
		StrictPublic: true,
	})
	if err == nil || !strings.Contains(err.Error(), "draft article") {
		t.Fatalf("expected StrictPublic error for draft inside articles/, got %v", err)
	}
}

func TestDiscoverDuplicateSlugError(t *testing.T) {
	root := t.TempDir()
	articlesDir := filepath.Join(root, "articles")
	if err := os.MkdirAll(filepath.Join(articlesDir, "post-b"), 0755); err != nil {
		t.Fatal(err)
	}
	md := "---\ntitle: Post\ndescription: Desc\ndate: 2026-03-01\nslug: same-slug\n---\nBody\n"
	p1 := filepath.Join(articlesDir, "post-a.md")
	p2 := filepath.Join(articlesDir, "post-b", "index.md")
	if err := os.WriteFile(p1, []byte(md), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte(md), 0644); err != nil {
		t.Fatal(err)
	}

	_, err := Discover(DiscoverOptions{ArticlesDir: articlesDir, StrictPublic: true})
	if err == nil {
		t.Fatal("expected duplicate slug error, got nil")
	}
	if !strings.Contains(err.Error(), "same-slug") || !strings.Contains(err.Error(), p1) || !strings.Contains(err.Error(), p2) {
		t.Fatalf("expected error naming slug and both source files, got: %v", err)
	}
}
