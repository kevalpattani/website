package publish

import (
	"bytes"
	"fmt"
	stdhtml "html"
	"regexp"
	"strings"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
)

var (
	// Matches Snoopy/gomarkdown code blocks: <pre><code>...</code></pre> or <pre><code class="language-...">...</code></pre>.
	// Does not match already-highlighted Chroma <pre tabindex="0" class="chroma"> blocks.
	codeBlockRe = regexp.MustCompile(`(?s)<pre><code(?:\s+class="language-([^"]*)")?>(.*?)</code></pre>`)

	riscvLexer = chroma.Coalesce(chroma.MustNewLexer(
		&chroma.Config{
			Name:      "RISC-V Assembly",
			Aliases:   []string{"riscv", "riscv-asm"},
			Filenames: []string{"*.s", "*.S"},
		},
		func() chroma.Rules {
			return chroma.Rules{
				"root": {
					{Pattern: `#[^\n]*`, Type: chroma.CommentSingle},
					{Pattern: `//[^\n]*`, Type: chroma.CommentSingle},
					{Pattern: `/\*[\s\S]*?\*/`, Type: chroma.CommentMultiline},
					{Pattern: `"(?:\\.|[^"\\])*"`, Type: chroma.LiteralStringDouble},
					{Pattern: `'(?:\\.|[^'\\])*'`, Type: chroma.LiteralStringSingle},
					// Assembler directives (.text, .globl, .word, etc.)
					{Pattern: `\.[A-Za-z_][A-Za-z0-9_.]*`, Type: chroma.NameDecorator},
					// Labels (loop:, _start:, 1:)
					{Pattern: `(?m)^[ \t]*[A-Za-z_.$0-9][A-Za-z0-9_.$]*:`, Type: chroma.NameLabel},
					// Registers (numeric x0-x31, f0-f31, ABI names, and common CSRs)
					{Pattern: `\b(?:zero|ra|sp|gp|tp|fp|x(?:3[01]|[12][0-9]|[0-9])|f(?:3[01]|[12][0-9]|[0-9])|t[0-6]|s(?:1[01]|[0-9])|a[0-7]|ft(?:1[01]|[0-9])|fs(?:1[01]|[0-9])|fa[0-7]|mstatus|misa|mie|mtvec|mscratch|mepc|mcause|mtval|mip|sstatus|sie|stvec|sscratch|sepc|scause|stval|sip|satp|cycle|time|instret|cycleh|timeh|instreth)\b`, Type: chroma.NameVariable},
					// RV32/RV64/M/A/F/D/Zicsr instructions & pseudo-instructions
					{Pattern: `\b(?:add|addi|addw|addiw|sub|subw|lui|auipc|xor|xori|or|ori|and|andi|sll|slli|sllw|slliw|srl|srli|srlw|srliw|sra|srai|sraw|sraiw|slt|slti|sltu|sltiu|lb|lh|lw|ld|lbu|lhu|lwu|sb|sh|sw|sd|beq|bne|blt|bge|bltu|bgeu|jal|jalr|fence|fence\.i|ecall|ebreak|mul|mulh|mulhsu|mulhu|mulw|div|divu|divw|divuw|rem|remu|remw|remuw|lr\.w|sc\.w|lr\.d|sc\.d|amoswap\.w|amoadd\.w|amoxor\.w|amoand\.w|amoor\.w|amomin\.w|amomax\.w|csrrw|csrrs|csrrc|csrrwi|csrrsi|csrrci|csrr|csrw|csrs|csrc|flw|fsw|fld|fsd|fadd\.s|fsub\.s|fmul\.s|fdiv\.s|fsqrt\.s|fmadd\.s|fadd\.d|fsub\.d|fmul\.d|fdiv\.d|nop|li|la|mv|not|neg|negw|seqz|snez|sltz|sgtz|beqz|bnez|blez|bgez|bltz|bgtz|bgt|ble|bgtu|bleu|j|jr|ret|call|tail|mret|sret|wfi)\b`, Type: chroma.Keyword},
					// Numeric literals
					{Pattern: `\b0[xX][0-9a-fA-F_]+\b`, Type: chroma.LiteralNumberHex},
					{Pattern: `\b0[bB][01_]+\b`, Type: chroma.LiteralNumberBin},
					{Pattern: `-?\b[0-9]+\b`, Type: chroma.LiteralNumberInteger},
					// Identifiers (symbol references, branch targets)
					{Pattern: `[A-Za-z_.$][A-Za-z0-9_.$]*`, Type: chroma.Name},
					{Pattern: `[(),:+\-*/%&|^~<>]`, Type: chroma.Punctuation},
					{Pattern: `\s+`, Type: chroma.TextWhitespace},
				},
			}
		},
	))

	bsvLexer = chroma.Coalesce(chroma.MustNewLexer(
		&chroma.Config{
			Name:      "Bluespec SystemVerilog",
			Aliases:   []string{"bsv", "bluespec"},
			Filenames: []string{"*.bsv"},
		},
		func() chroma.Rules {
			return chroma.Rules{
				"root": {
					{Pattern: `//[^\n]*`, Type: chroma.CommentSingle},
					{Pattern: `/\*[\s\S]*?\*/`, Type: chroma.CommentMultiline},
					{Pattern: `\(\*[\s\S]*?\*\)`, Type: chroma.NameDecorator},
					{Pattern: `"(?:\\.|[^"\\])*"`, Type: chroma.LiteralStringDouble},
					// Keywords
					{Pattern: `\b(?:package|endpackage|import|export|interface|endinterface|module|endmodule|rule|endrule|rules|endrules|method|endmethod|action|endaction|actionvalue|endactionvalue|function|endfunction|typedef|struct|enum|union|tagged|deriving|provisos|typeclass|endtypeclass|instance|endinstance|let|if|else|case|endcase|matches|match|for|while|begin|end|return|default|par|endpar|seq|endseq|noAction|when|clocked_by|reset_by|numeric|type|parameter|valueOf|fromInteger|pack|unpack|extend|zeroExtend|signExtend|truncate)\b`, Type: chroma.Keyword},
					// Built-in types & Prelude constructors
					{Pattern: `\b(?:Bit|UInt|Int|Bool|Integer|String|Real|Action|ActionValue|Reg|Wire|RWire|PulseWire|FIFO|FIFOF|Vector|List|Maybe|Either|Tuple2|Tuple3|Module|Clock|Reset|Rules|Empty|Client|Server|Get|Put|ReadOnly|WriteOnly|True|False|Valid|Invalid)\b`, Type: chroma.KeywordType},
					// Common module constructors (mkReg, mkFIFO, etc.)
					{Pattern: `\bmk[A-Z][A-Za-z0-9_]*\b`, Type: chroma.NameBuiltin},
					// System tasks ($display, $finish)
					{Pattern: `\$[A-Za-z_][A-Za-z0-9_]*`, Type: chroma.NameFunction},
					// Sized Verilog/BSV literals
					{Pattern: `\b[0-9]*'[sS]?[hH][0-9a-fA-F_xXzZ?]+\b`, Type: chroma.LiteralNumberHex},
					{Pattern: `\b[0-9]*'[sS]?[bB][01_xXzZ?]+\b`, Type: chroma.LiteralNumberBin},
					{Pattern: `\b[0-9]*'[sS]?[dD][0-9_]+\b`, Type: chroma.LiteralNumberInteger},
					{Pattern: `\b0[xX][0-9a-fA-F_]+\b`, Type: chroma.LiteralNumberHex},
					{Pattern: `\b[0-9][0-9_]*\b`, Type: chroma.LiteralNumberInteger},
					// Operators & punctuation
					{Pattern: `<=|>=|==|!=|&&|\|\||<-|->|<<|>>|::|[+\-*/%&|^~!?:=<>\[\](){},.;@#]`, Type: chroma.Operator},
					{Pattern: `[A-Za-z_][A-Za-z0-9_]*`, Type: chroma.Name},
					{Pattern: `\s+`, Type: chroma.TextWhitespace},
				},
			}
		},
	))
)

// HighlightCodeBlocks finds Markdown-rendered <pre><code>...</code></pre> blocks in htmlStr,
// highlights them at build time using Chroma CSS classes, and wraps each block in the site's
// .code-block / .code-header / .code-body structure.
func HighlightCodeBlocks(htmlStr string) (string, error) {
	var firstErr error
	out := codeBlockRe.ReplaceAllStringFunc(htmlStr, func(match string) string {
		if firstErr != nil {
			return match
		}
		sub := codeBlockRe.FindStringSubmatch(match)
		if len(sub) != 3 {
			return match
		}

		rawInfo := strings.TrimSpace(sub[1])
		rawCode := stdhtml.UnescapeString(sub[2])
		// Trim a single trailing newline emitted by gomarkdown to avoid blank trailing lines.
		rawCode = strings.TrimSuffix(rawCode, "\n")

		lang, linenos := parseCodeInfo(rawInfo)
		lexer, label := resolveLexerAndLabel(lang)

		highlighted, err := renderChromaHTML(rawCode, lexer, linenos)
		if err != nil {
			firstErr = err
			return match
		}

		var b strings.Builder
		b.WriteString(`<div class="code-block">`)
		b.WriteString(`<div class="code-header">`)
		b.WriteString(`<span class="code-lang">`)
		b.WriteString(stdhtml.EscapeString(label))
		b.WriteString(`</span>`)
		b.WriteString(`<button type="button" class="code-copy" aria-label="Copy code">Copy</button>`)
		b.WriteString(`</div>`)
		b.WriteString(`<div class="code-body">`)
		b.WriteString(highlighted)
		b.WriteString(`</div>`)
		b.WriteString(`</div>`)
		return b.String()
	})
	if firstErr != nil {
		return "", firstErr
	}
	return out, nil
}

func parseCodeInfo(info string) (lang string, linenos bool) {
	info = strings.TrimSpace(info)
	if info == "" {
		return "", false
	}
	parts := strings.Split(info, ":")
	lang = strings.ToLower(strings.TrimSpace(parts[0]))
	for _, opt := range parts[1:] {
		opt = strings.ToLower(strings.TrimSpace(opt))
		if opt == "linenos" || opt == "linenrs" || opt == "lines" {
			linenos = true
		}
	}
	return lang, linenos
}

func resolveLexerAndLabel(lang string) (chroma.Lexer, string) {
	var lexer chroma.Lexer
	var label string

	switch lang {
	case "verilog", "v":
		lexer = lexers.Get("verilog")
		label = "Verilog"
	case "systemverilog", "sv":
		lexer = lexers.Get("systemverilog")
		label = "SystemVerilog"
	case "vhdl":
		lexer = lexers.Get("vhdl")
		label = "VHDL"
	case "bsv", "bluespec":
		lexer = bsvLexer
		label = "BSV"
	case "riscv", "riscv-asm", "asm", "assembly":
		lexer = riscvLexer
		label = "RISC-V"
	case "c":
		lexer = lexers.Get("c")
		label = "C"
	case "cpp", "c++", "cxx":
		lexer = lexers.Get("cpp")
		label = "C++"
	case "python", "py":
		lexer = lexers.Get("python")
		label = "Python"
	case "rust", "rs":
		lexer = lexers.Get("rust")
		label = "Rust"
	case "go", "golang":
		lexer = lexers.Get("go")
		label = "Go"
	case "bash", "sh", "shell", "zsh":
		lexer = lexers.Get("bash")
		label = "Bash"
	case "tcl":
		lexer = lexers.Get("tcl")
		label = "Tcl"
	case "sdc":
		lexer = lexers.Get("tcl")
		label = "SDC"
	case "makefile", "make", "mk":
		lexer = lexers.Get("makefile")
		label = "Makefile"
	case "json":
		lexer = lexers.Get("json")
		label = "JSON"
	case "yaml", "yml":
		lexer = lexers.Get("yaml")
		label = "YAML"
	case "markdown", "md":
		lexer = lexers.Get("markdown")
		label = "Markdown"
	case "", "text", "txt", "plain", "plaintext":
		lexer = lexers.Fallback
		label = "Text"
	default:
		lexer = lexers.Get(lang)
		if lexer == nil {
			lexer = lexers.Fallback
		}
		label = lang
	}

	if lexer == nil {
		lexer = lexers.Fallback
	}
	return chroma.Coalesce(lexer), label
}

func renderChromaHTML(code string, lexer chroma.Lexer, linenos bool) (string, error) {
	opts := []chromahtml.Option{
		chromahtml.WithClasses(true),
		chromahtml.PreventSurroundingPre(false),
	}
	if linenos {
		opts = append(opts,
			chromahtml.WithLineNumbers(true),
			chromahtml.LineNumbersInTable(true),
		)
	}

	formatter := chromahtml.New(opts...)
	iterator, err := lexer.Tokenise(nil, code)
	if err != nil {
		return "", fmt.Errorf("tokenize code block: %w", err)
	}

	var buf bytes.Buffer
	if err := formatter.Format(&buf, styles.Fallback, iterator); err != nil {
		return "", fmt.Errorf("format code block: %w", err)
	}
	return buf.String(), nil
}
