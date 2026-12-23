# kvlp.in — Personal Website and Technical Blog

Source code and publishing toolchain for [kvlp.in](https://kvlp.in), the personal website and technical blog of Keval Pattani.

Designed as a quiet, academic, dark forest-green reading workspace built for long-form technical writing (computer architecture, RTL design, FPGAs, EDA, systems programming, and mathematics) with minimal dependencies and ten-year maintainability.

## Architecture

The website compiles to **pure static HTML, CSS, self-hosted fonts, and optional progressive-enhancement JavaScript (~2 KB)**. No database, application server, or continuously running Go process is required in production.

```text
site.yaml + articles/ (+ drafts/ & examples/ locally)
        │
        ▼
cmd/sitegen (Go preprocessor)
  ├─ Parses & validates YAML front matter, slugs, dates, reading time
  ├─ Protects LaTeX math, footnotes, sub/sup, and titled figures
  ├─ Generates strict 5-field snoopy.json and bundles modular CSS
  └─ Stages index.md, blog/index.md, blog/<slug>/index.md, 404.md
        │
        ▼
Upstream Snoopy (.tools/bin/snoopy, pinned commit 209d8649f5ed)
  └─ Parses Markdown (gomarkdown), executes templates/default.html, copies assets
        │
        ▼
cmd/sitegen (Go post-processor + validator)
  ├─ Renders LaTeX math at build time via KaTeX (zero client JS)
  ├─ Highlights code blocks at build time via Chroma (Verilog/SV/VHDL/BSV/RISC-V/etc.)
  ├─ Injects heading anchors, collapsible TOC, article chrome, prev/next nav, OG/canonical/noindex
  ├─ Generates /feed.xml, /sitemap.xml, /robots.txt, /build-sha.txt, /build-info.json
  └─ Validates HTML completeness, internal links, images, and draft/example exclusion
        │
        ▼
dist/  ──▶  GitHub Pages (preview)  ──▶  Manual Approval  ──▶  Ubuntu Homelab Nginx (kvlp.in)
```

## Dependencies

- **Go 1.26.1+** (required by upstream Snoopy and `cmd/sitegen`)
- **Node.js 20+** and **npm** (used only at build time to render LaTeX equations via pinned `katex@0.16.22`)
- **Git** and **Make**
- **Upstream Snoopy** (`https://github.com/DukeAvi/Snoopy`, pinned at commit `209d8649f5ed42db7e258f014efef5fdede17df2`, installed into git-ignored `.tools/bin/snoopy`)
- **Self-hosted assets** committed directly in `assets/`:
  - Latin WOFF2 webfonts: `Source Serif 4`, `IBM Plex Sans`, `IBM Plex Mono`, `JetBrains Mono`
  - `KaTeX` CSS and WOFF2 math fonts (loaded only on articles with `math: true`)
- **Optional dev/CI browser harness** in `tests/browser/` (Playwright + Lighthouse; not installed or required on the production homelab).

## Directory Structure

```text
.
├── LICENSE                     # MIT License (applies to original website source code)
├── THIRD_PARTY_LICENSES.md     # Third-party font, library, and upstream dependency notices
├── README.md                   # This file
├── WRITING.md                  # Complete guide to writing & publishing articles
├── DEPLOYMENT.md               # GitHub Actions, Pages preview, approval & Ubuntu homelab setup
├── CHEATSHEET.md               # Copy-paste commands (Arch laptop / GitHub / Ubuntu homelab)
├── Makefile                    # setup, new, dev, publish, build, build-preview, test, clean
├── site.yaml                   # Central personal & site configuration (name, bio, links, fonts)
├── go.mod / go.sum             # Go dependencies (chroma/v2, yaml.v3, x/net)
├── package.json                # Build-time KaTeX dependency
├── cmd/sitegen/                # Build, authoring, dev watcher, and validator CLI
├── internal/
│   ├── config/                 # site.yaml parser & strict Snoopy JSON generator
│   ├── article/                # Front matter parser, validator, slugger, discovery, sorting
│   ├── publish/                # Math protection/KaTeX, Chroma highlighter, HTML post-processor, RSS/sitemap
│   ├── builder/                # Snoopy orchestrator, CSS bundler, output validator, dev file watcher
│   └── workflow/               # `make new` and `make publish` draft workflow
├── scripts/
│   ├── install-snoopy.sh       # Clones & builds pinned upstream Snoopy into .tools/bin/snoopy
│   └── render-math.mjs         # Batched build-time KaTeX renderer
├── templates/default.html      # Snoopy Go html/template shell (two-item nav: Home, Blog)
├── assets/
│   ├── css/                    # Modular CSS (tokens.css, main.css, syntax.css)
│   ├── js/site.js              # ~2 KB progressive enhancement (code copy & archive filter)
│   ├── fonts/                  # Self-hosted Latin WOFF2 fonts + OFL licenses
│   ├── vendor/katex/           # Self-hosted KaTeX CSS + WOFF2 fonts + MIT license
│   └── favicon.svg             # Minimal dark-green SVG favicon
├── articles/                   # Tracked published Markdown articles (initially empty)
├── drafts/                     # Git-ignored local private drafts & assets
├── examples/                   # Development demonstration articles (excluded from public builds)
├── .github/workflows/          # CI, GitHub Pages preview, and production promotion workflows
├── deploy/
│   ├── homelab/                # Ubuntu pull-based deploy, rollback, resume, status, Nginx, systemd
│   └── tests/                  # Automated local simulation of CI/CD deployment scenarios
└── tests/browser/              # Dev-only Playwright responsive & Lighthouse audit scripts
```

## Initial Installation (Arch Linux Laptop)

```bash
make setup
```

`make setup` runs `./scripts/install-snoopy.sh` (building pinned Snoopy into `.tools/bin/snoopy`), installs build-time `katex` via npm, and compiles `.tools/bin/sitegen`.

## Local Development

```bash
make dev
```

Starts a local preview server at `http://127.0.0.1:8080/` with automatic rebuilds when files in `site.yaml`, `articles/`, `drafts/`, `examples/`, `templates/`, or `assets/` change. Local development preview displays drafts and development examples clearly marked with a banner.

To preview without development example articles:

```bash
make dev NO_EXAMPLES=1
```

## Build Commands

| Command | Purpose |
| --- | --- |
| `make build` | Clean production build for `https://kvlp.in` (excludes drafts & examples, runs strict validation) |
| `make build-preview` | GitHub Pages preview build for `https://kevalpattani.github.io/website` (adds `noindex`, runs strict validation) |
| `make build-dev` | Local build including private `drafts/` and `examples/` |
| `make clean` | Removes `dist/` and `.build/` |

## Everyday Publishing Workflow

See [WRITING.md](WRITING.md) for the full guide.

```bash
make new TITLE="Understanding RISC-V Pipelining"
make dev
make publish SLUG=understanding-risc-v-pipelining
git add .
git commit -m "Publish understanding-risc-v-pipelining"
git push
```

After pushing, inspect the GitHub Pages preview URL reported in the GitHub Actions run summary, then approve the `production` deployment in GitHub. Your Ubuntu homelab pulls and deploys the exact approved commit automatically. See [DEPLOYMENT.md](DEPLOYMENT.md) for setup details.

## Testing

```bash
# Go unit and end-to-end Snoopy build tests (with race detector)
make test

# Validate strict production output
make build

# Local CI/CD and homelab rollback/failure scenario simulation (Scenarios 1–8)
./deploy/tests/test_deploy_scenarios.sh

# Optional browser verification across viewports 320px–1920px (requires dev deps in tests/browser/)
npm --prefix tests/browser install
make build-dev
node tests/browser/verify.mjs --dir dist
```

## Updating Snoopy

Snoopy is pinned by exact Git commit SHA in `site.yaml` and `scripts/install-snoopy.sh` with **zero local modifications**. To upgrade Snoopy in the future:

1. Inspect upstream commits and licensing at `https://github.com/DukeAvi/Snoopy`.
2. Update `SNOOPY_COMMIT` in `scripts/install-snoopy.sh` and `snoopy.commit` in `site.yaml`.
3. Rebuild and verify:
   ```bash
   make setup
   make test
   make build
   make build-preview
   ```
4. Verify `snoopy.json` schema compatibility in `internal/config/config.go` if upstream changed its configuration struct.

## Licensing and Copyright

- **Website Source Code (`MIT License`)**: Original source code, Go utilities (`cmd/`, `internal/`), templates (`templates/`), stylesheets (`assets/css/`), progressive-enhancement script (`assets/js/`), build scripts (`scripts/`), and deployment automation (`deploy/`, `.github/`) are licensed under the MIT License. See [LICENSE](LICENSE).
- **Original Writing and Media (`All Rights Reserved`)**: Original blog articles (`articles/`), development sample prose (`examples/`), research notes, photographs, images, and technical diagrams remain copyright © Keval Pattani unless explicitly licensed otherwise on a per-article or per-file basis.
- **Third-Party Software and Assets**: Upstream Snoopy has no license file in its repository and is therefore fetched as an external pinned build tool rather than redistributed here. Self-hosted fonts (SIL OFL 1.1), KaTeX (MIT), and Go library licenses are documented in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
