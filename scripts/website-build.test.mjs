import assert from "node:assert/strict";
import { cp, mkdtemp, readFile, rm, stat } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import test from "node:test";
import { pathToFileURL } from "node:url";
import { buildWebsite } from "./website-build.mjs";
import { syncWebsiteRelease } from "./website-release.mjs";
import { packageFiles } from "../website/release.mjs";

const REPO_ROOT = new URL("../", import.meta.url);

const EXPECTED_PAGES = [
  "index.html",
  "en/index.html",
  "download/index.html",
  "en/download/index.html",
  "docs/index.html",
  "docs/install/index.html",
  "docs/networking/index.html",
  "docs/updates/index.html",
  "docs/security/index.html",
  "docs/robots/index.html",
  "docs/building/index.html",
  "en/docs/index.html",
  "en/docs/install/index.html",
  "en/docs/networking/index.html",
  "en/docs/updates/index.html",
  "en/docs/security/index.html",
  "en/docs/robots/index.html",
  "en/docs/building/index.html",
  "changelog/index.html",
  "en/changelog/index.html",
  "compatibility/index.html",
  "en/compatibility/index.html",
];

function mockRelease(version = "0.9.9") {
  const tag = `v${version}`;
  return {
    tag_name: tag,
    html_url: `https://github.com/Ezreal-byte/GoIM/releases/tag/${tag}`,
    draft: false,
    prerelease: false,
    assets: packageFiles.map((file) => ({
      name: `GoIM_${version}_${file}`,
      browser_download_url: `https://github.com/Ezreal-byte/GoIM/releases/download/${tag}/GoIM_${version}_${file}`,
    })),
  };
}

test("website-build generates all 22 bilingual in-site pages with relative in-site navigation", async () => {
  const dir = await mkdtemp(join(tmpdir(), "goim-website-build-"));
  try {
    await cp(new URL("website/", REPO_ROOT), join(dir, "website"), { recursive: true });
    await cp(new URL("docs/releases/", REPO_ROOT), join(dir, "docs", "releases"), { recursive: true });
    const tempRoot = pathToFileURL(dir + "/");

    const first = await buildWebsite(tempRoot);
    assert.equal(first.written.length, EXPECTED_PAGES.length);
    assert.ok(first.releases >= 30, `expected at least 30 stable releases, got ${first.releases}`);

    for (const rel of EXPECTED_PAGES) {
      const html = await readFile(join(dir, "website", rel), "utf8");
      const navMatch = html.match(/<nav class="nav-links"[\s\S]*?<\/nav>/);
      assert.ok(navMatch, `missing top nav in ${rel}`);
      const hrefs = [...navMatch[0].matchAll(/href="([^"]+)"/g)].map((m) => m[1]);
      assert.equal(hrefs.length, 4, `expected 4 nav links in ${rel}`);
      for (const href of hrefs) {
        assert.ok(!href.includes("github.com"), `top nav link in ${rel} should stay in-site: ${href}`);
        assert.ok(!href.startsWith("/"), `top nav link in ${rel} must be relative for subpath deploys: ${href}`);
      }
    }

    const changelogZh = await readFile(join(dir, "website/changelog/index.html"), "utf8");
    assert.match(changelogZh, /id="v0-3-6"/);
    assert.match(changelogZh, /id="v0-3-6-downloads"/);
    assert.match(changelogZh, /GoIM_0\.3\.6_windows_amd64-Setup\.exe/);
    assert.match(changelogZh, /GoIM_0\.1\.0_windows_amd64\.zip/);
    assert.doesNotMatch(changelogZh, /GoIM_0\.1\.0_windows_amd64-Setup\.exe/);
    assert.doesNotMatch(changelogZh, /GoIM_0\.2\.22_windows_amd64-Setup\.exe/);
    assert.doesNotMatch(changelogZh, /-beta|-preview/);

    // Syncing a release and re-running buildWebsite must stay compatible and idempotent.
    const siteRoot = new URL("website/", tempRoot);
    await syncWebsiteRelease(siteRoot, mockRelease("0.9.9"));
    const second = await buildWebsite(tempRoot);
    assert.equal(second.written.length, EXPECTED_PAGES.length);

    const dlZh = await readFile(join(dir, "website/download/index.html"), "utf8");
    assert.match(dlZh, /GoIM_0\.9\.9_windows_amd64-Setup\.exe/);
    assert.match(dlZh, /href="\.\.\/changelog\/"/);
    assert.match(await readFile(join(dir, "website/index.html"), "utf8"), /GoIM v0\.9\.9/);

    const robotsZh = await readFile(join(dir, "website/docs/robots/index.html"), "utf8");
    assert.match(robotsZh, /\/api\/v1\/robot\/send/);
    assert.match(robotsZh, /47843/);
    assert.match(robotsZh, /HMAC-SHA256/);
    assert.match(robotsZh, /actionCard/);
    assert.match(robotsZh, /X-GoIM-Body-SHA256/);
    assert.match(robotsZh, /\.\.\/\.\.\/assets\/screenshots\/robot-modal\.png/);

    const robotsEn = await readFile(join(dir, "website/en/docs/robots/index.html"), "utf8");
    assert.match(robotsEn, /\/api\/v1\/robot\/send/);
    assert.match(robotsEn, /Group Robot Webhook API/);
    assert.match(robotsEn, /\.\.\/\.\.\/\.\.\/assets\/screenshots\/robot-cards\.png/);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
});

test("clean builds retain product tours, community sources and subpath references", async (t) => {
  const dir = await mkdtemp(join(tmpdir(), "goim-website-pages-"));
  t.after(() => rm(dir, { recursive: true, force: true }));
  const root = pathToFileURL(dir + "/");
  const output = new URL("website/", root);
  await cp(new URL("docs/releases/", REPO_ROOT), new URL("docs/releases/", root), { recursive: true });
  const { written } = await buildWebsite(root);
  const pages = new Map();
  for (const file of written) {
    const html = await readFile(new URL(file, output), "utf8");
    const ids = [...html.matchAll(/\sid="([^"]+)"/g)].map(match => match[1]);
    assert.equal(ids.length, new Set(ids).size, `Duplicate id in ${file}`);
    assert.equal(html.match(/data-keywords=/g)?.length, 10, file);
    assert.equal(html.match(/<h1\b/g)?.length, 1, file);
    assert.match(html, /rel="alternate" hreflang="zh-CN"/);
    assert.match(html, /rel="alternate" hreflang="en"/);
    pages.set(file.slice(0, -"index.html".length), html);
  }

  const base = new URL("https://example.org/apps/goim/");
  const files = new Set();
  const assets = new URL("website/", REPO_ROOT);
  const icons = await readFile(new URL("assets/icons.svg", assets), "utf8");
  let checked = 0;
  for (const [route, html] of pages) {
    for (const [, ref] of html.matchAll(/\s(?:href|src)="([^"]+)"/g)) {
      if (/^(https?:|mailto:)/.test(ref)) continue;
      const url = new URL(ref, new URL(route, base));
      const hint = `${route} → ${ref}`;
      assert.ok(url.href.startsWith(base.href), hint);
      const path = url.pathname.slice(base.pathname.length);
      if (!pages.has(path)) files.add(path);
      if (url.hash) {
        const source = path === "assets/icons.svg" ? icons : pages.get(path);
        assert.ok(source?.includes(`id="${url.hash.slice(1)}"`), hint);
      }
      checked++;
    }
  }
  for (const file of files) assert.ok((await stat(new URL(file, assets))).isFile(), file);
  t.diagnostic(`${checked} local references across ${pages.size} pages`);

  for (const lang of ["", "en/"]) {
    const home = pages.get(lang);
    assert.equal(home.match(/data-caption=/g)?.length, 6);
    assert.equal(home.match(/aria-describedby="detail-/g)?.length, 6);
    assert.equal(home.match(/<details id=/g)?.length, 8);
    for (const name of ["chat-dark", "robot-cards", "lan-share-directory", "print-sharing", "localsend"]) {
      assert.ok(home.includes(`id="screen-${name}"`) && home.includes(`screenshots/${name}.png`), name);
    }
    const quotes = [...home.matchAll(/<blockquote cite="([^"]+)">[^<]+<\/blockquote>\s*<figcaption><a href="([^"]+)"/g)];
    assert.equal(quotes.length, 9);
    assert.equal(new Set(quotes.map(([, url]) => url)).size, quotes.length);
    for (const [, source, link] of quotes) {
      assert.match(source, /^https:\/\/linux\.do\/t\/topic\/3224616\/\d+$/);
      assert.equal(link, source);
    }
  }
});
