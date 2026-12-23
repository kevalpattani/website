package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadRepoSiteYAML(t *testing.T) {
	cfg, err := Load(filepath.Join("..", "..", "site.yaml"))
	if err != nil {
		t.Fatalf("Load(site.yaml) failed: %v", err)
	}
	if cfg.Site.Title != "Keval Pattani" {
		t.Fatalf("unexpected title: %q", cfg.Site.Title)
	}
	if cfg.Site.Language != "en" {
		t.Fatalf("unexpected language: %q", cfg.Site.Language)
	}
	if cfg.Author.Name != "Keval Pattani" {
		t.Fatalf("unexpected author name: %q", cfg.Author.Name)
	}
	if cfg.Typography.DefaultFont != "serif" {
		t.Fatalf("unexpected default font: %q", cfg.Typography.DefaultFont)
	}
	if cfg.Typography.RecentPostsCount != 5 {
		t.Fatalf("unexpected recent_posts_count: %d", cfg.Typography.RecentPostsCount)
	}

	links := cfg.ActiveSocialLinks()
	if len(links) != 5 {
		t.Fatalf("expected 5 active social links in repo site.yaml, got %+v", links)
	}
	wantKinds := []string{"github", "linkedin", "instagram", "email", "resume"}
	for i, k := range wantKinds {
		if links[i].Kind != k {
			t.Fatalf("link[%d]: expected kind %q, got %+v", i, k, links[i])
		}
	}
	if links[0].Href != "https://github.com/kevalpattani" {
		t.Fatalf("unexpected github href: %q", links[0].Href)
	}
	if links[1].Href != "https://linkedin.com/in/keval-p-742164338" {
		t.Fatalf("unexpected linkedin href: %q", links[1].Href)
	}
	if links[2].Href != "https://instagram.com/keval_p1" {
		t.Fatalf("unexpected instagram href: %q", links[2].Href)
	}
	if links[3].Href != "mailto:kevalpattani123@gmail.com" {
		t.Fatalf("unexpected email href: %q", links[3].Href)
	}
	if links[4].Href != "https://kvlp.in/resume" {
		t.Fatalf("unexpected resume href: %q", links[4].Href)
	}
}

func TestLoadDefaultsAndValidation(t *testing.T) {
	t.Run("default recent_posts_count", func(t *testing.T) {
		dir := t.TempDir()
		p := filepath.Join(dir, "site.yaml")
		content := `
site:
  title: "Test Site"
  language: "en"
author:
  name: "Tester"
typography:
  default_font: "mono"
`
		if err := os.WriteFile(p, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(p)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if cfg.Typography.RecentPostsCount != 5 {
			t.Fatalf("expected default recent_posts_count=5, got %d", cfg.Typography.RecentPostsCount)
		}
	})

	cases := []struct {
		name    string
		yaml    string
		wantErr string
	}{
		{
			name:    "empty file",
			yaml:    "   \n",
			wantErr: "empty",
		},
		{
			name: "missing title",
			yaml: `
site:
  language: "en"
author:
  name: "A"
typography:
  default_font: "serif"
`,
			wantErr: "site.title",
		},
		{
			name: "missing language",
			yaml: `
site:
  title: "T"
author:
  name: "A"
typography:
  default_font: "serif"
`,
			wantErr: "site.language",
		},
		{
			name: "missing author",
			yaml: `
site:
  title: "T"
  language: "en"
typography:
  default_font: "serif"
`,
			wantErr: "author.name",
		},
		{
			name: "invalid font",
			yaml: `
site:
  title: "T"
  language: "en"
author:
  name: "A"
typography:
  default_font: "comic-sans"
`,
			wantErr: "default_font",
		},
		{
			name: "unknown field",
			yaml: `
site:
  title: "T"
  language: "en"
  bogus: true
author:
  name: "A"
typography:
  default_font: "sans"
`,
			wantErr: "bogus",
		},
		{
			name: "invalid production_url",
			yaml: `
site:
  title: "T"
  language: "en"
  production_url: "ftp://example.com"
author:
  name: "A"
typography:
  default_font: "sans"
`,
			wantErr: "production_url",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "site.yaml")
			if err := os.WriteFile(p, []byte(tc.yaml), 0644); err != nil {
				t.Fatal(err)
			}
			_, err := Load(p)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
			}
		})
	}
}

func TestWriteSnoopyConfigStrictSchema(t *testing.T) {
	cfg := &SiteConfig{
		Site: SiteMeta{
			Title:    "Keval Pattani",
			Tagline:  "Personal notes",
			Language: "en",
		},
		Author: AuthorInfo{Name: "Keval Pattani"},
	}
	out := filepath.Join(t.TempDir(), "nested", "snoopy.json")
	if err := cfg.WriteSnoopyConfig(out, "https://kvlp.in/"); err != nil {
		t.Fatalf("WriteSnoopyConfig failed: %v", err)
	}

	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}

	// Verify strict 5-field JSON compatible with Snoopy's DisallowUnknownFields.
	var strict snoopySiteConfig
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&strict); err != nil {
		t.Fatalf("strict Snoopy decode failed: %v", err)
	}
	if strict.BaseURL != "https://kvlp.in" {
		t.Fatalf("expected trimmed base_url, got %q", strict.BaseURL)
	}
	if strict.Description != "Personal notes" || strict.Author != "Keval Pattani" {
		t.Fatalf("unexpected snoopy config: %+v", strict)
	}

	// Verify exact key count is 5.
	var rawMap map[string]any
	if err := json.Unmarshal(data, &rawMap); err != nil {
		t.Fatal(err)
	}
	if len(rawMap) != 5 {
		t.Fatalf("expected exactly 5 keys in snoopy.json, got %d: %v", len(rawMap), rawMap)
	}

	// Invalid baseURL must fail.
	if err := cfg.WriteSnoopyConfig(out, "https://kvlp.in/?q=1"); err == nil {
		t.Fatal("expected error for base_url with query string")
	}
}

func TestActiveSocialLinks(t *testing.T) {
	cfg := &SiteConfig{
		Social: SocialLinks{
			GitHub:   "  https://github.com/kevalpattani  ",
			LinkedIn: " [to be provided] ",
			Email:    "hello@kvlp.in",
		},
	}
	links := cfg.ActiveSocialLinks()
	if len(links) != 2 {
		t.Fatalf("expected 2 links, got %+v", links)
	}
	if links[0].Kind != "github" || links[0].Href != "https://github.com/kevalpattani" {
		t.Fatalf("unexpected github link: %+v", links[0])
	}
	if links[1].Kind != "email" || links[1].Href != "mailto:hello@kvlp.in" {
		t.Fatalf("unexpected email link: %+v", links[1])
	}

	// Already prefixed with mailto: should not double-prefix.
	cfg.Social.Email = "MAILTO:hello@kvlp.in"
	cfg.Social.LinkedIn = "https://linkedin.com/in/keval"
	cfg.Social.GitHub = ""
	links = cfg.ActiveSocialLinks()
	if len(links) != 2 {
		t.Fatalf("expected 2 links, got %+v", links)
	}
	if links[0].Kind != "linkedin" {
		t.Fatalf("expected linkedin first, got %+v", links[0])
	}
	if links[1].Href != "MAILTO:hello@kvlp.in" {
		t.Fatalf("should not double prefix mailto:, got %q", links[1].Href)
	}
}
