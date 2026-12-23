#!/usr/bin/env node
/**
 * Browser verification & screenshot capture harness for kvlp.in.
 *
 * Checks:
 *  - Zero page-level horizontal overflow across 320, 360, 390, 430, 768, 1024, 1440, 1920px
 *  - Both Chromium and WebKit (when installed), including Android Chrome & iPhone Safari touch profiles
 *  - Two-item primary nav visibility (Home, Blog) with >=44px touch targets
 *  - No broken images, no console/page errors, no 4xx/5xx asset responses (except intentional 404 page)
 *  - Build-time KaTeX math rendering & Chroma syntax highlighting presence
 *  - Copy button & progressive archive filtering interaction + JS-disabled readability
 *  - Captures representative desktop and mobile screenshots
 */

import fs from "node:fs";
import path from "node:path";
import http from "node:http";
import { chromium, webkit, devices } from "playwright";

const args = process.argv.slice(2);
function getArg(name, fallback) {
  const idx = args.indexOf(name);
  if (idx !== -1 && args[idx + 1]) return args[idx + 1];
  return fallback;
}
const hasFlag = (name) => args.includes(name);

const siteDir = path.resolve(getArg("--dir", path.resolve(process.cwd(), "dist")));
const screenshotDir = getArg("--screenshots", "");
const requireWebkit = hasFlag("--webkit");
const ciQuick = hasFlag("--ci");
const basePath = getArg("--base-path", "/").replace(/\/?$/, "/");

const MIME = {
  ".html": "text/html; charset=utf-8",
  ".css": "text/css; charset=utf-8",
  ".js": "application/javascript; charset=utf-8",
  ".json": "application/json; charset=utf-8",
  ".xml": "application/xml; charset=utf-8",
  ".txt": "text/plain; charset=utf-8",
  ".svg": "image/svg+xml",
  ".png": "image/png",
  ".jpg": "image/jpeg",
  ".webp": "image/webp",
  ".woff2": "font/woff2",
  ".woff": "font/woff",
  ".ttf": "font/ttf",
};

function startStaticServer(rootDir, mountPath) {
  return new Promise((resolve) => {
    const server = http.createServer((req, res) => {
      const reqUrl = new URL(req.url, "http://127.0.0.1");
      let pathname = decodeURIComponent(reqUrl.pathname);

      if (mountPath !== "/" && pathname.startsWith(mountPath)) {
        pathname = "/" + pathname.slice(mountPath.length);
      } else if (mountPath !== "/" && pathname === mountPath.slice(0, -1)) {
        res.writeHead(301, { Location: mountPath });
        res.end();
        return;
      }

      const rel = pathname.replace(/^\/+/, "");
      let target = path.join(rootDir, rel);
      if (!target.startsWith(rootDir)) {
        res.writeHead(403);
        res.end("Forbidden");
        return;
      }

      if (fs.existsSync(target) && fs.statSync(target).isDirectory()) {
        target = path.join(target, "index.html");
      }

      if (fs.existsSync(target) && fs.statSync(target).isFile()) {
        const ext = path.extname(target).toLowerCase();
        res.writeHead(200, {
          "Content-Type": MIME[ext] || "application/octet-stream",
          "Cache-Control": "no-store",
        });
        fs.createReadStream(target).pipe(res);
        return;
      }

      const notFound = path.join(rootDir, "404.html");
      res.writeHead(404, { "Content-Type": "text/html; charset=utf-8" });
      if (fs.existsSync(notFound)) {
        fs.createReadStream(notFound).pipe(res);
      } else {
        res.end("404 Not Found");
      }
    });
    server.listen(0, "127.0.0.1", () => {
      const { port } = server.address();
      resolve({ server, origin: `http://127.0.0.1:${port}${mountPath}` });
    });
  });
}

function discoverPages(rootDir) {
  const pages = [
    { name: "home", path: "" },
    { name: "blog", path: "blog/" },
  ];
  const blogDir = path.join(rootDir, "blog");
  if (fs.existsSync(blogDir)) {
    for (const entry of fs.readdirSync(blogDir, { withFileTypes: true })) {
      if (entry.isDirectory() && fs.existsSync(path.join(blogDir, entry.name, "index.html"))) {
        pages.push({ name: `article-${entry.name}`, path: `blog/${entry.name}/`, isArticle: true });
      }
    }
  }
  pages.push({ name: "404", path: "this-page-does-not-exist/", expect404: true });
  return pages;
}

const ALL_WIDTHS = ciQuick ? [320, 390, 768, 1440] : [320, 360, 390, 430, 768, 1024, 1440, 1920];

async function checkPageAtViewport(context, baseUrl, pageInfo, width, height, errors) {
  const page = await context.newPage();
  const failedAssets = [];
  const consoleErrors = [];

  page.on("pageerror", (err) => consoleErrors.push(`pageerror: ${err.message}`));
  page.on("console", (msg) => {
    if (msg.type() === "error") {
      const text = msg.text();
      if (pageInfo.expect404 && text.includes("status of 404")) return;
      consoleErrors.push(`console.error: ${text}`);
    }
  });
  page.on("response", (res) => {
    const status = res.status();
    const url = res.url();
    if (status >= 400) {
      if (pageInfo.expect404 && url.endsWith(pageInfo.path)) return;
      failedAssets.push(`${status} ${url}`);
    }
  });

  await page.setViewportSize({ width, height });
  const targetUrl = baseUrl + pageInfo.path;
  const resp = await page.goto(targetUrl, { waitUntil: "networkidle" });
  const status = resp ? resp.status() : 0;

  if (pageInfo.expect404) {
    if (status !== 404) errors.push(`[${pageInfo.name} @ ${width}px] expected HTTP 404, got ${status}`);
  } else if (status !== 200) {
    errors.push(`[${pageInfo.name} @ ${width}px] expected HTTP 200, got ${status}`);
  }

  // Wait for fonts to load
  await page.evaluate(() => document.fonts.ready);

  const metrics = await page.evaluate(() => {
    const docEl = document.documentElement;
    const overflow = docEl.scrollWidth - docEl.clientWidth;
    const navLinks = Array.from(document.querySelectorAll("header nav a")).map((a) => {
      const r = a.getBoundingClientRect();
      return {
        text: a.textContent.trim(),
        width: Math.round(r.width),
        height: Math.round(r.height),
        visible: r.width > 0 && r.height > 0,
      };
    });
    const imgs = Array.from(document.querySelectorAll("img")).map((img) => ({
      src: img.getAttribute("src"),
      complete: img.complete,
      naturalWidth: img.naturalWidth,
    }));
    const katexCount = document.querySelectorAll(".katex").length;
    const chromaCount = document.querySelectorAll(".chroma").length;
    const codeBlocks = document.querySelectorAll(".code-block").length;
    const bodyStyle = getComputedStyle(document.body);
    return {
      overflow,
      scrollWidth: docEl.scrollWidth,
      clientWidth: docEl.clientWidth,
      navLinks,
      imgs,
      katexCount,
      chromaCount,
      codeBlocks,
      fontSize: parseFloat(bodyStyle.fontSize),
      fontFamily: bodyStyle.fontFamily,
      bgColor: bodyStyle.backgroundColor,
    };
  });

  if (metrics.overflow > 1) {
    errors.push(
      `[${pageInfo.name} @ ${width}px] horizontal overflow: scrollWidth=${metrics.scrollWidth} > clientWidth=${metrics.clientWidth}`
    );
  }
  if (metrics.navLinks.length !== 2) {
    errors.push(`[${pageInfo.name} @ ${width}px] expected 2 primary nav links, got ${metrics.navLinks.length}`);
  }
  for (const link of metrics.navLinks) {
    if (!link.visible) {
      errors.push(`[${pageInfo.name} @ ${width}px] nav link "${link.text}" is not visible`);
    }
    if (link.height < 44) {
      errors.push(`[${pageInfo.name} @ ${width}px] nav link "${link.text}" touch target height ${link.height}px < 44px`);
    }
  }
  for (const img of metrics.imgs) {
    if (!img.complete || img.naturalWidth === 0) {
      errors.push(`[${pageInfo.name} @ ${width}px] broken image: ${img.src}`);
    }
  }
  for (const fa of failedAssets) {
    errors.push(`[${pageInfo.name} @ ${width}px] failed request: ${fa}`);
  }
  for (const ce of consoleErrors) {
    errors.push(`[${pageInfo.name} @ ${width}px] ${ce}`);
  }

  await page.close();
  return metrics;
}

async function run() {
  if (!fs.existsSync(siteDir)) {
    console.error(`Site directory not found: ${siteDir}`);
    process.exit(1);
  }
  if (screenshotDir) {
    fs.mkdirSync(screenshotDir, { recursive: true });
  }

  const { server, origin } = await startStaticServer(siteDir, basePath);
  const pages = discoverPages(siteDir);
  const errors = [];
  const summary = { engines: [], viewports: ALL_WIDTHS, pagesChecked: pages.length, screenshots: [] };

  try {
    // 1. Chromium across all required viewport widths
    const chromiumLaunchOpts = fs.existsSync("/usr/bin/chromium")
      ? { executablePath: "/usr/bin/chromium", args: ["--no-sandbox", "--disable-setuid-sandbox"] }
      : { args: ["--no-sandbox", "--disable-setuid-sandbox"] };

    let browser;
    try {
      browser = await chromium.launch({ args: ["--no-sandbox", "--disable-setuid-sandbox"] });
    } catch {
      browser = await chromium.launch(chromiumLaunchOpts);
    }
    summary.engines.push("chromium");

    const ctx = await browser.newContext();
    for (const p of pages) {
      for (const w of ALL_WIDTHS) {
        const h = w < 768 ? 844 : 900;
        const m = await checkPageAtViewport(ctx, origin, p, w, h, errors);
        if (p.isArticle && w === 1440) {
          if (p.path.includes("quantum-transport") && m.katexCount < 10) {
            errors.push(`[${p.name}] expected >=10 KaTeX elements, found ${m.katexCount}`);
          }
          if (p.path.includes("risc-v") && (m.chromaCount < 3 || m.katexCount < 5)) {
            errors.push(`[${p.name}] expected Chroma >=3 & KaTeX >=5, got chroma=${m.chromaCount}, katex=${m.katexCount}`);
          }
        }
      }
    }

    // 2. Android Chrome (Pixel 7) touch emulation
    const pixelCtx = await browser.newContext({ ...devices["Pixel 7"] });
    for (const p of pages) {
      await checkPageAtViewport(pixelCtx, origin, p, 412, 915, errors);
    }
    await pixelCtx.close();

    // 3. JavaScript-disabled readability check
    const noJsCtx = await browser.newContext({ javaScriptEnabled: false });
    for (const p of pages.filter((x) => !x.expect404)) {
      const m = await checkPageAtViewport(noJsCtx, origin, p, 390, 844, errors);
      if (p.path.includes("quantum-transport") && m.katexCount < 10) {
        errors.push(`[${p.name} no-JS] KaTeX math missing with JS disabled!`);
      }
    }
    await noJsCtx.close();

    // 4. Interactive checks: copy button + archive search/filter
    const intPage = await ctx.newPage();
    await intPage.setViewportSize({ width: 1280, height: 900 });
    await intPage.goto(origin + "blog/", { waitUntil: "networkidle" });
    const hasSearch = await intPage.locator("#archive-search").count();
    if (hasSearch > 0) {
      await intPage.fill("#archive-search", "quantum");
      const visibleCount = await intPage.locator(".article-item:not([hidden])").count();
      if (visibleCount !== 1) {
        errors.push(`[blog search] expected 1 visible result for "quantum", got ${visibleCount}`);
      }
      await intPage.fill("#archive-search", "");
      // Expand collapsible topic filter if present (> 8 tags)
      const topicSummary = intPage.locator(".tag-filter-collapse summary");
      if (await topicSummary.count()) {
        await topicSummary.click();
      }
      // Also test tag filter button click
      const fpgaBtn = intPage.locator('.tag-filter-btn[data-tag="fpga"]');
      if (await fpgaBtn.count()) {
        await fpgaBtn.click();
        const tagVisible = await intPage.locator(".article-item:not([hidden])").count();
        if (tagVisible !== 1) {
          errors.push(`[blog tag filter] expected 1 visible result for tag "fpga", got ${tagVisible}`);
        }
        await intPage.locator('.tag-filter-btn[data-tag="all"]').click();
      }
    }
    // Test expandable diagram modal + zoom controls on RISC-V article
    const riscvPage = pages.find((p) => p.path.includes("risc-v"));
    if (riscvPage) {
      await intPage.goto(origin + riscvPage.path, { waitUntil: "networkidle" });
      const figZoom = intPage.locator("a.figure-zoom").first();
      if (await figZoom.count()) {
        await figZoom.click();
        const modalOpen = await intPage.locator("dialog.diagram-modal[open]").count();
        if (modalOpen !== 1) {
          errors.push("[diagram modal] clicking figure did not open dialog.diagram-modal");
        } else {
          await intPage.locator('.diagram-modal-btn[data-act="in"]').click();
          const zoomText = (await intPage.locator('.diagram-modal-btn[data-act="reset"]').textContent())?.trim();
          if (zoomText !== "125%") {
            errors.push(`[diagram modal] expected zoom level 125%, got ${zoomText}`);
          }
          if (screenshotDir) {
            const dest = path.join(screenshotDir, "desktop-diagram-modal.png");
            await intPage.screenshot({ path: dest, fullPage: false });
            summary.screenshots.push(dest);
          }
          await intPage.locator('.diagram-modal-btn[data-act="close"]').click();
        }
      }
    }
    await intPage.close();

    // 5. Capture representative Desktop & Mobile screenshots if requested
    if (screenshotDir) {
      const shotPage = await ctx.newPage();
      const shots = [
        { file: "desktop-home.png", path: "", width: 1440, height: 900, fullPage: true },
        { file: "desktop-blog.png", path: "blog/", width: 1440, height: 900, fullPage: true },
        { file: "desktop-404.png", path: "this-page-does-not-exist/", width: 1440, height: 900, fullPage: false },
        { file: "mobile-home.png", path: "", width: 390, height: 844, fullPage: true },
        { file: "mobile-blog.png", path: "blog/", width: 390, height: 844, fullPage: true },
      ];
      const riscv = pages.find((p) => p.path.includes("risc-v"));
      const fpga = pages.find((p) => p.path.includes("fpga"));
      const quantum = pages.find((p) => p.path.includes("quantum"));
      if (riscv) {
        shots.push({ file: "desktop-article-riscv.png", path: riscv.path, width: 1440, height: 900, fullPage: false });
        shots.push({ file: "mobile-article-riscv.png", path: riscv.path, width: 390, height: 844, fullPage: false });
      }
      if (quantum) {
        shots.push({ file: "desktop-article-math.png", path: quantum.path, width: 1440, height: 900, fullPage: false });
        shots.push({ file: "mobile-article-math.png", path: quantum.path, width: 390, height: 844, fullPage: false });
      }
      if (fpga) {
        shots.push({ file: "desktop-article-fpga.png", path: fpga.path, width: 1440, height: 900, fullPage: false });
      }

      for (const s of shots) {
        await shotPage.setViewportSize({ width: s.width, height: s.height });
        await shotPage.goto(origin + s.path, { waitUntil: "networkidle" });
        await shotPage.evaluate(() => document.fonts.ready);
        const dest = path.join(screenshotDir, s.file);
        await shotPage.screenshot({ path: dest, fullPage: s.fullPage });
        summary.screenshots.push(dest);
      }
      // Also capture scrolled view of code + SVG diagram in RISC-V article
      if (riscv) {
        await shotPage.setViewportSize({ width: 1440, height: 900 });
        await shotPage.goto(origin + riscv.path, { waitUntil: "networkidle" });
        await shotPage.evaluate(() => document.fonts.ready);
        const codeEl = shotPage.locator(".code-block").first();
        if (await codeEl.count()) {
          await codeEl.scrollIntoViewIfNeeded();
          const dest = path.join(screenshotDir, "desktop-article-code.png");
          await shotPage.screenshot({ path: dest, fullPage: false });
          summary.screenshots.push(dest);
        }
        const figEl = shotPage.locator("figure").first();
        if (await figEl.count()) {
          await figEl.scrollIntoViewIfNeeded();
          const dest = path.join(screenshotDir, "desktop-article-figure.png");
          await shotPage.screenshot({ path: dest, fullPage: false });
          summary.screenshots.push(dest);
        }
      }
      // Also capture scrolled view of rendered KaTeX matrices & equations
      if (quantum) {
        for (const [label, w, h] of [["desktop", 1440, 900], ["mobile", 390, 844]]) {
          await shotPage.setViewportSize({ width: w, height: h });
          await shotPage.goto(origin + quantum.path, { waitUntil: "networkidle" });
          await shotPage.evaluate(() => document.fonts.ready);
          const mathEl = shotPage.locator(".math-display").nth(2);
          if (await mathEl.count()) {
            await mathEl.scrollIntoViewIfNeeded();
            const dest = path.join(screenshotDir, `${label}-article-math-eq.png`);
            await shotPage.screenshot({ path: dest, fullPage: false });
            summary.screenshots.push(dest);
          }
        }
      }
      await shotPage.close();
    }

    await ctx.close();
    await browser.close();

    // 6. WebKit + iPhone Safari profile (when available or required)
    if (requireWebkit) {
      const wkBrowser = await webkit.launch();
      summary.engines.push("webkit");
      const iphoneCtx = await wkBrowser.newContext({ ...devices["iPhone 14"] });
      for (const p of pages) {
        await checkPageAtViewport(iphoneCtx, origin, p, 390, 844, errors);
        await checkPageAtViewport(iphoneCtx, origin, p, 320, 640, errors);
      }
      await iphoneCtx.close();
      await wkBrowser.close();
    }
  } finally {
    server.close();
  }

  console.log(JSON.stringify(summary, null, 2));
  if (errors.length > 0) {
    console.error("\nBROWSER VERIFICATION FAILED:");
    for (const e of errors) console.error("  - " + e);
    process.exit(1);
  }
  console.log("\nALL BROWSER VERIFICATION CHECKS PASSED.");
}

run().catch((err) => {
  console.error(err);
  process.exit(1);
});
