package workflow

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/kevalpattani/website/internal/article"
)

// NewDraft scaffolds drafts/<slug>/index.md and drafts/<slug>/images/ with
// pre-filled YAML front matter. It never overwrites an existing draft or
// published article with the same slug.
func NewDraft(repoRoot, title string, now time.Time) (string, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return "", fmt.Errorf("article title is required")
	}

	slug := article.Slugify(title)
	if slug == "" {
		return "", fmt.Errorf("could not generate a valid slug from title %q", title)
	}
	if now.IsZero() {
		now = time.Now()
	}

	draftsDir := filepath.Join(repoRoot, "drafts")
	articlesDir := filepath.Join(repoRoot, "articles")

	// Check filesystem collisions in both drafts/ and articles/.
	collisionCandidates := []string{
		filepath.Join(draftsDir, slug),
		filepath.Join(draftsDir, slug+".md"),
		filepath.Join(articlesDir, slug),
		filepath.Join(articlesDir, slug+".md"),
	}
	for _, candidate := range collisionCandidates {
		if _, err := os.Stat(candidate); err == nil {
			return "", fmt.Errorf("refusing to overwrite existing content for slug %q at %s", slug, candidate)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("check existing path %s: %w", candidate, err)
		}
	}

	// Also guard against an existing article declaring the same slug in front matter.
	existing, err := article.Discover(article.DiscoverOptions{
		ArticlesDir:   articlesDir,
		DraftsDir:     draftsDir,
		IncludeDrafts: true,
		StrictPublic:  false,
	})
	if err == nil {
		for _, a := range existing {
			if a.Slug == slug {
				return "", fmt.Errorf("slug %q is already in use by %s", slug, a.SourcePath)
			}
		}
	}

	postDir := filepath.Join(draftsDir, slug)
	imagesDir := filepath.Join(postDir, "images")
	if err := os.MkdirAll(imagesDir, 0755); err != nil {
		return "", fmt.Errorf("create draft directory %s: %w", imagesDir, err)
	}

	dateStr := now.Format("2006-01-02")
	content := fmt.Sprintf(`---
title: %s
description: "Brief one-sentence summary of this article."
date: %s
slug: %s
tags:
  - notes
draft: true
math: false
font: serif
---

## Introduction

Start writing here. Place local figures in `+"`images/`"+` and reference them as `+"`![Diagram](images/diagram.svg)`"+`.
`, strconv.Quote(title), dateStr, slug)

	indexPath := filepath.Join(postDir, "index.md")
	f, err := os.OpenFile(indexPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return "", fmt.Errorf("create draft file %s: %w", indexPath, err)
	}
	_, writeErr := f.WriteString(content)
	closeErr := f.Close()
	if writeErr != nil {
		return "", fmt.Errorf("write draft file %s: %w", indexPath, writeErr)
	}
	if closeErr != nil {
		return "", fmt.Errorf("close draft file %s: %w", indexPath, closeErr)
	}

	return indexPath, nil
}

// PublishDraft moves a draft from drafts/<slug>/ (or drafts/<slug>.md) into
// articles/<slug>/, sets draft: false in front matter, and validates the
// resulting article via article.ParseFile. It never commits, pushes, or deploys.
func PublishDraft(repoRoot, slug string) (string, error) {
	slug = strings.TrimSpace(slug)
	if !article.IsValidSlug(slug) {
		return "", fmt.Errorf("invalid slug %q: expected lowercase ASCII [a-z0-9-]", slug)
	}

	draftsDir := filepath.Join(repoRoot, "drafts")
	articlesDir := filepath.Join(repoRoot, "articles")

	dirDraftIndex := filepath.Join(draftsDir, slug, "index.md")
	flatDraftFile := filepath.Join(draftsDir, slug+".md")

	var (
		srcFile     string
		srcDir      string
		isDirLayout bool
	)
	if info, err := os.Stat(dirDraftIndex); err == nil && !info.IsDir() {
		srcFile = dirDraftIndex
		srcDir = filepath.Join(draftsDir, slug)
		isDirLayout = true
	} else if info, err := os.Stat(flatDraftFile); err == nil && !info.IsDir() {
		srcFile = flatDraftFile
		isDirLayout = false
	} else {
		return "", fmt.Errorf("draft %q not found (looked for %s and %s)", slug, dirDraftIndex, flatDraftFile)
	}

	// Ensure no collision in articles/.
	destDir := filepath.Join(articlesDir, slug)
	destFlat := filepath.Join(articlesDir, slug+".md")
	for _, candidate := range []string{destDir, destFlat} {
		if _, err := os.Stat(candidate); err == nil {
			return "", fmt.Errorf("cannot publish %q: %s already exists", slug, candidate)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("check destination %s: %w", candidate, err)
		}
	}

	existingPub, err := article.Discover(article.DiscoverOptions{
		ArticlesDir:  articlesDir,
		StrictPublic: false,
	})
	if err == nil {
		for _, a := range existingPub {
			if a.Slug == slug {
				return "", fmt.Errorf("cannot publish %q: slug is already used by %s", slug, a.SourcePath)
			}
		}
	}

	rawBytes, err := os.ReadFile(srcFile)
	if err != nil {
		return "", fmt.Errorf("read draft %s: %w", srcFile, err)
	}
	updatedContent, err := setFrontMatterDraftFalse(string(rawBytes))
	if err != nil {
		return "", fmt.Errorf("update front matter in %s: %w", srcFile, err)
	}

	// Stage into articles/<slug>/, validate with article.ParseFile, and roll back
	// if validation fails so the original draft is never lost.
	if err := os.MkdirAll(destDir, 0755); err != nil {
		return "", fmt.Errorf("create destination directory %s: %w", destDir, err)
	}
	rollback := true
	defer func() {
		if rollback {
			_ = os.RemoveAll(destDir)
		}
	}()

	if isDirLayout {
		if err := copyDirContents(srcDir, destDir); err != nil {
			return "", fmt.Errorf("copy draft assets from %s to %s: %w", srcDir, destDir, err)
		}
	} else {
		// Copy optional sibling assets directory drafts/<slug>/images if present.
		flatImages := filepath.Join(draftsDir, slug, "images")
		if info, err := os.Stat(flatImages); err == nil && info.IsDir() {
			if err := copyDirContents(flatImages, filepath.Join(destDir, "images")); err != nil {
				return "", fmt.Errorf("copy draft images from %s: %w", flatImages, err)
			}
		}
	}

	destIndex := filepath.Join(destDir, "index.md")
	if err := os.WriteFile(destIndex, []byte(updatedContent), 0644); err != nil {
		return "", fmt.Errorf("write published article %s: %w", destIndex, err)
	}

	// Validate resulting article via article.ParseFile.
	art, err := article.ParseFile(destIndex, "serif", false)
	if err != nil {
		return "", fmt.Errorf("validation failed for published article %s: %w", destIndex, err)
	}
	if art.Draft {
		return "", fmt.Errorf("validation failed: published article %s still has draft: true", destIndex)
	}
	for _, existing := range existingPub {
		if existing.Slug == art.Slug {
			return "", fmt.Errorf("cannot publish %q: front matter slug %q is already used by %s", slug, art.Slug, existing.SourcePath)
		}
	}

	// Validation succeeded: commit by keeping destDir and removing original draft.
	rollback = false
	if isDirLayout {
		if err := os.RemoveAll(srcDir); err != nil {
			return destIndex, fmt.Errorf("published to %s, but failed to remove original draft %s: %w", destIndex, srcDir, err)
		}
	} else {
		if err := os.Remove(srcFile); err != nil {
			return destIndex, fmt.Errorf("published to %s, but failed to remove original draft %s: %w", destIndex, srcFile, err)
		}
		flatImages := filepath.Join(draftsDir, slug, "images")
		if info, err := os.Stat(flatImages); err == nil && info.IsDir() {
			_ = os.RemoveAll(filepath.Join(draftsDir, slug))
		}
	}

	return destIndex, nil
}

func setFrontMatterDraftFalse(raw string) (string, error) {
	hadBOM := strings.HasPrefix(raw, "\xef\xbb\xbf")
	content := strings.TrimPrefix(raw, "\xef\xbb\xbf")
	content = strings.ReplaceAll(content, "\r\n", "\n")

	if !strings.HasPrefix(content, "---\n") {
		return "", fmt.Errorf("missing YAML front matter opening delimiter '---'")
	}
	rest := content[len("---\n"):]
	lines := strings.Split(rest, "\n")

	endIdx := -1
	for i, line := range lines {
		if strings.TrimSpace(line) == "---" {
			endIdx = i
			break
		}
	}
	if endIdx == -1 {
		return "", fmt.Errorf("missing YAML front matter closing delimiter '---'")
	}

	fmLines := append([]string(nil), lines[:endIdx]...)
	replaced := false
	for i, line := range fmLines {
		trimmed := strings.TrimSpace(line)
		// Match top-level "draft:" key (not indented).
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") &&
			(strings.HasPrefix(trimmed, "draft:") || trimmed == "draft:") {
			fmLines[i] = "draft: false"
			replaced = true
		}
	}
	if !replaced {
		fmLines = append(fmLines, "draft: false")
	}

	var b strings.Builder
	if hadBOM {
		b.WriteString("\xef\xbb\xbf")
	}
	b.WriteString("---\n")
	b.WriteString(strings.Join(fmLines, "\n"))
	b.WriteString("\n")
	b.WriteString(strings.Join(lines[endIdx:], "\n"))
	return b.String(), nil
}

func copyDirContents(src, dst string) error {
	return filepath.WalkDir(src, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlinks are not supported in drafts: %s", path)
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, info.Mode().Perm())
	})
}
