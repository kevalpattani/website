package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	defaultRecentPostsCount = 5
	placeholderValue        = "[TO BE PROVIDED]"
)

// IsValidFont reports whether font is one of the supported typography options.
func IsValidFont(font string) bool {
	switch font {
	case "serif", "sans", "mono":
		return true
	default:
		return false
	}
}

// Load reads and validates a site.yaml configuration file.
func Load(path string) (*SiteConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read site config %s: %w", path, err)
	}
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("site config %s is empty", path)
	}

	var cfg SiteConfig
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse site config %s: %w", path, err)
	}
	if err := dec.Decode(new(any)); !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("site config %s must contain a single YAML document", path)
	}

	cfg.Site.Title = strings.TrimSpace(cfg.Site.Title)
	cfg.Site.Tagline = strings.TrimSpace(cfg.Site.Tagline)
	cfg.Site.Language = strings.TrimSpace(cfg.Site.Language)
	cfg.Site.ProductionURL = strings.TrimRight(strings.TrimSpace(cfg.Site.ProductionURL), "/")
	cfg.Site.PreviewURL = strings.TrimRight(strings.TrimSpace(cfg.Site.PreviewURL), "/")
	cfg.Author.Name = strings.TrimSpace(cfg.Author.Name)
	cfg.Author.Greeting = strings.TrimSpace(cfg.Author.Greeting)
	cfg.Typography.DefaultFont = strings.ToLower(strings.TrimSpace(cfg.Typography.DefaultFont))

	if cfg.Site.Title == "" {
		return nil, fmt.Errorf("site config %s: site.title is required", path)
	}
	if cfg.Site.Language == "" {
		return nil, fmt.Errorf("site config %s: site.language is required", path)
	}
	if cfg.Author.Name == "" {
		return nil, fmt.Errorf("site config %s: author.name is required", path)
	}
	if !IsValidFont(cfg.Typography.DefaultFont) {
		return nil, fmt.Errorf("site config %s: typography.default_font must be one of serif, sans, mono (got %q)", path, cfg.Typography.DefaultFont)
	}
	if cfg.Typography.RecentPostsCount <= 0 {
		cfg.Typography.RecentPostsCount = defaultRecentPostsCount
	}

	if cfg.Site.ProductionURL != "" {
		if err := validateBaseURL(cfg.Site.ProductionURL); err != nil {
			return nil, fmt.Errorf("site config %s: site.production_url: %w", path, err)
		}
	}
	if cfg.Site.PreviewURL != "" {
		if err := validateBaseURL(cfg.Site.PreviewURL); err != nil {
			return nil, fmt.Errorf("site config %s: site.preview_url: %w", path, err)
		}
	}

	return &cfg, nil
}

// snoopySiteConfig matches upstream Snoopy's strict 5-field JSON schema.
// Snoopy uses json.Decoder.DisallowUnknownFields(), so no extra fields may be added.
type snoopySiteConfig struct {
	Title       string `json:"title"`
	Description string `json:"description"`
	Author      string `json:"author"`
	Language    string `json:"language"`
	BaseURL     string `json:"base_url"`
}

// WriteSnoopyConfig writes Snoopy's strict 5-field snoopy.json configuration file.
func (c *SiteConfig) WriteSnoopyConfig(path, baseURL string) error {
	if c == nil {
		return fmt.Errorf("site config is nil")
	}
	cleanBase := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if cleanBase != "" {
		if err := validateBaseURL(cleanBase); err != nil {
			return fmt.Errorf("invalid base_url %q: %w", baseURL, err)
		}
	}

	payload := snoopySiteConfig{
		Title:       c.Site.Title,
		Description: c.Site.Tagline,
		Author:      c.Author.Name,
		Language:    c.Site.Language,
		BaseURL:     cleanBase,
	}

	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal snoopy config: %w", err)
	}
	raw = append(raw, '\n')

	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create snoopy config dir: %w", err)
	}
	if err := os.WriteFile(path, raw, 0644); err != nil {
		return fmt.Errorf("write snoopy config %s: %w", path, err)
	}
	return nil
}

// ActiveSocialLinks returns only configured social links, omitting empty values
// and "[TO BE PROVIDED]" placeholders (case-insensitive).
func (c *SiteConfig) ActiveSocialLinks() []SocialLink {
	if c == nil {
		return nil
	}
	var links []SocialLink
	if gh, ok := providedValue(c.Social.GitHub); ok {
		links = append(links, SocialLink{
			Label: "GitHub",
			Href:  gh,
			Kind:  "github",
		})
	}
	if li, ok := providedValue(c.Social.LinkedIn); ok {
		links = append(links, SocialLink{
			Label: "LinkedIn",
			Href:  li,
			Kind:  "linkedin",
		})
	}
	if ig, ok := providedValue(c.Social.Instagram); ok {
		links = append(links, SocialLink{
			Label: "Instagram",
			Href:  ig,
			Kind:  "instagram",
		})
	}
	if em, ok := providedValue(c.Social.Email); ok {
		href := em
		if !strings.HasPrefix(strings.ToLower(href), "mailto:") {
			href = "mailto:" + href
		}
		links = append(links, SocialLink{
			Label: "Email",
			Href:  href,
			Kind:  "email",
		})
	}
	if res, ok := providedValue(c.Social.Resume); ok {
		links = append(links, SocialLink{
			Label: "Resume",
			Href:  res,
			Kind:  "resume",
		})
	}
	return links
}

func providedValue(s string) (string, bool) {
	v := strings.TrimSpace(s)
	if v == "" || strings.EqualFold(v, placeholderValue) {
		return "", false
	}
	return v, true
}

func validateBaseURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("must be an http(s) URL without credentials, query, or fragment")
	}
	return nil
}
