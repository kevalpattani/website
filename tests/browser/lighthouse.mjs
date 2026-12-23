#!/usr/bin/env node
/**
 * Measures real Lighthouse scores (Performance, Accessibility, Best Practices, SEO)
 * against a local gzip-enabled static server mirroring Nginx production headers.
 * Audits both Desktop (official desktop preset) and Mobile (simulated 4G) profiles.
 */

import fs from "node:fs";
import path from "node:path";
import http from "node:http";
import zlib from "node:zlib";
import lighthouse from "lighthouse";
import { chromium } from "playwright";

const args = process.argv.slice(2);
function getArg(name, fallback) {
  const idx = args.indexOf(name);
  if (idx !== -1 && args[idx + 1]) return args[idx + 1];
  return fallback;
}

const siteDir = path.resolve(getArg("--dir", path.resolve(process.cwd(), "dist")));
const pathsToAudit = (getArg("--paths", "/,/blog/") || "/,/blog/").split(",");

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "application/javascript; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".xml": "application/xml; charset=utf-8",
  ".txt": "text/plain; charset=utf-8",
  ".svg": "image/svg+xml",
  ".woff2": "font/woff2",
};

const COMPRESSIBLE = new Set([".html", ".css", ".js", ".json", ".xml", ".txt", ".svg"]);

function startServer(rootDir) {
  return new Promise((resolve) => {
    const server = http.createServer((req, res) => {
      const reqUrl = new URL(req.url, "http://127.0.0.1");
      let rel = decodeURIComponent(reqUrl.pathname).replace(/^\/+/, "");
      let target = path.join(rootDir, rel);
      if (fs.existsSync(target) && fs.statSync(target).isDirectory()) {
        target = path.join(target, "index.html");
      }
      if (fs.existsSync(target) && fs.statSync(target).isFile()) {
        const ext = path.extname(target).toLowerCase();
        const headers = { "Content-Type": MIME[ext] || "application/octet-stream" };
        if (ext === ".woff2") {
          headers["Cache-Control"] = "public, max-age=31536000, immutable";
        } else if (ext === ".css" || ext === ".js" || ext === ".svg") {
          headers["Cache-Control"] = "public, max-age=86400, must-revalidate";
        } else {
          headers["Cache-Control"] = "public, max-age=0, must-revalidate";
        }
        const acceptEncoding = req.headers["accept-encoding"] || "";
        if (COMPRESSIBLE.has(ext) && acceptEncoding.includes("gzip")) {
          headers["Content-Encoding"] = "gzip";
          res.writeHead(200, headers);
          fs.createReadStream(target).pipe(zlib.createGzip()).pipe(res);
          return;
        }
        res.writeHead(200, headers);
        fs.createReadStream(target).pipe(res);
        return;
      }
      res.writeHead(404, { "Content-Type": "text/html; charset=utf-8" });
      const nf = path.join(rootDir, "404.html");
      if (fs.existsSync(nf)) fs.createReadStream(nf).pipe(res);
      else res.end("404");
    });
    server.listen(0, "127.0.0.1", () => {
      resolve({ server, port: server.address().port });
    });
  });
}

async function runProfile(port, p, profile) {
  const url = `http://127.0.0.1:${port}${p}`;
  const isDesktop = profile === "desktop";
  const config = isDesktop
    ? {
        extends: "lighthouse:default",
        settings: {
          onlyCategories: ["performance", "accessibility", "best-practices", "seo"],
          formFactor: "desktop",
          throttling: {
            rttMs: 40,
            throughputKbps: 10 * 1024,
            cpuSlowdownMultiplier: 1,
            requestLatencyMs: 0,
            downloadThroughputKbps: 0,
            uploadThroughputKbps: 0,
          },
          screenEmulation: { mobile: false, width: 1350, height: 940, deviceScaleFactor: 1, disabled: false },
        },
      }
    : {
        extends: "lighthouse:default",
        settings: {
          onlyCategories: ["performance", "accessibility", "best-practices", "seo"],
          formFactor: "mobile",
        },
      };

  const runnerResult = await lighthouse(url, { port: globalThis._debugPort, output: "json", logLevel: "error" }, config);
  const cats = runnerResult.lhr.categories;
  const scores = {
    path: p,
    profile,
    performance: Math.round(cats.performance.score * 100),
    accessibility: Math.round(cats.accessibility.score * 100),
    bestPractices: Math.round(cats["best-practices"].score * 100),
    seo: Math.round(cats.seo.score * 100),
    cls: runnerResult.lhr.audits["cumulative-layout-shift"]?.displayValue,
    lcp: runnerResult.lhr.audits["largest-contentful-paint"]?.displayValue,
    fcp: runnerResult.lhr.audits["first-contentful-paint"]?.displayValue,
  };
  return scores;
}

async function main() {
  const { server, port } = await startServer(siteDir);
  const debugPort = 9222 + Math.floor(Math.random() * 500);
  globalThis._debugPort = debugPort;
  const launchOpts = {
    headless: true,
    args: [`--remote-debugging-port=${debugPort}`, "--no-sandbox", "--disable-setuid-sandbox", "--disable-gpu"],
  };
  if (fs.existsSync("/usr/bin/chromium")) {
    launchOpts.executablePath = "/usr/bin/chromium";
  }

  const browser = await chromium.launch(launchOpts);
  const results = [];
  try {
    for (const p of pathsToAudit) {
      results.push(await runProfile(port, p, "desktop"));
      results.push(await runProfile(port, p, "mobile"));
    }
  } finally {
    await browser.close();
    server.close();
  }
  console.log(JSON.stringify(results, null, 2));
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
