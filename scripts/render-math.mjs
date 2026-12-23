#!/usr/bin/env node
/**
 * Build-time batched KaTeX math renderer for kvlp.in.
 *
 * Reads a JSON array from stdin:
 *   [{"placeholder": "SITEGENMATHINLINE0END", "expr": "E = mc^2", "display": false}, ...]
 *
 * Writes a JSON object to stdout:
 *   {"SITEGENMATHINLINE0END": "<span class=\"katex\">...</span>", ...}
 *
 * Fails loudly (non-zero exit, clear message on stderr) on any LaTeX syntax error.
 */

import katex from "katex";

async function readStdin() {
  const chunks = [];
  for await (const chunk of process.stdin) {
    chunks.push(chunk);
  }
  return Buffer.concat(chunks).toString("utf8");
}

async function main() {
  const raw = (await readStdin()).trim();
  if (raw === "") {
    process.stdout.write("{}\n");
    return;
  }

  let items;
  try {
    items = JSON.parse(raw);
  } catch (err) {
    process.stderr.write(`render-math: invalid JSON input: ${err.message}\n`);
    process.exit(1);
  }

  if (!Array.isArray(items)) {
    process.stderr.write("render-math: expected a JSON array of math expressions\n");
    process.exit(1);
  }

  const output = Object.create(null);

  for (let i = 0; i < items.length; i++) {
    const item = items[i];
    if (!item || typeof item.placeholder !== "string" || typeof item.expr !== "string") {
      process.stderr.write(
        `render-math: invalid item at index ${i}: expected {placeholder: string, expr: string, display: boolean}\n`
      );
      process.exit(1);
    }

    if (Object.prototype.hasOwnProperty.call(output, item.placeholder)) {
      process.stderr.write(`render-math: duplicate math placeholder detected: ${item.placeholder}\n`);
      process.exit(1);
    }

    const displayMode = Boolean(item.display);
    try {
      output[item.placeholder] = katex.renderToString(item.expr, {
        displayMode,
        throwOnError: true,
        strict: "warn",
        trust: false,
      });
    } catch (err) {
      const mode = displayMode ? "display" : "inline";
      process.stderr.write(
        `render-math: KaTeX failed to render ${mode} expression (${item.placeholder}):\n` +
          `  Expression: ${item.expr}\n` +
          `  Error: ${err && err.message ? err.message : String(err)}\n`
      );
      process.exit(1);
    }
  }

  process.stdout.write(JSON.stringify(output) + "\n");
}

main().catch((err) => {
  process.stderr.write(`render-math: unexpected error: ${err && err.stack ? err.stack : String(err)}\n`);
  process.exit(1);
});
