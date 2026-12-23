# Third-Party Licenses and Upstream Dependencies

This repository preserves original source code under the [MIT License](LICENSE) while respecting all third-party licenses.

## Upstream Static Site Generator (Not Redistributed)

- **Snoopy** — `https://github.com/DukeAvi/Snoopy` (pinned at commit `209d8649f5ed42db7e258f014efef5fdede17df2`)
  - Upstream repository currently contains no top-level `LICENSE` file (only `assets/gopher-LICENSE.txt` for the Go gopher artwork).
  - Accordingly, Snoopy's source code is **not** copied into or redistributed by this repository; `scripts/install-snoopy.sh` fetches and compiles the pinned commit into git-ignored `.tools/bin/snoopy` at setup/build time.

## Self-Hosted Fonts (`assets/fonts/`)

All self-hosted Latin WOFF2 font files were sourced from `@fontsource` packages and include their upstream license texts alongside the font files:

- **Source Serif 4** — SIL Open Font License 1.1 (`assets/fonts/LICENSE-source-serif-4`)
- **IBM Plex Sans** — SIL Open Font License 1.1 (`assets/fonts/LICENSE-ibm-plex-sans`)
- **IBM Plex Mono** — SIL Open Font License 1.1 (`assets/fonts/LICENSE-ibm-plex-mono`)
- **JetBrains Mono** — SIL Open Font License 1.1 (`assets/fonts/LICENSE-jetbrains-mono`)

## Self-Hosted Mathematical Rendering Assets (`assets/vendor/katex/` & `package.json`)

- **KaTeX (`0.16.22`)** — MIT License (`assets/vendor/katex/LICENSE`)
  - Used at build time via `scripts/render-math.mjs` and self-hosted CSS/WOFF2 font files in `assets/vendor/katex/` (loaded only on articles with `math: true`).

## Go Libraries (`go.mod`)

- **`github.com/alecthomas/chroma/v2`** — MIT License
- **`github.com/dlclark/regexp2`** — MIT License
- **`gopkg.in/yaml.v3`** — MIT License / Apache License 2.0
- **`golang.org/x/net`** — BSD 3-Clause License
