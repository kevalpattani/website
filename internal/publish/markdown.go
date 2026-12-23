package publish

import (
	"fmt"
	stdhtml "html"
	"regexp"
	"strings"
)

// MathExpr represents a single LaTeX math expression extracted during Markdown preprocessing.
type MathExpr struct {
	Placeholder string `json:"placeholder"`
	Expr        string `json:"expr"`
	Display     bool   `json:"display"`
}

// PreprocessResult holds the transformed Markdown ready for Snoopy/gomarkdown
// alongside all extracted math expressions for batched KaTeX rendering.
type PreprocessResult struct {
	Markdown string
	Math     []MathExpr
}

type mdBlock struct {
	isCode bool
	text   string
}

var (
	footnoteDefRe = regexp.MustCompile(`^[ ]{0,3}\[\^([^\s\]]+)\]:[ \t]*(.*)$`)
	imageFigureRe = regexp.MustCompile(`^[ \t]*!\[([^\]]*)\]\(([^\s)]+)[ \t]+"([^"]+)"\)[ \t]*$`)
)

// PreprocessMarkdown prepares author Markdown for Snoopy's gomarkdown renderer.
// It protects code blocks and inline code spans, extracts math expressions (when enableMath is true),
// resolves footnotes, converts standalone titled images into semantic <figure> elements,
// and transforms ^superscript^ and ~subscript~ syntax without breaking ~~strikethrough~~ or URLs.
func PreprocessMarkdown(md string, enableMath bool) PreprocessResult {
	normalized := strings.ReplaceAll(md, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")

	blocks := splitFencedCodeBlocks(normalized)

	// Pass 1: Extract footnote definitions from non-code blocks.
	fnDefs := make(map[string]string)
	for i := range blocks {
		if blocks[i].isCode {
			continue
		}
		blocks[i].text = extractFootnoteDefinitions(blocks[i].text, fnDefs)
	}

	p := &mdPreprocessor{
		enableMath: enableMath,
		fnDefs:     fnDefs,
		fnNumbers:  make(map[string]int),
		fnRefCount: make(map[string]int),
	}

	// Pass 2: Process non-code blocks (inline code protection, figures, math, footnote refs, sup/sub).
	var out strings.Builder
	for i, blk := range blocks {
		if i > 0 {
			out.WriteByte('\n')
		}
		if blk.isCode {
			out.WriteString(blk.text)
			continue
		}
		out.WriteString(p.processProseBlock(blk.text))
	}

	// Pass 3: Append rendered footnotes section if any footnotes were referenced.
	if len(p.fnOrder) > 0 {
		out.WriteString("\n\n")
		out.WriteString(p.renderFootnotesSection())
		out.WriteByte('\n')
	}

	return PreprocessResult{
		Markdown: out.String(),
		Math:     p.math,
	}
}

type mdPreprocessor struct {
	enableMath bool
	math       []MathExpr
	fnDefs     map[string]string
	fnOrder    []string
	fnNumbers  map[string]int
	fnRefCount map[string]int
}

func (p *mdPreprocessor) addMath(expr string, display bool) string {
	idx := len(p.math)
	var ph string
	if display {
		ph = fmt.Sprintf("SITEGENMATHBLOCK%dEND", idx)
	} else {
		ph = fmt.Sprintf("SITEGENMATHINLINE%dEND", idx)
	}
	p.math = append(p.math, MathExpr{
		Placeholder: ph,
		Expr:        expr,
		Display:     display,
	})
	return ph
}

// splitFencedCodeBlocks separates Markdown into alternating prose and fenced code blocks.
func splitFencedCodeBlocks(s string) []mdBlock {
	lines := strings.Split(s, "\n")
	var blocks []mdBlock
	var cur []string

	inFence := false
	var fenceChar byte
	fenceLen := 0

	flush := func(isCode bool) {
		if len(cur) == 0 {
			return
		}
		blocks = append(blocks, mdBlock{
			isCode: isCode,
			text:   strings.Join(cur, "\n"),
		})
		cur = nil
	}

	for _, line := range lines {
		if !inFence {
			if ch, n, ok := parseFenceOpen(line); ok {
				flush(false)
				inFence = true
				fenceChar = ch
				fenceLen = n
				cur = append(cur, line)
				continue
			}
			cur = append(cur, line)
		} else {
			cur = append(cur, line)
			if isFenceClose(line, fenceChar, fenceLen) {
				flush(true)
				inFence = false
				fenceChar = 0
				fenceLen = 0
			}
		}
	}
	flush(inFence)
	return blocks
}

func parseFenceOpen(line string) (byte, int, bool) {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	if i >= len(line) || (line[i] != '`' && line[i] != '~') {
		return 0, 0, false
	}
	ch := line[i]
	j := i
	for j < len(line) && line[j] == ch {
		j++
	}
	n := j - i
	if n < 3 {
		return 0, 0, false
	}
	// Per CommonMark, backtick fence info strings cannot contain backticks.
	if ch == '`' && strings.IndexByte(line[j:], '`') >= 0 {
		return 0, 0, false
	}
	return ch, n, true
}

func isFenceClose(line string, ch byte, minLen int) bool {
	i := 0
	for i < len(line) && i < 3 && line[i] == ' ' {
		i++
	}
	j := i
	for j < len(line) && line[j] == ch {
		j++
	}
	if j-i < minLen {
		return false
	}
	for j < len(line) {
		if line[j] != ' ' && line[j] != '\t' {
			return false
		}
		j++
	}
	return true
}

// extractFootnoteDefinitions removes `[^id]: ...` definitions (including indented continuations)
// from a prose block and stores them in fnDefs.
func extractFootnoteDefinitions(text string, fnDefs map[string]string) string {
	lines := strings.Split(text, "\n")
	var kept []string

	for i := 0; i < len(lines); {
		m := footnoteDefRe.FindStringSubmatch(lines[i])
		if m == nil {
			kept = append(kept, lines[i])
			i++
			continue
		}

		id := m[1]
		var bodyLines []string
		if first := strings.TrimSpace(m[2]); first != "" {
			bodyLines = append(bodyLines, first)
		}
		i++

		for i < len(lines) {
			line := lines[i]
			if strings.TrimSpace(line) == "" {
				// Look ahead: only include blank line if followed by an indented continuation.
				k := i + 1
				for k < len(lines) && strings.TrimSpace(lines[k]) == "" {
					k++
				}
				if k < len(lines) && isFootnoteContinuation(lines[k]) {
					bodyLines = append(bodyLines, "")
					i++
					continue
				}
				break
			}
			if footnoteDefRe.MatchString(line) {
				break
			}
			if isFootnoteContinuation(line) {
				bodyLines = append(bodyLines, strings.TrimSpace(line))
				i++
				continue
			}
			break
		}

		fnDefs[id] = strings.TrimSpace(strings.Join(bodyLines, " "))
	}

	return strings.Join(kept, "\n")
}

func isFootnoteContinuation(line string) bool {
	return strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")
}

// processProseBlock scans a non-fenced prose block character-by-character so inline code spans
// and display/inline math are respected accurately.
func (p *mdPreprocessor) processProseBlock(s string) string {
	var out strings.Builder
	out.Grow(len(s) + 64)

	n := len(s)
	i := 0
	atLineStart := true

	for i < n {
		// 1. Standalone image with caption at the start of a line.
		if atLineStart {
			lineEnd := strings.IndexByte(s[i:], '\n')
			var line string
			if lineEnd == -1 {
				line = s[i:]
			} else {
				line = s[i : i+lineEnd]
			}
			if m := imageFigureRe.FindStringSubmatch(line); m != nil {
				alt := stdhtml.EscapeString(m[1])
				src := stdhtml.EscapeString(m[2])
				caption := p.renderInlineFragment(m[3])
				plainCap := stdhtml.EscapeString(strings.TrimSpace(m[3]))
				out.WriteString(`<figure><a class="figure-zoom" href="`)
				out.WriteString(src)
				out.WriteString(`" data-caption="`)
				out.WriteString(plainCap)
				out.WriteString(`" aria-label="Expand diagram: `)
				out.WriteString(alt)
				out.WriteString(`"><img src="`)
				out.WriteString(src)
				out.WriteString(`" alt="`)
				out.WriteString(alt)
				out.WriteString(`" loading="lazy" decoding="async"></a><figcaption>`)
				out.WriteString(caption)
				out.WriteString(`</figcaption></figure>`)
				if lineEnd == -1 {
					i = n
				} else {
					out.WriteByte('\n')
					i += lineEnd + 1
				}
				atLineStart = true
				continue
			}
		}

		ch := s[i]

		// 2. Inline code span (`...`, ``...``, etc.) — preserve completely untouched.
		if ch == '`' {
			end := findInlineCodeSpanEnd(s, i)
			if end > i {
				out.WriteString(s[i:end])
				atLineStart = false
				i = end
				continue
			}
			// Unmatched backtick run: copy verbatim.
			j := i
			for j < n && s[j] == '`' {
				j++
			}
			out.WriteString(s[i:j])
			atLineStart = false
			i = j
			continue
		}

		// 3. Raw HTML tags or autolinks <...> — preserve untouched so attributes/URLs aren't altered.
		if ch == '<' {
			if end := findHTMLTagOrAutolinkEnd(s, i); end > i {
				out.WriteString(s[i:end])
				atLineStart = false
				i = end
				continue
			}
		}

		// 4. Markdown link/image destinations ](...) — preserve URL untouched (avoid breaking ~ or ^ in URLs).
		if ch == ']' && i+1 < n && s[i+1] == '(' {
			if end := findParenDestinationEnd(s, i+1); end > i+1 {
				out.WriteString(s[i:end])
				atLineStart = false
				i = end
				continue
			}
		}

		// 5. Bare URLs http:// or https:// — preserve untouched.
		if ch == 'h' && (strings.HasPrefix(s[i:], "http://") || strings.HasPrefix(s[i:], "https://")) {
			j := i
			for j < n && !isURLStopByte(s[j]) {
				j++
			}
			out.WriteString(s[i:j])
			atLineStart = false
			i = j
			continue
		}

		// 6. Math handling (when enabled).
		if p.enableMath {
			// Escaped dollar sign \$ -> literal $
			if ch == '\\' && i+1 < n && s[i+1] == '$' {
				out.WriteByte('$')
				atLineStart = false
				i += 2
				continue
			}

			// Display math $$...$$
			if ch == '$' && i+1 < n && s[i+1] == '$' {
				if expr, end, ok := scanDisplayMath(s, i); ok {
					ph := p.addMath(expr, true)
					// Wrap in <div class="math-display"> so gomarkdown never wraps display math in <p>.
					if !atLineStart {
						out.WriteString("\n\n")
					}
					out.WriteString(`<div class="math-display">`)
					out.WriteString(ph)
					out.WriteString(`</div>`)
					if end < n && s[end] != '\n' {
						out.WriteString("\n\n")
					}
					atLineStart = false
					i = end
					continue
				}
			}

			// Inline math $...$
			if ch == '$' && (i+1 >= n || s[i+1] != '$') {
				if expr, end, ok := scanInlineMath(s, i); ok {
					ph := p.addMath(expr, false)
					out.WriteString(ph)
					atLineStart = false
					i = end
					continue
				}
			}
		}

		// 7. Footnote reference [^id]
		if ch == '[' && i+2 < n && s[i+1] == '^' {
			if id, end, ok := scanFootnoteRef(s, i); ok {
				if _, exists := p.fnDefs[id]; exists {
					num := p.registerFootnoteRef(id)
					count := p.fnRefCount[id]
					refID := "fnref:" + escapeAttrID(id)
					if count > 1 {
						refID = fmt.Sprintf("fnref:%s:%d", escapeAttrID(id), count)
					}
					fnID := "fn:" + escapeAttrID(id)
					out.WriteString(fmt.Sprintf(
						`<sup class="footnote-ref" id="%s"><a href="#%s" aria-label="Footnote %d">%d</a></sup>`,
						refID, fnID, num, num,
					))
					atLineStart = false
					i = end
					continue
				}
			}
		}

		// 8. Superscript ^text^
		if ch == '^' {
			if inner, end, ok := scanSupSub(s, i, '^'); ok {
				out.WriteString("<sup>")
				out.WriteString(stdhtml.EscapeString(inner))
				out.WriteString("</sup>")
				atLineStart = false
				i = end
				continue
			}
		}

		// 9. Subscript ~text~ (must not break ~~strikethrough~~)
		if ch == '~' {
			if i+1 < n && s[i+1] == '~' {
				// Strikethrough delimiter ~~ — emit both tildes verbatim.
				out.WriteString("~~")
				atLineStart = false
				i += 2
				continue
			}
			if inner, end, ok := scanSupSub(s, i, '~'); ok {
				out.WriteString("<sub>")
				out.WriteString(stdhtml.EscapeString(inner))
				out.WriteString("</sub>")
				atLineStart = false
				i = end
				continue
			}
		}

		out.WriteByte(ch)
		atLineStart = (ch == '\n')
		i++
	}

	return out.String()
}

func (p *mdPreprocessor) registerFootnoteRef(id string) int {
	p.fnRefCount[id]++
	if num, ok := p.fnNumbers[id]; ok {
		return num
	}
	num := len(p.fnOrder) + 1
	p.fnOrder = append(p.fnOrder, id)
	p.fnNumbers[id] = num
	return num
}

func (p *mdPreprocessor) renderFootnotesSection() string {
	var b strings.Builder
	b.WriteString("<section class=\"footnotes\" aria-label=\"Footnotes\">\n")
	b.WriteString("<hr>\n")
	b.WriteString("<ol>\n")
	for _, id := range p.fnOrder {
		escID := escapeAttrID(id)
		bodyHTML := p.renderInlineFragment(p.fnDefs[id])
		b.WriteString(fmt.Sprintf(
			"<li id=\"fn:%s\"><p>%s <a class=\"footnote-backref\" href=\"#fnref:%s\" aria-label=\"Back to reference\">↩</a></p></li>\n",
			escID, bodyHTML, escID,
		))
	}
	b.WriteString("</ol>\n")
	b.WriteString("</section>")
	return b.String()
}

// renderInlineFragment converts a short inline Markdown string (such as a footnote body or
// figure caption) into safe HTML, supporting inline code, math, links, strong, emphasis, sup, and sub.
func (p *mdPreprocessor) renderInlineFragment(s string) string {
	var out strings.Builder
	n := len(s)
	i := 0
	for i < n {
		ch := s[i]

		// Inline code
		if ch == '`' {
			end := findInlineCodeSpanEnd(s, i)
			if end > i {
				// Trim matching backtick delimiters
				ticks := 0
				for i+ticks < end && s[i+ticks] == '`' {
					ticks++
				}
				code := s[i+ticks : end-ticks]
				if len(code) >= 2 && code[0] == ' ' && code[len(code)-1] == ' ' && strings.TrimSpace(code) != "" {
					code = code[1 : len(code)-1]
				}
				out.WriteString("<code>")
				out.WriteString(stdhtml.EscapeString(code))
				out.WriteString("</code>")
				i = end
				continue
			}
		}

		// Math inside caption/footnote
		if p.enableMath {
			if ch == '\\' && i+1 < n && s[i+1] == '$' {
				out.WriteByte('$')
				i += 2
				continue
			}
			if ch == '$' && (i+1 >= n || s[i+1] != '$') {
				if expr, end, ok := scanInlineMath(s, i); ok {
					ph := p.addMath(expr, false)
					out.WriteString(ph)
					i = end
					continue
				}
			}
		}

		// Markdown link [label](url)
		if ch == '[' {
			if closeBracket := strings.IndexByte(s[i+1:], ']'); closeBracket >= 0 {
				afterBracket := i + 1 + closeBracket + 1
				if afterBracket < n && s[afterBracket] == '(' {
					if endParen := findParenDestinationEnd(s, afterBracket); endParen > afterBracket {
						label := s[i+1 : i+1+closeBracket]
						href := strings.TrimSpace(s[afterBracket+1 : endParen-1])
						out.WriteString(`<a href="`)
						out.WriteString(stdhtml.EscapeString(href))
						out.WriteString(`">`)
						out.WriteString(p.renderInlineFragment(label))
						out.WriteString(`</a>`)
						i = endParen
						continue
					}
				}
			}
		}

		// Strong **...**
		if ch == '*' && i+1 < n && s[i+1] == '*' {
			if closeIdx := strings.Index(s[i+2:], "**"); closeIdx > 0 {
				out.WriteString("<strong>")
				out.WriteString(p.renderInlineFragment(s[i+2 : i+2+closeIdx]))
				out.WriteString("</strong>")
				i = i + 2 + closeIdx + 2
				continue
			}
		}

		// Emphasis *...*
		if ch == '*' {
			if closeIdx := strings.IndexByte(s[i+1:], '*'); closeIdx > 0 {
				out.WriteString("<em>")
				out.WriteString(p.renderInlineFragment(s[i+1 : i+1+closeIdx]))
				out.WriteString("</em>")
				i = i + 1 + closeIdx + 1
				continue
			}
		}

		// Superscript / subscript
		if ch == '^' {
			if inner, end, ok := scanSupSub(s, i, '^'); ok {
				out.WriteString("<sup>")
				out.WriteString(stdhtml.EscapeString(inner))
				out.WriteString("</sup>")
				i = end
				continue
			}
		}
		if ch == '~' && (i+1 >= n || s[i+1] != '~') {
			if inner, end, ok := scanSupSub(s, i, '~'); ok {
				out.WriteString("<sub>")
				out.WriteString(stdhtml.EscapeString(inner))
				out.WriteString("</sub>")
				i = end
				continue
			}
		}

		switch ch {
		case '&':
			out.WriteString("&amp;")
		case '<':
			out.WriteString("&lt;")
		case '>':
			out.WriteString("&gt;")
		case '"':
			out.WriteString("&quot;")
		default:
			out.WriteByte(ch)
		}
		i++
	}
	return out.String()
}

// findInlineCodeSpanEnd implements CommonMark matching backtick runs.
// Returns end index (exclusive) or start if no matching closing run exists.
func findInlineCodeSpanEnd(s string, start int) int {
	n := len(s)
	ticks := 0
	for start+ticks < n && s[start+ticks] == '`' {
		ticks++
	}
	i := start + ticks
	for i < n {
		if s[i] == '`' {
			j := i
			for j < n && s[j] == '`' {
				j++
			}
			if j-i == ticks {
				return j
			}
			i = j
			continue
		}
		i++
	}
	return start
}

// findHTMLTagOrAutolinkEnd finds the end of a simple HTML tag (<div ...>, </p>) or autolink (<https://...>).
func findHTMLTagOrAutolinkEnd(s string, start int) int {
	n := len(s)
	if start+2 >= n {
		return start
	}
	next := s[start+1]
	if !((next >= 'a' && next <= 'z') || (next >= 'A' && next <= 'Z') || next == '/' || next == '!') {
		return start
	}
	inQuote := byte(0)
	for i := start + 1; i < n; i++ {
		c := s[i]
		if c == '\n' {
			return start
		}
		if inQuote != 0 {
			if c == inQuote {
				inQuote = 0
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = c
			continue
		}
		if c == '>' {
			return i + 1
		}
	}
	return start
}

// findParenDestinationEnd scans from '(' to its matching ')' (handling balanced parens inside URLs).
func findParenDestinationEnd(s string, openParen int) int {
	n := len(s)
	depth := 0
	for i := openParen; i < n; i++ {
		c := s[i]
		if c == '\n' {
			return openParen
		}
		if c == '\\' && i+1 < n {
			i++
			continue
		}
		if c == '(' {
			depth++
		} else if c == ')' {
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return openParen
}

func isURLStopByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == ')' || c == ']' || c == '>' || c == '"' || c == '\''
}

// scanDisplayMath scans `$$...$$` starting at pos.
func scanDisplayMath(s string, pos int) (expr string, end int, ok bool) {
	n := len(s)
	if pos+2 > n || s[pos] != '$' || s[pos+1] != '$' {
		return "", pos, false
	}
	i := pos + 2
	for i < n {
		if s[i] == '\\' && i+1 < n {
			i += 2
			continue
		}
		if s[i] == '$' && i+1 < n && s[i+1] == '$' {
			raw := s[pos+2 : i]
			// Strip optional blockquote prefixes if display math was placed inside a blockquote.
			cleaned := cleanBlockquoteMath(raw)
			cleaned = strings.TrimSpace(cleaned)
			if cleaned == "" {
				return "", pos, false
			}
			return cleaned, i + 2, true
		}
		i++
	}
	return "", pos, false
}

func cleanBlockquoteMath(raw string) string {
	if !strings.Contains(raw, "\n>") {
		return raw
	}
	lines := strings.Split(raw, "\n")
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		if strings.HasPrefix(trimmed, ">") {
			trimmed = strings.TrimPrefix(trimmed, ">")
			trimmed = strings.TrimPrefix(trimmed, " ")
			lines[i] = trimmed
		}
	}
	return strings.Join(lines, "\n")
}

// scanInlineMath scans `$...$` starting at pos using strict Pandoc-style heuristics
// that prevent currency expressions like `$50 to $100` from being misclassified as math.
func scanInlineMath(s string, pos int) (expr string, end int, ok bool) {
	n := len(s)
	if pos >= n || s[pos] != '$' {
		return "", pos, false
	}
	// Opening $ cannot be followed by $ or whitespace.
	if pos+1 >= n || s[pos+1] == '$' || isMathWhitespace(s[pos+1]) {
		return "", pos, false
	}

	i := pos + 1
	for i < n {
		c := s[i]
		// Inline math cannot cross blank lines.
		if c == '\n' && i+1 < n && s[i+1] == '\n' {
			return "", pos, false
		}
		// Keep escaped characters (like \$ or \\) intact inside math.
		if c == '\\' && i+1 < n {
			i += 2
			continue
		}
		// Stop at the VERY FIRST unescaped $. Valid inline math cannot contain an unescaped $.
		if c == '$' {
			// Closing $ cannot be preceded by whitespace, cannot be immediately followed by $ or ASCII digit.
			if isMathWhitespace(s[i-1]) {
				return "", pos, false
			}
			if i+1 < n && (s[i+1] == '$' || (s[i+1] >= '0' && s[i+1] <= '9')) {
				return "", pos, false
			}
			inner := s[pos+1 : i]
			if strings.TrimSpace(inner) == "" {
				return "", pos, false
			}
			return inner, i + 1, true
		}
		i++
	}
	return "", pos, false
}

func isMathWhitespace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

// scanFootnoteRef scans `[^id]` starting at pos (not followed by `:`).
func scanFootnoteRef(s string, pos int) (id string, end int, ok bool) {
	n := len(s)
	if pos+3 >= n || s[pos] != '[' || s[pos+1] != '^' {
		return "", pos, false
	}
	i := pos + 2
	for i < n {
		c := s[i]
		if c == ']' {
			if i == pos+2 {
				return "", pos, false
			}
			// Do not treat footnote definitions `[^id]:` as references.
			if i+1 < n && s[i+1] == ':' {
				return "", pos, false
			}
			return s[pos+2 : i], i + 1, true
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '[' || c == '^' {
			return "", pos, false
		}
		i++
	}
	return "", pos, false
}

// scanSupSub scans `^text^` or `~text~` where inner text is non-empty and contains no whitespace.
func scanSupSub(s string, pos int, delim byte) (inner string, end int, ok bool) {
	n := len(s)
	if pos+2 >= n || s[pos] != delim {
		return "", pos, false
	}
	// Avoid matching inside `[^id]` or doubled delimiters `~~` / `^^`.
	if pos > 0 && (s[pos-1] == delim || (delim == '^' && s[pos-1] == '[')) {
		return "", pos, false
	}
	if s[pos+1] == delim || isMathWhitespace(s[pos+1]) {
		return "", pos, false
	}
	i := pos + 1
	for i < n {
		c := s[i]
		if isMathWhitespace(c) || c == '\\' {
			return "", pos, false
		}
		if c == delim {
			// Must not be followed by another delim (e.g., closing ~~).
			if i+1 < n && s[i+1] == delim {
				return "", pos, false
			}
			if i == pos+1 {
				return "", pos, false
			}
			return s[pos+1 : i], i + 1, true
		}
		i++
	}
	return "", pos, false
}

func escapeAttrID(id string) string {
	var b strings.Builder
	for i := 0; i < len(id); i++ {
		c := id[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}
