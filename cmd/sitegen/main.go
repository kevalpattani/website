package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kevalpattani/website/internal/article"
	"github.com/kevalpattani/website/internal/builder"
	"github.com/kevalpattani/website/internal/workflow"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return fmt.Errorf("missing subcommand")
	}

	cmd, rest := args[0], args[1:]
	switch cmd {
	case "help", "-h", "--help":
		printUsage()
		return nil
	case "build":
		return runBuild(rest)
	case "new":
		return runNew(rest)
	case "publish":
		return runPublish(rest)
	case "dev":
		return runDev(rest)
	case "validate":
		return runValidate(rest)
	default:
		printUsage()
		return fmt.Errorf("unknown subcommand %q", cmd)
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `Usage: sitegen <command> [flags]

Commands:
  build      Build the static site using pinned Snoopy + post-processing
  new        Scaffold a new draft article under drafts/<slug>/
  publish    Move a draft from drafts/ to articles/ and validate it
  dev        Run local dev server with live polling rebuilds
  validate   Validate generated static site output

Run "sitegen <command> -h" for command-specific flags.`)
}

func runBuild(args []string) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	root := fs.String("root", ".", "repository root directory")
	output := fs.String("output", "dist", "output directory (relative to root or absolute)")
	baseURL := fs.String("base-url", "", "override canonical base URL")
	preview := fs.Bool("preview", false, "build preview site (uses preview_url and adds noindex)")
	includeDrafts := fs.Bool("include-drafts", false, "include draft articles (dev only)")
	includeExamples := fs.Bool("include-examples", false, "include development example articles (dev only)")
	commit := fs.String("commit", "", "commit SHA to record in build metadata (defaults to git HEAD)")
	snoopy := fs.String("snoopy", filepath.Join(".tools", "bin", "snoopy"), "path to pinned Snoopy binary")
	validate := fs.Bool("validate", true, "validate generated output after build")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional argument %q", fs.Arg(0))
	}

	res, err := builder.Build(builder.BuildOptions{
		RepoRoot:        *root,
		OutputDir:       *output,
		BaseURL:         *baseURL,
		Preview:         *preview,
		IncludeDrafts:   *includeDrafts,
		IncludeExamples: *includeExamples,
		CommitSHA:       *commit,
		SnoopyBin:       *snoopy,
		Validate:        *validate,
	})
	if err != nil {
		return err
	}

	mode := "production"
	if *preview {
		mode = "preview"
	} else if *includeDrafts || *includeExamples {
		mode = "dev"
	}
	fmt.Printf("Built %s site in %s (%s)\n", mode, res.OutputDir, res.Duration.Round(time.Millisecond))
	fmt.Printf("  Base URL:  %s\n", res.BaseURL)
	fmt.Printf("  Articles:  %d total (%d published, %d drafts, %d examples)\n",
		res.ArticleCount, res.PublishedCount, res.DraftCount, res.ExampleCount)
	if res.MathCount > 0 {
		fmt.Printf("  Math:      %d expressions rendered at build time\n", res.MathCount)
	}
	return nil
}

func runNew(args []string) error {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	root := fs.String("root", ".", "repository root directory")
	title := fs.String("title", "", "article title")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	t := strings.TrimSpace(*title)
	if t == "" && fs.NArg() > 0 {
		t = strings.TrimSpace(strings.Join(fs.Args(), " "))
	}
	if t == "" {
		return fmt.Errorf("usage: sitegen new -title \"Your Article Title\"")
	}

	path, err := workflow.NewDraft(*root, t, time.Now())
	if err != nil {
		return err
	}
	fmt.Printf("Created new draft: %s\n", path)
	fmt.Println("Next steps:")
	fmt.Println("  1. Edit the draft and add images under its images/ folder.")
	fmt.Println("  2. Preview locally with: make dev")
	return nil
}

func runPublish(args []string) error {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	root := fs.String("root", ".", "repository root directory")
	slug := fs.String("slug", "", "draft slug to publish")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	s := strings.TrimSpace(*slug)
	if s == "" && fs.NArg() == 1 {
		s = strings.TrimSpace(fs.Arg(0))
	}
	if s == "" {
		return fmt.Errorf("usage: sitegen publish -slug <draft-slug>")
	}

	path, err := workflow.PublishDraft(*root, s)
	if err != nil {
		return err
	}
	fmt.Printf("Published article: %s\n", path)
	fmt.Println("Note: No git commit, push, or deploy was performed. Review with `make build` before committing.")
	return nil
}

func runDev(args []string) error {
	fs := flag.NewFlagSet("dev", flag.ContinueOnError)
	root := fs.String("root", ".", "repository root directory")
	output := fs.String("output", filepath.Join(".build", "dev-dist"), "dev output directory")
	addr := fs.String("addr", "127.0.0.1:8080", "listen address")
	includeDrafts := fs.Bool("include-drafts", true, "include drafts in local dev preview")
	includeExamples := fs.Bool("include-examples", true, "include development examples in local dev preview")
	noExamples := fs.Bool("no-examples", false, "exclude development examples from local dev preview")
	snoopy := fs.String("snoopy", filepath.Join(".tools", "bin", "snoopy"), "path to pinned Snoopy binary")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional argument %q", fs.Arg(0))
	}

	showExamples := *includeExamples && !*noExamples
	return builder.DevServer(builder.DevOptions{
		RepoRoot:        *root,
		OutputDir:       *output,
		Addr:            *addr,
		IncludeDrafts:   *includeDrafts,
		IncludeExamples: showExamples,
		SnoopyBin:       *snoopy,
	})
}

func runValidate(args []string) error {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	root := fs.String("root", ".", "repository root directory (used to check example slugs)")
	output := fs.String("output", "dist", "built output directory to validate")
	strictPublic := fs.Bool("strict-public", true, "fail if drafts or examples appear in output")
	preview := fs.Bool("preview", false, "require noindex, nofollow meta tag on all pages")

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("unexpected positional argument %q", fs.Arg(0))
	}

	var exampleSlugs []string
	if *strictPublic {
		if arts, err := article.Discover(article.DiscoverOptions{
			ExamplesDir:     filepath.Join(*root, "examples"),
			IncludeExamples: true,
			StrictPublic:    false,
		}); err == nil {
			for _, a := range arts {
				exampleSlugs = append(exampleSlugs, a.Slug)
			}
		}
	}

	if err := builder.ValidateOutput(*output, builder.ValidateOptions{
		StrictPublic: *strictPublic,
		Preview:      *preview,
		ExampleSlugs: exampleSlugs,
	}); err != nil {
		return err
	}
	fmt.Printf("Validation passed: %s\n", *output)
	return nil
}
