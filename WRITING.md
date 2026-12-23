# Writing and Publishing Guide

Publishing on `kvlp.in` requires only writing Markdown files. You never need to manually edit HTML templates, navigation links, blog archives, homepage recent-post lists, RSS feeds, or sitemaps.

## 1. Updating Personal Information

Edit `site.yaml` at the repository root to update your bio, technical interests, current explorations, default font, or social links (`github`, `linkedin`, `email`).

- Any social field left empty or set to `[TO BE PROVIDED]` is automatically omitted from the rendered website.
- Setting `email: "you@kvlp.in"` automatically renders a `mailto:` link.

## 2. Creating a New Article

From the repository root on your Arch Linux laptop:

```bash
make new TITLE="Understanding RISC-V Pipelining"
```

This creates:

```text
drafts/understanding-risc-v-pipelining/
├── index.md      # Pre-filled YAML front matter with today's date & draft: true
└── images/       # Optional directory for article-local diagrams and images
```

- `drafts/` is **git-ignored**, so private work-in-progress articles and images are never committed to your public GitHub repository.
- `make new` refuses to overwrite any existing draft or published article with the same slug.

## 3. Article Metadata (YAML Front Matter)

Every article starts with YAML front matter delimited by `---`:

```yaml
---
title: "Understanding the RISC-V Pipeline"
description: "An exploration of pipeline stages, hazards, and forwarding."
date: 2026-12-23
updated: 2026-12-28          # Optional: displayed alongside publish date
slug: understanding-the-risc-v-pipeline
tags: [riscv, architecture, rtl]
draft: true                  # Must be false for published articles in articles/
math: true                   # Set true to enable KaTeX build-time math rendering
font: serif                  # serif (default) | sans | mono
toc: true                    # Optional: omit for auto (>=3 headings), or force true/false
---
```

Validation rules enforced at build time:

- `title`, `description`, and `date` (`YYYY-MM-DD`) are required.
- `slug` defaults to a normalized version of `title`; keep `slug` set explicitly if you ever edit `title` later so existing URLs never break.
- Duplicate slugs across articles fail the build with both conflicting file paths reported.
- Unknown front matter fields fail the build so typos are caught immediately.
- Any file in `articles/` with `draft: true` fails public builds (`make build`, `make build-preview`, and CI).

## 4. Markdown Formatting

Standard Markdown plus technical publishing extensions:

- **Headings**: Use `##`, `###`, `####` inside the body (the article title is rendered automatically as `<h1>`). Heading IDs and clickable `#` anchors are added automatically, and `##`/`###` headings populate the collapsible Table of Contents.
- **Emphasis & structure**: `**bold**`, `*italic*`, `~~strikethrough~~`, blockquotes (`>`), nested lists, horizontal rules (`---`), and Markdown tables (automatically wrapped in horizontally scrollable containers on mobile).
- **Superscripts & subscripts**: `2^32^` renders as 2<sup>32</sup> and `V~DD~` renders as V<sub>DD</sub>.
- **Footnotes**: Reference with `[^1]` in prose and define anywhere in the file as `[^1]: Footnote text.` (indented continuation lines are supported).
- **Collapsible sections**: Standard HTML `<details><summary>Expand proof</summary>...</details>` works directly in Markdown.

## 5. Adding Images, Diagrams, and Captions

Place article-specific images or SVG diagrams inside the article's `images/` directory (e.g., `drafts/<slug>/images/pipeline.svg`) and reference them with a relative path:

```markdown
![Five-stage pipeline diagram](images/pipeline.svg "Figure 1: Datapath and forwarding paths.")
```

- Adding a quoted title string renders a semantic `<figure>` with `<figcaption>` and lazy loading.
- SVG diagrams and bitmap images automatically scale responsively without overflowing narrow phone screens.
- Relative image paths (`images/...`) work identically on `https://kvlp.in/blog/<slug>/`, `https://kevalpattani.github.io/website/blog/<slug>/`, and `http://127.0.0.1:8080/blog/<slug>/`.

## 6. Writing Mathematical Equations

Enable `math: true` in front matter. All equations are compiled to static HTML at build time with KaTeX (zero JavaScript needed in the reader's browser, and KaTeX CSS is loaded only on articles with `math: true`).

- **Inline math**: `$C_B = L + (B-1)I$`
- **Display math**:
  ```latex
  $$
  T(E) = \operatorname{Tr}\left[\Gamma_L G^r \Gamma_R G^a\right]
  $$
  ```
- **Matrices, aligned equations, piecewise functions**: Standard LaTeX environments (`bmatrix`, `pmatrix`, `aligned`, `cases`, `\frac`, `\sum`, `\int`, `\partial`, Greek letters) are fully supported.
- **Code & currency safety**: Dollar signs inside inline code (`` `$HOME` ``) and fenced code blocks are never parsed as math. Use `\$` for a literal dollar sign in prose; common currency expressions like `$50 to $100` are preserved.
- **Mobile overflow**: Wide display equations scroll horizontally inside their own container without causing page-level horizontal scroll.

## 7. Adding Source Code

Use standard fenced code blocks with a language tag:

````markdown
```systemverilog
module alu #(parameter int W = 32) (
    input  logic [W-1:0] a, b,
    output logic [W-1:0] y
);
    assign y = a + b;
endmodule
```
````

- **Supported languages**: `verilog`, `systemverilog` (`sv`), `vhdl`, `bsv` (`bluespec`), `riscv` (`riscv-asm`, `asm`), `c`, `cpp`, `python`, `rust`, `go`, `bash` (`sh`), `tcl`, `sdc`, `makefile`, `json`, `yaml`, `markdown`.
- **Plain fallback**: Any unknown or omitted language renders cleanly as styled monospace plain text.
- **Line numbers**: Append `:linenos` to any language fence (e.g., `` ```systemverilog:linenos ``).
- **Copy button & scrolling**: Every code block includes a discreet language label, touch-friendly Copy button, and independent horizontal scrolling.

## 8. Changing Article Typography

Set `font:` in front matter per article:

- `font: serif` — **Source Serif 4** (default, optimized for 30–60 minute long-form reading)
- `font: sans` — **IBM Plex Sans** (crisp technical notes and reference sheets)
- `font: mono` — **IBM Plex Mono** (specification/register-map style posts)

To change the site-wide default, edit `typography.default_font` in `site.yaml`. To change colors or sizing globally, edit CSS variables in `assets/css/tokens.css`.

## 9. Previewing Locally

```bash
make dev
```

Open `http://127.0.0.1:8080/`. Edits to your draft, images, CSS, or `site.yaml` trigger automatic rebuilds—just refresh the browser. Drafts show a clear banner in local preview.

## 10. Publishing an Article

When your draft is ready:

```bash
make publish SLUG=understanding-risc-v-pipelining
```

This command:
1. Moves `drafts/<slug>/` (including `images/`) into tracked `articles/<slug>/`.
2. Flips `draft: true` to `draft: false`.
3. Validates metadata and checks for slug collisions (rolling back automatically if validation fails).
4. **Never commits, pushes, or deploys automatically.**

Review the production build locally, then commit and push:

```bash
make build
git status
git add articles/understanding-risc-v-pipelining
git commit -m "Publish understanding-risc-v-pipelining"
git push
```

Then inspect the GitHub Pages preview and approve the `production` deployment in GitHub Actions.

## 11. Editing or Deleting Existing Articles

- **Editing**: Edit `articles/<slug>/index.md`, optionally add `updated: YYYY-MM-DD`, and keep `slug:` unchanged so existing links stay stable.
- **Deleting**: Remove `articles/<slug>/`, commit, and push. Snoopy and `sitegen` automatically regenerate the blog archive, homepage recent posts, RSS feed, and sitemap with stale pages removed.
