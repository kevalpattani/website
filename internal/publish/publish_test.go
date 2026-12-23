package publish

import (
	"encoding/json"
	"encoding/xml"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/kevalpattani/website/internal/article"
	"github.com/kevalpattani/website/internal/config"
)

func repoRootForTest(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate test file path")
	}
	// internal/publish/publish_test.go -> repo root is two levels up.
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func TestPreprocessMarkdownMath(t *testing.T) {
	input := strings.Join([]string{
		"Inline formulas like $x$, $C_B = L + (B-1)I$, and $1 + 2 = 3$ work.",
		"",
		"Currency stays intact: it costs $50 to $100, or $50-$100, and escaped \\$25 too.",
		"Mixed currency and math: pays $50 and solves $y = 2x + 1$.",
		"",
		"Single-line display: $$E = mc^2$$",
		"",
		"$$",
		`\begin{bmatrix} 1 & 2 \\ 3 & 4 \end{bmatrix}`,
		"$$",
		"",
		"Inline code stays untouched: `$HOME` and ``$$not_math$$``.",
		"",
		"```bash",
		"echo $PATH",
		"echo $$",
		"```",
		"",
		"~~~verilog",
		"$display(\"value = %0d\", x);",
		"~~~",
	}, "\n")

	res := PreprocessMarkdown(input, true)

	// Expect exactly 6 math expressions: x, C_B = L + (B-1)I, 1 + 2 = 3, y = 2x + 1, E = mc^2, matrix.
	if len(res.Math) != 6 {
		t.Fatalf("expected 6 math expressions, got %d: %+v", len(res.Math), res.Math)
	}

	wantExprs := []struct {
		expr    string
		display bool
	}{
		{"x", false},
		{"C_B = L + (B-1)I", false},
		{"1 + 2 = 3", false},
		{"y = 2x + 1", false},
		{"E = mc^2", true},
		{`\begin{bmatrix} 1 & 2 \\ 3 & 4 \end{bmatrix}`, true},
	}

	for i, want := range wantExprs {
		got := res.Math[i]
		if got.Expr != want.expr || got.Display != want.display {
			t.Errorf("math[%d] = {%q, display=%v}, want {%q, display=%v}",
				i, got.Expr, got.Display, want.expr, want.display)
		}
		if !strings.Contains(res.Markdown, got.Placeholder) {
			t.Errorf("placeholder %q missing from preprocessed markdown", got.Placeholder)
		}
	}

	// Currency and escaped $ preserved.
	if !strings.Contains(res.Markdown, "it costs $50 to $100, or $50-$100, and escaped $25 too.") {
		t.Errorf("currency or escaped dollar mangled:\n%s", res.Markdown)
	}
	if !strings.Contains(res.Markdown, "pays $50 and solves SITEGENMATHINLINE") {
		t.Errorf("mixed currency + math failed:\n%s", res.Markdown)
	}

	// Inline code and fenced code blocks completely untouched.
	for _, preserved := range []string{"`$HOME`", "``$$not_math$$``", "echo $PATH", "echo $$", `$display("value = %0d", x);`} {
		if !strings.Contains(res.Markdown, preserved) {
			t.Errorf("code content %q was modified:\n%s", preserved, res.Markdown)
		}
	}

	// Display math wrapped in <div class="math-display"> so gomarkdown won't wrap in <p>.
	if !strings.Contains(res.Markdown, `<div class="math-display">SITEGENMATHBLOCK4END</div>`) {
		t.Errorf("expected display math placeholder wrapped in .math-display:\n%s", res.Markdown)
	}

	// When enableMath is false, no math expressions are extracted.
	resDisabled := PreprocessMarkdown("Formula $x + y$ and $$z$$.", false)
	if len(resDisabled.Math) != 0 {
		t.Errorf("expected 0 math expressions when enableMath=false, got %d", len(resDisabled.Math))
	}
}

func TestPreprocessMarkdownExtras(t *testing.T) {
	input := strings.Join([]string{
		"Water is H~2~O and 2^10^ = 1024, while ~~deleted~~ stays strikethrough.",
		"URL with tilde stays intact: https://example.com/~keval/note~1 and [home](https://example.com/~user/a^b).",
		"Inline code `H~2~O and 2^10^` is untouched.",
		"",
		"See this claim[^note1] and another[^note2].",
		"",
		`![Pipeline diagram](images/pipeline.svg "Five-stage pipeline with $N=5$ stages")`,
		"",
		"[^note1]: First footnote with `code` and *emphasis*.",
		"  Continuation on second line with [link](https://kvlp.in).",
		"[^note2]: Footnote with math $t_{su} > 0$.",
	}, "\n")

	res := PreprocessMarkdown(input, true)

	checks := []string{
		"H<sub>2</sub>O",
		"2<sup>10</sup>",
		"~~deleted~~",
		"https://example.com/~keval/note~1",
		"[home](https://example.com/~user/a^b)",
		"`H~2~O and 2^10^`",
		`<sup class="footnote-ref" id="fnref:note1"><a href="#fn:note1" aria-label="Footnote 1">1</a></sup>`,
		`<sup class="footnote-ref" id="fnref:note2"><a href="#fn:note2" aria-label="Footnote 2">2</a></sup>`,
		`<section class="footnotes" aria-label="Footnotes">`,
		`<li id="fn:note1"><p>First footnote with <code>code</code> and <em>emphasis</em>. Continuation on second line with <a href="https://kvlp.in">link</a>. <a class="footnote-backref" href="#fnref:note1" aria-label="Back to reference">↩</a></p></li>`,
		`<figure><a class="figure-zoom" href="images/pipeline.svg" data-caption="Five-stage pipeline with $N=5$ stages" aria-label="Expand diagram: Pipeline diagram"><img src="images/pipeline.svg" alt="Pipeline diagram" loading="lazy" decoding="async"></a><figcaption>Five-stage pipeline with SITEGENMATHINLINE0END stages</figcaption></figure>`,
	}
	for _, want := range checks {
		if !strings.Contains(res.Markdown, want) {
			t.Errorf("missing expected output %q\nFull output:\n%s", want, res.Markdown)
		}
	}

	// Math inside both caption and footnote should be extracted.
	if len(res.Math) != 2 {
		t.Fatalf("expected 2 math expressions (caption + footnote), got %d: %+v", len(res.Math), res.Math)
	}
	if res.Math[0].Expr != "N=5" || res.Math[1].Expr != "t_{su} > 0" {
		t.Errorf("unexpected extracted math: %+v", res.Math)
	}
}

func TestRenderMathBatch(t *testing.T) {
	// Empty batch must not spawn Node (even with nonexistent repoRoot).
	emptyRes, err := RenderMathBatch("/nonexistent-path-that-should-not-be-used", nil)
	if err != nil {
		t.Fatalf("empty RenderMathBatch returned error: %v", err)
	}
	if len(emptyRes) != 0 {
		t.Fatalf("expected empty map, got %v", emptyRes)
	}

	root := repoRootForTest(t)
	batch := []MathExpr{
		{Placeholder: "SITEGENMATHINLINE0END", Expr: `C_B = L + (B-1)I`, Display: false},
		{Placeholder: "SITEGENMATHBLOCK1END", Expr: `T(E) = \operatorname{Tr}[\Gamma_L G^r \Gamma_R G^a]`, Display: true},
		{Placeholder: "SITEGENMATHBLOCK2END", Expr: `\begin{bmatrix} 1 & 2 \\ 3 & 4 \end{bmatrix}`, Display: true},
		{Placeholder: "SITEGENMATHBLOCK3END", Expr: `\begin{aligned} a &= b + c \\ d &= e + f \end{aligned}`, Display: true},
	}

	rendered, err := RenderMathBatch(root, batch)
	if err != nil {
		t.Fatalf("RenderMathBatch failed: %v", err)
	}

	if len(rendered) != len(batch) {
		t.Fatalf("expected %d rendered items, got %d", len(batch), len(rendered))
	}

	if !strings.Contains(rendered["SITEGENMATHINLINE0END"], `class="katex"`) {
		t.Errorf("inline math missing katex markup: %s", rendered["SITEGENMATHINLINE0END"])
	}
	if strings.HasPrefix(rendered["SITEGENMATHINLINE0END"], `<div class="math-display">`) {
		t.Errorf("inline math should not be wrapped in .math-display")
	}

	for _, ph := range []string{"SITEGENMATHBLOCK1END", "SITEGENMATHBLOCK2END", "SITEGENMATHBLOCK3END"} {
		html := rendered[ph]
		if !strings.HasPrefix(html, `<div class="math-display">`) || !strings.HasSuffix(html, `</div>`) {
			t.Errorf("display math %s not wrapped in .math-display: %s", ph, html)
		}
		if !strings.Contains(html, `class="katex-display"`) {
			t.Errorf("display math %s missing katex-display class: %s", ph, html)
		}
	}

	// Invalid LaTeX must fail loudly with the expression in the error.
	_, err = RenderMathBatch(root, []MathExpr{
		{Placeholder: "SITEGENMATHINLINE99END", Expr: `\frac{1}{`, Display: false},
	})
	if err == nil {
		t.Fatal("expected error for invalid LaTeX expression, got nil")
	}
	if !strings.Contains(err.Error(), `\frac{1}{`) {
		t.Errorf("expected error to include failing expression, got: %v", err)
	}
}

func TestHighlightCodeBlocks(t *testing.T) {
	cases := []struct {
		lang      string
		wantLabel string
		code      string
	}{
		{"verilog", "Verilog", "module alu(input [31:0] a, b, output [31:0] y);\n  assign y = a &amp; b;\nendmodule\n"},
		{"systemverilog", "SystemVerilog", "always_ff @(posedge clk) begin\n  if (a &lt; b &amp;&amp; c &gt; 0) q &lt;= d;\nend\n"},
		{"vhdl", "VHDL", "entity reg32 is\n  port(clk : in std_logic);\nend entity;\n"},
		{"bsv", "BSV", "package Pipe;\n  rule step (valid);\n    Reg#(Bit#(32)) pc &lt;- mkReg(0);\n  endrule\nendpackage\n"},
		{"riscv", "RISC-V", ".text\n.globl _start\n_start:\n  addi x1, zero, 42 # load immediate\n  lw a0, 0(sp)\n  beq a0, t0, _start\n"},
		{"c", "C", "int main(void) { return (a &lt; b &amp;&amp; b &gt; 0); }\n"},
		{"cpp", "C++", "template&lt;typename T&gt; T add(T a, T b) { return a + b; }\n"},
		{"python", "Python", "def norm(x):\n    return sum(v * v for v in x)\n"},
		{"rust", "Rust", "fn main() { let x: u32 = 42; println!(\"{}\", x); }\n"},
		{"go", "Go", "package main\nfunc main() { println(\"hi\") }\n"},
		{"bash", "Bash", "#!/usr/bin/env bash\necho \"$HOME\"\n"},
		{"tcl", "Tcl", "set period 10.0\nputs $period\n"},
		{"sdc", "SDC", "create_clock -name sys_clk -period 5.0 [get_ports clk]\n"},
		{"makefile", "Makefile", "all:\n\tgo test ./...\n"},
		{"json", "JSON", "{\"key\": \"value\", \"num\": 42}\n"},
		{"yaml", "YAML", "site:\n  title: \"Keval Pattani\"\n"},
		{"markdown", "Markdown", "# Heading\n\nParagraph with **bold**.\n"},
		{"", "Text", "plain text with &lt;angle&gt; &amp; quotes\n"},
		{"unknownlang", "unknownlang", "some custom DSL x &lt; y\n"},
	}

	for _, tc := range cases {
		var input string
		if tc.lang == "" {
			input = "<pre><code>" + tc.code + "</code></pre>"
		} else {
			input = `<pre><code class="language-` + tc.lang + `">` + tc.code + `</code></pre>`
		}

		got, err := HighlightCodeBlocks(input)
		if err != nil {
			t.Fatalf("lang=%q: HighlightCodeBlocks error: %v", tc.lang, err)
		}
		if !strings.Contains(got, `<div class="code-block">`) {
			t.Errorf("lang=%q: missing .code-block wrapper", tc.lang)
		}
		if !strings.Contains(got, `<span class="code-lang">`+tc.wantLabel+`</span>`) {
			t.Errorf("lang=%q: missing label %q in %s", tc.lang, tc.wantLabel, got)
		}
		if !strings.Contains(got, `<button type="button" class="code-copy" aria-label="Copy code">Copy</button>`) {
			t.Errorf("lang=%q: missing copy button", tc.lang)
		}
		if !strings.Contains(got, `class="chroma"`) {
			t.Errorf("lang=%q: missing chroma pre class", tc.lang)
		}
		if strings.Contains(got, "&amp;lt;") || strings.Contains(got, "&amp;gt;") || strings.Contains(got, "&amp;amp;") {
			t.Errorf("lang=%q: double-escaped HTML entity found in %s", tc.lang, got)
		}
	}

	// Verify :linenos suffix enables line numbers.
	lnInput := `<pre><code class="language-systemverilog:linenos">logic a;
logic b;
</code></pre>`
	lnOut, err := HighlightCodeBlocks(lnInput)
	if err != nil {
		t.Fatalf("linenos highlight failed: %v", err)
	}
	if !strings.Contains(lnOut, `<span class="code-lang">SystemVerilog</span>`) {
		t.Errorf("linenos stripped language label improperly: %s", lnOut)
	}
	if !strings.Contains(lnOut, `class="lnt"`) {
		t.Errorf("expected line number spans with :linenos, got: %s", lnOut)
	}
}

func TestPostProcessPage(t *testing.T) {
	baseTemplate := `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <!--SITEGEN:HEAD_START-->
  <title>Default</title>
  <!--SITEGEN:HEAD_END-->
  <link rel="stylesheet" href="assets/css/main.css">
</head>
<body id="top" class="font-serif page-default">
  <header class="site-header">
    <a class="site-brand" href="./">Keval Pattani</a>
    <nav class="site-nav">
      <a href="./" data-nav="home">Home</a>
      <a href="blog/" data-nav="blog">Blog</a>
    </nav>
  </header>
  <main id="main">
    <div class="site-wrap">
      <!--SITEGEN:ARTICLE_HEADER-->
      <!--SITEGEN:ARTICLE_TOC-->
      <div class="prose">
        <h1>Duplicate Title</h1>
        <h2 id="intro">Introduction</h2>
        <p>Equation: SITEGENMATHINLINE0END</p>
        <div class="math-display">SITEGENMATHBLOCK1END</div>
        <h3 id="details">Details</h3>
        <table><thead><tr><th>A</th></tr></thead><tbody><tr><td>1</td></tr></tbody></table>
        <h2 id="conclusion">Conclusion</h2>
        <h4 id="appendix">Appendix</h4>
      </div>
      <!--SITEGEN:ARTICLE_FOOTER-->
    </div>
  </main>
  <footer><a href="feed.xml">RSS</a></footer>
  <script src="assets/js/site.js" defer></script>
</body>
</html>`

	pubDate := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	updDate := time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)
	art := &article.Article{
		Title:       "Understanding the RISC-V Pipeline",
		Description: "A deep dive into five-stage pipelines.",
		Date:        pubDate,
		DateStr:     "2026-12-20",
		Updated:     updDate,
		UpdatedStr:  "2026-12-23",
		Slug:        "understanding-the-risc-v-pipeline",
		Tags:        []string{"computer-architecture", "risc-v"},
		Draft:       true,
		Math:        true,
		Font:        "sans",
		ReadingTime: 14,
		Prev:        &article.Article{Title: "Older Post", Slug: "older-post"},
		Next:        &article.Article{Title: "Newer Post", Slug: "newer-post"},
	}

	got, err := PostProcessPage(baseTemplate, PageMeta{
		Kind:         "article",
		Title:        art.Title,
		Description:  art.Description,
		CanonicalURL: "https://kvlp.in/blog/understanding-the-risc-v-pipeline/index.html",
		BaseURL:      "https://kvlp.in",
		RootPrefix:   "../../",
		Font:         "sans",
		HasMath:      true,
		Preview:      true,
		SiteTitle:    "Keval Pattani",
		AuthorName:   "Keval Pattani",
		Article:      art,
		MathHTML: map[string]string{
			"SITEGENMATHINLINE0END": `<span class="katex">x</span>`,
			"SITEGENMATHBLOCK1END":  `<div class="math-display"><span class="katex-display">E=mc^2</span></div>`,
		},
	})
	if err != nil {
		t.Fatalf("PostProcessPage failed: %v", err)
	}

	expected := []string{
		`<title>Understanding the RISC-V Pipeline — Keval Pattani</title>`,
		`<link rel="canonical" href="https://kvlp.in/blog/understanding-the-risc-v-pipeline/">`,
		`<meta property="og:type" content="article">`,
		`<meta name="robots" content="noindex, nofollow">`,
		`<link rel="stylesheet" href="../../assets/vendor/katex/katex.min.css">`,
		`class="font-sans page-article"`,
		`data-nav="blog" aria-current="page"`,
		`<header class="article-header">`,
		`class="draft-banner"`,
		`<h1 class="article-title">Understanding the RISC-V Pipeline</h1>`,
		`<time datetime="2026-12-20">December 20, 2026</time>`,
		`Updated <time datetime="2026-12-23">December 23, 2026</time>`,
		`<span>14 min read</span>`,
		`<li class="tag">computer-architecture</li>`,
		`<details class="article-toc">`,
		`<li><a href="#intro">Introduction</a></li>`,
		`<li class="toc-sub"><a href="#details">Details</a></li>`,
		`<li><a href="#conclusion">Conclusion</a></li>`,
		`<a class="heading-anchor" href="#intro" aria-label="Link to section">#</a>`,
		`<a class="heading-anchor" href="#appendix" aria-label="Link to section">#</a>`,
		`<div class="table-wrap"><table>`,
		`<span class="katex">x</span>`,
		`<div class="math-display"><span class="katex-display">E=mc^2</span></div>`,
		`<a class="article-nav-prev" href="../older-post/">`,
		`<a class="article-nav-next" href="../newer-post/">`,
		`<a href="../">&larr; Back to Blog</a>`,
	}
	for _, want := range expected {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in post-processed article HTML", want)
		}
	}

	// Duplicate leading <h1> must be removed.
	if strings.Contains(got, "<h1>Duplicate Title</h1>") {
		t.Errorf("duplicate leading <h1> inside .prose was not removed")
	}
	// Display math must NOT be double-wrapped.
	if strings.Contains(got, `<div class="math-display"><div class="math-display">`) {
		t.Errorf("display math was double-wrapped")
	}
	// H4 must NOT appear in TOC.
	if strings.Contains(got, `href="#appendix">Appendix</a>`) {
		t.Errorf("H4 heading should not appear in TOC")
	}
	// No leftover SITEGEN markers.
	if strings.Contains(got, "<!--SITEGEN:") {
		t.Errorf("leftover SITEGEN marker in output")
	}

	// Non-math production home page: no katex.min.css, no noindex, aria-current on home.
	homeGot, err := PostProcessPage(baseTemplate, PageMeta{
		Kind:         "home",
		Title:        "Keval Pattani",
		Description:  "Home page",
		CanonicalURL: "https://kvlp.in/index.html",
		BaseURL:      "https://kvlp.in",
		RootPrefix:   "",
		Font:         "serif",
		HasMath:      false,
		Preview:      false,
		SiteTitle:    "Keval Pattani",
	})
	if err != nil {
		t.Fatalf("PostProcessPage home failed: %v", err)
	}
	if strings.Contains(homeGot, "katex.min.css") {
		t.Errorf("non-math page must not load katex.min.css")
	}
	if strings.Contains(homeGot, "noindex") {
		t.Errorf("production page must not include noindex")
	}
	if !strings.Contains(homeGot, `data-nav="home" aria-current="page"`) {
		t.Errorf("home nav missing aria-current")
	}
	if !strings.Contains(homeGot, `<link rel="canonical" href="https://kvlp.in/">`) {
		t.Errorf("home canonical URL not cleaned properly")
	}

	// 404 page path rewriting for GitHub Pages subpath (/website/).
	notFoundGot, err := PostProcessPage(baseTemplate, PageMeta{
		Kind:      "404",
		Title:     "Not Found",
		BaseURL:   "https://kevalpattani.github.io/website",
		Font:      "serif",
		SiteTitle: "Keval Pattani",
	})
	if err != nil {
		t.Fatalf("PostProcessPage 404 failed: %v", err)
	}
	for _, want := range []string{
		`href="/website/assets/css/main.css"`,
		`href="/website/"`,
		`href="/website/blog/"`,
		`href="/website/feed.xml"`,
		`src="/website/assets/js/site.js"`,
	} {
		if !strings.Contains(notFoundGot, want) {
			t.Errorf("404 preview subpath rewrite missing %q in:\n%s", want, notFoundGot)
		}
	}

	// 404 page path rewriting for root domain (https://kvlp.in).
	notFoundProd, err := PostProcessPage(baseTemplate, PageMeta{
		Kind:      "404",
		Title:     "Not Found",
		BaseURL:   "https://kvlp.in",
		Font:      "serif",
		SiteTitle: "Keval Pattani",
	})
	if err != nil {
		t.Fatalf("PostProcessPage 404 prod failed: %v", err)
	}
	if !strings.Contains(notFoundProd, `href="/assets/css/main.css"`) || !strings.Contains(notFoundProd, `href="/blog/"`) {
		t.Errorf("404 root domain rewrite failed:\n%s", notFoundProd)
	}
}

func TestGenerateFeeds(t *testing.T) {
	site := &config.SiteConfig{
		Site: config.SiteMeta{
			Title:         "Keval Pattani",
			Tagline:       "Hardware & Systems Notes",
			Language:      "en",
			ProductionURL: "https://kvlp.in",
			PreviewURL:    "https://kevalpattani.github.io/website",
		},
	}

	articles := []*article.Article{
		{
			Title:       "Published Post & Notes",
			Description: "A <clean> summary & overview.",
			Date:        time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
			DateStr:     "2026-12-10",
			Updated:     time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
			UpdatedStr:  "2026-12-15",
			Slug:        "published-post",
			Tags:        []string{"hardware", "rtl"},
			Draft:       false,
			IsExample:   false,
		},
		{
			Title:       "Secret Draft",
			Description: "Should never appear.",
			Date:        time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
			DateStr:     "2026-12-20",
			Slug:        "secret-draft",
			Draft:       true,
			IsExample:   false,
		},
		{
			Title:       "Dev Example Post",
			Description: "Example only.",
			Date:        time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC),
			DateStr:     "2026-12-22",
			Slug:        "dev-example",
			Draft:       false,
			IsExample:   true,
		},
	}

	buildTime := time.Date(2026, 12, 23, 5, 30, 0, 0, time.UTC)

	// Production build
	prodDir := t.TempDir()
	err := GenerateFeeds(FeedOptions{
		OutputDir: prodDir,
		BaseURL:   "https://kvlp.in/",
		Site:      site,
		Articles:  articles,
		CommitSHA: "abc1234def5678",
		BuildTime: buildTime,
		Preview:   false,
	})
	if err != nil {
		t.Fatalf("GenerateFeeds prod failed: %v", err)
	}

	// Validate RSS XML
	rssBytes, err := os.ReadFile(filepath.Join(prodDir, "feed.xml"))
	if err != nil {
		t.Fatalf("read feed.xml: %v", err)
	}
	var parsedRSS rssDocument
	if err := xml.Unmarshal(rssBytes, &parsedRSS); err != nil {
		t.Fatalf("feed.xml is not valid XML: %v\n%s", err, string(rssBytes))
	}
	if len(parsedRSS.Channel.Items) != 1 {
		t.Fatalf("expected 1 published RSS item (excluding draft & example), got %d", len(parsedRSS.Channel.Items))
	}
	if parsedRSS.Channel.Items[0].Link != "https://kvlp.in/blog/published-post/" {
		t.Errorf("unexpected RSS item link: %s", parsedRSS.Channel.Items[0].Link)
	}
	if !strings.Contains(string(rssBytes), `rel="self"`) {
		t.Errorf("feed.xml missing atom:link rel=self")
	}
	if strings.Contains(string(rssBytes), "secret-draft") || strings.Contains(string(rssBytes), "dev-example") {
		t.Errorf("draft or example leaked into feed.xml")
	}

	// Validate Sitemap XML
	smBytes, err := os.ReadFile(filepath.Join(prodDir, "sitemap.xml"))
	if err != nil {
		t.Fatalf("read sitemap.xml: %v", err)
	}
	var parsedSM sitemapDocument
	if err := xml.Unmarshal(smBytes, &parsedSM); err != nil {
		t.Fatalf("sitemap.xml is not valid XML: %v\n%s", err, string(smBytes))
	}
	if len(parsedSM.URLs) != 3 { // home + blog + 1 published post
		t.Fatalf("expected 3 sitemap URLs, got %d: %+v", len(parsedSM.URLs), parsedSM.URLs)
	}
	if parsedSM.URLs[2].LastMod != "2026-12-15" {
		t.Errorf("expected article lastmod 2026-12-15, got %s", parsedSM.URLs[2].LastMod)
	}
	if strings.Contains(string(smBytes), "secret-draft") || strings.Contains(string(smBytes), "dev-example") {
		t.Errorf("draft or example leaked into sitemap.xml")
	}

	// Validate production robots.txt
	robotsProd, err := os.ReadFile(filepath.Join(prodDir, "robots.txt"))
	if err != nil {
		t.Fatalf("read robots.txt: %v", err)
	}
	wantRobotsProd := "User-agent: *\nAllow: /\nSitemap: https://kvlp.in/sitemap.xml\n"
	if string(robotsProd) != wantRobotsProd {
		t.Errorf("prod robots.txt = %q, want %q", string(robotsProd), wantRobotsProd)
	}

	// Validate build-sha.txt & build-info.json
	shaBytes, err := os.ReadFile(filepath.Join(prodDir, "build-sha.txt"))
	if err != nil {
		t.Fatalf("read build-sha.txt: %v", err)
	}
	if string(shaBytes) != "abc1234def5678\n" {
		t.Errorf("build-sha.txt = %q, want %q", string(shaBytes), "abc1234def5678\n")
	}

	infoBytes, err := os.ReadFile(filepath.Join(prodDir, "build-info.json"))
	if err != nil {
		t.Fatalf("read build-info.json: %v", err)
	}
	var info buildInfo
	if err := json.Unmarshal(infoBytes, &info); err != nil {
		t.Fatalf("build-info.json invalid JSON: %v", err)
	}
	if info.Commit != "abc1234def5678" || info.Preview != false || info.BaseURL != "https://kvlp.in" {
		t.Errorf("unexpected build-info.json: %+v", info)
	}

	// Preview build robots.txt must disallow all crawlers
	prevDir := t.TempDir()
	err = GenerateFeeds(FeedOptions{
		OutputDir: prevDir,
		BaseURL:   "https://kevalpattani.github.io/website",
		Site:      site,
		Articles:  articles,
		CommitSHA: "abc1234def5678",
		BuildTime: buildTime,
		Preview:   true,
	})
	if err != nil {
		t.Fatalf("GenerateFeeds preview failed: %v", err)
	}
	robotsPrev, err := os.ReadFile(filepath.Join(prevDir, "robots.txt"))
	if err != nil {
		t.Fatalf("read preview robots.txt: %v", err)
	}
	wantRobotsPrev := "User-agent: *\nDisallow: /\n"
	if string(robotsPrev) != wantRobotsPrev {
		t.Errorf("preview robots.txt = %q, want %q", string(robotsPrev), wantRobotsPrev)
	}
}

func TestExampleArticlesMathRender(t *testing.T) {
	root := repoRootForTest(t)
	examples := []string{
		filepath.Join(root, "examples", "understanding-the-risc-v-pipeline", "index.md"),
		filepath.Join(root, "examples", "practical-introduction-to-fpga-timing-closure", "index.md"),
		filepath.Join(root, "examples", "mathematical-notes-on-quantum-transport", "index.md"),
	}

	for _, p := range examples {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read example %s: %v", p, err)
		}
		// Strip YAML front matter before preprocessing.
		body := string(raw)
		if strings.HasPrefix(body, "---\n") {
			if idx := strings.Index(body[4:], "\n---\n"); idx >= 0 {
				body = body[4+idx+5:]
			}
		}

		res := PreprocessMarkdown(body, true)
		if len(res.Math) == 0 {
			t.Errorf("expected math expressions in %s, got 0", p)
			continue
		}

		rendered, err := RenderMathBatch(root, res.Math)
		if err != nil {
			t.Fatalf("KaTeX failed on example %s: %v", p, err)
		}
		if len(rendered) != len(res.Math) {
			t.Errorf("%s: rendered %d/%d math expressions", p, len(rendered), len(res.Math))
		}
	}
}
