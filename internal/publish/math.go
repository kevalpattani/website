package publish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// RenderMathBatch renders a batch of extracted LaTeX math expressions in a single Node/KaTeX
// invocation via scripts/render-math.mjs. If exprs is empty, Node is not spawned.
func RenderMathBatch(repoRoot string, exprs []MathExpr) (map[string]string, error) {
	if len(exprs) == 0 {
		return map[string]string{}, nil
	}

	payload, err := json.Marshal(exprs)
	if err != nil {
		return nil, fmt.Errorf("marshal math batch: %w", err)
	}

	scriptPath := filepath.Join(repoRoot, "scripts", "render-math.mjs")
	cmd := exec.Command("node", scriptPath)
	cmd.Stdin = bytes.NewReader(payload)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("render math batch failed: %w\n%s", err, errMsg)
		}
		return nil, fmt.Errorf("render math batch failed: %w", err)
	}

	var rendered map[string]string
	if err := json.Unmarshal(stdout.Bytes(), &rendered); err != nil {
		return nil, fmt.Errorf("decode render-math output: %w (stderr: %s)", err, strings.TrimSpace(stderr.String()))
	}

	displaySet := make(map[string]bool, len(exprs))
	for _, e := range exprs {
		if e.Display {
			displaySet[e.Placeholder] = true
		}
	}

	for ph, htmlFrag := range rendered {
		if displaySet[ph] {
			trimmed := strings.TrimSpace(htmlFrag)
			if !strings.HasPrefix(trimmed, `<div class="math-display">`) {
				rendered[ph] = `<div class="math-display">` + htmlFrag + `</div>`
			}
		}
	}

	return rendered, nil
}
