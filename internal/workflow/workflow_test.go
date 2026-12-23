package workflow

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kevalpattani/website/internal/article"
)

func TestNewDraftAndCollisionProtection(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 4, 12, 9, 30, 0, 0, time.Local)

	path, err := NewDraft(root, "RTL Timing Closure: Notes & Tips", now)
	if err != nil {
		t.Fatalf("NewDraft failed: %v", err)
	}

	wantPath := filepath.Join(root, "drafts", "rtl-timing-closure-notes-tips", "index.md")
	if path != wantPath {
		t.Fatalf("got path %q, want %q", path, wantPath)
	}

	imagesDir := filepath.Join(root, "drafts", "rtl-timing-closure-notes-tips", "images")
	if info, err := os.Stat(imagesDir); err != nil || !info.IsDir() {
		t.Fatalf("expected images dir %s to exist", imagesDir)
	}

	art, err := article.ParseFile(path, "serif", false)
	if err != nil {
		t.Fatalf("generated draft failed ParseFile: %v", err)
	}
	if art.Title != "RTL Timing Closure: Notes & Tips" {
		t.Errorf("unexpected title: %q", art.Title)
	}
	if art.DateStr != "2026-04-12" {
		t.Errorf("unexpected date: %q", art.DateStr)
	}
	if !art.Draft || art.Math || art.Font != "serif" {
		t.Errorf("unexpected flags: draft=%v math=%v font=%q", art.Draft, art.Math, art.Font)
	}

	// Second call with same title MUST refuse to overwrite.
	if _, err := NewDraft(root, "RTL Timing Closure: Notes & Tips", now); err == nil {
		t.Fatal("expected collision error for existing draft, got nil")
	}

	// Collision with already-published article must also fail.
	pubDir := filepath.Join(root, "articles", "existing-post")
	if err := os.MkdirAll(pubDir, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := NewDraft(root, "Existing Post", now); err == nil {
		t.Fatal("expected collision error for existing published article, got nil")
	}
}

func TestPublishDraftDirectoryAndAssets(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 4, 12, 0, 0, 0, 0, time.UTC)

	draftPath, err := NewDraft(root, "FPGA Synthesis Notes", now)
	if err != nil {
		t.Fatal(err)
	}

	// Add an image asset inside the draft.
	imgPath := filepath.Join(filepath.Dir(draftPath), "images", "arch.svg")
	if err := os.WriteFile(imgPath, []byte("<svg></svg>"), 0644); err != nil {
		t.Fatal(err)
	}

	pubPath, err := PublishDraft(root, "fpga-synthesis-notes")
	if err != nil {
		t.Fatalf("PublishDraft failed: %v", err)
	}

	wantPub := filepath.Join(root, "articles", "fpga-synthesis-notes", "index.md")
	if pubPath != wantPub {
		t.Fatalf("got %q, want %q", pubPath, wantPub)
	}

	// Original draft should be gone.
	if _, err := os.Stat(filepath.Dir(draftPath)); !os.IsNotExist(err) {
		t.Fatalf("expected original draft dir to be removed, stat err=%v", err)
	}

	// Asset should be moved alongside the published article.
	movedImg := filepath.Join(root, "articles", "fpga-synthesis-notes", "images", "arch.svg")
	if data, err := os.ReadFile(movedImg); err != nil || string(data) != "<svg></svg>" {
		t.Fatalf("expected moved image asset at %s, err=%v data=%q", movedImg, err, string(data))
	}

	// Resulting article must parse cleanly with draft: false.
	art, err := article.ParseFile(pubPath, "serif", false)
	if err != nil {
		t.Fatalf("ParseFile on published article failed: %v", err)
	}
	if art.Draft {
		t.Fatal("expected published article to have draft=false")
	}
}

func TestPublishDraftFlatFileAndRollbackOnInvalid(t *testing.T) {
	root := t.TempDir()
	draftsDir := filepath.Join(root, "drafts")
	if err := os.MkdirAll(draftsDir, 0755); err != nil {
		t.Fatal(err)
	}

	// Flat draft file.
	flat := filepath.Join(draftsDir, "flat-note.md")
	validMD := "---\ntitle: Flat Note\ndescription: A flat draft.\ndate: 2026-04-01\ndraft: true\n---\nHello world.\n"
	if err := os.WriteFile(flat, []byte(validMD), 0644); err != nil {
		t.Fatal(err)
	}
	pubPath, err := PublishDraft(root, "flat-note")
	if err != nil {
		t.Fatalf("PublishDraft(flat-note) failed: %v", err)
	}
	if _, err := os.Stat(flat); !os.IsNotExist(err) {
		t.Fatalf("expected flat draft to be removed")
	}
	art, err := article.ParseFile(pubPath, "serif", false)
	if err != nil || art.Draft {
		t.Fatalf("unexpected published flat article: art=%+v err=%v", art, err)
	}

	// Invalid draft (missing description) must fail validation and roll back cleanly!
	badDraft := filepath.Join(draftsDir, "broken-draft", "index.md")
	if err := os.MkdirAll(filepath.Dir(badDraft), 0755); err != nil {
		t.Fatal(err)
	}
	badMD := "---\ntitle: Broken\ndate: 2026-04-01\ndraft: true\n---\nOops\n"
	if err := os.WriteFile(badDraft, []byte(badMD), 0644); err != nil {
		t.Fatal(err)
	}

	_, err = PublishDraft(root, "broken-draft")
	if err == nil || !strings.Contains(err.Error(), "description") {
		t.Fatalf("expected validation error about missing description, got %v", err)
	}
	// Original draft must still exist and articles/broken-draft must NOT exist.
	if _, err := os.Stat(badDraft); err != nil {
		t.Fatalf("expected original draft to remain intact on rollback: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "articles", "broken-draft")); !os.IsNotExist(err) {
		t.Fatalf("expected rolled-back articles/broken-draft to not exist")
	}
}

func TestPublishDraftCollisionRejected(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 4, 12, 0, 0, 0, 0, time.UTC)

	if _, err := NewDraft(root, "Duplicate Test", now); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "articles", "duplicate-test"), 0755); err != nil {
		t.Fatal(err)
	}

	if _, err := PublishDraft(root, "duplicate-test"); err == nil {
		t.Fatal("expected collision error when publishing over existing article")
	}
}

func TestPublishDraftWithoutExplicitDraftField(t *testing.T) {
	root := t.TempDir()
	draftPath := filepath.Join(root, "drafts", "no-draft-key", "index.md")
	if err := os.MkdirAll(filepath.Dir(draftPath), 0755); err != nil {
		t.Fatal(err)
	}
	raw := "---\ntitle: No Draft Key\ndescription: Draft omitting explicit draft field.\ndate: 2026-04-15\n---\n\nBody text.\n"
	if err := os.WriteFile(draftPath, []byte(raw), 0644); err != nil {
		t.Fatal(err)
	}

	pubPath, err := PublishDraft(root, "no-draft-key")
	if err != nil {
		t.Fatalf("PublishDraft without explicit draft field failed: %v", err)
	}
	art, err := article.ParseFile(pubPath, "serif", false)
	if err != nil {
		t.Fatalf("ParseFile on published article failed: %v", err)
	}
	if art.Draft {
		t.Fatalf("expected Draft=false, got true")
	}
	if !strings.Contains(art.Body, "Body text.") {
		t.Fatalf("expected body preserved, got %q", art.Body)
	}
}
