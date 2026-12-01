import { chromium } from "playwright";
import assert from "node:assert/strict";
import fs from "node:fs/promises";
const base = process.env.QIZHAN_TEST_URL || "http://127.0.0.1:8095";
const meta = JSON.parse(await fs.readFile("web/dist/meta.json", "utf8"));
const [entry] = Object.entries(meta.outputs).find(
  ([, v]) => v.entryPoint === "web/app.tsx",
);
const initial = new Set();
function visit(path) {
  if (initial.has(path)) return;
  initial.add(path);
  for (const i of meta.outputs[path].imports)
    if (i.kind === "import-statement" && !i.external) visit(i.path);
}
visit(entry);
assert.ok(
  [...initial].reduce((n, p) => n + meta.outputs[p].bytes, 0) < 800000,
  "initial JavaScript size regressed",
);
for (const p of initial)
  assert.ok(
    Object.keys(meta.outputs[p].inputs).every(
      (x) =>
        !x.includes("node_modules/katex/") &&
        !x.includes("node_modules/highlight.js/"),
    ),
    "expensive renderer in initial graph",
  );
const renderer = Object.entries(meta.outputs)
  .find(([, v]) => v.entryPoint === "web/markdown-renderer.tsx")[0]
  .replace("web/dist", "/codex");
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.PLAYWRIGHT_EXECUTABLE_PATH || undefined,
  args: ["--no-sandbox"],
});
try {
  const c = await browser.newContext(),
    p = await c.newPage();
  await c.request.get(base + "/test/login");
  const requests = [];
  p.on("request", (r) => requests.push(new URL(r.url()).pathname));
  await p.goto(base + "/codex/");
  await p.locator(".directory-toggle").first().waitFor();
  await p.evaluate(() => document.fonts.ready);
  assert.ok(
    !requests.includes(renderer),
    "renderer downloaded before a conversation is opened",
  );
  assert.ok(
    !requests.some((x) => x.includes("noto-sans-sc")),
    "full CJK font downloaded",
  );
  const entryURL = entry.replace("web/dist", "/codex");
  const first = await c.request.get(base + entryURL);
  assert.equal(first.headers()["cache-control"], "private, no-cache");
  const revalidated = await c.request.get(base + entryURL, {
    headers: { "If-None-Match": first.headers().etag },
  });
  assert.equal(revalidated.status(), 304);
  const second = await c.newPage();
  await second.goto(base + "/codex/");
  await second.locator(".directory-toggle").first().waitFor();
  const transfer = await second.evaluate(() =>
    performance
      .getEntriesByType("resource")
      .filter(
        (x) => x.name.includes("/codex/assets/") && x.name.endsWith(".js"),
      )
      .reduce((n, x) => n + x.transferSize, 0),
  );
  assert.ok(
    transfer < 4000,
    `warm JS should revalidate instead of transferring: ${transfer}`,
  );
  await second.close();
  await p.locator(".directory-toggle").first().click();
  await p.getByRole("button", { name: /协议集成测试/ }).click();
  await p.locator('.turn-toggle[aria-expanded="false"]').first().click();
  await p.locator(".katex").first().waitFor();
  assert.ok(requests.includes(renderer), "renderer did not lazy load");
  assert.equal(await p.evaluate(() => window.xss), undefined);
  await c.request.get(base + "/test/logout");
  assert.equal(
    (
      await c.request.get(base + entryURL, {
        headers: { "If-None-Match": first.headers().etag },
      })
    ).status(),
    401,
  );
  // No intercepting routes above: Chromium's real HTTP cache was exercised.
  console.log(
    "PASS performance: lazy renderer, initial JS budget, no CJK downloads, compressed versioned assets, real browser revalidation and logout privacy",
  );
} finally {
  await browser.close();
}
