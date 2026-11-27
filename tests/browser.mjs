import { chromium } from "playwright";
import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { mkdir } from "node:fs/promises";
const base = process.env.QIZHAN_TEST_URL || "http://127.0.0.1:8095";
function totp() {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  let bits = "";
  for (const c of "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP")
    bits += alphabet.indexOf(c).toString(2).padStart(5, "0");
  const key = Buffer.from(bits.match(/.{8}/g).map((x) => parseInt(x, 2)));
  const step = Buffer.alloc(8);
  step.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)));
  const h = createHmac("sha1", key).update(step).digest();
  return String((h.readUInt32BE(h[19] & 15) & 0x7fffffff) % 1000000).padStart(
    6,
    "0",
  );
}
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.PLAYWRIGHT_EXECUTABLE_PATH || undefined,
  args: ["--no-sandbox"],
});
try {
  const context = await browser.newContext({
    viewport: { width: 1440, height: 1050 },
  });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  assert.equal(
    (await context.request.get(base + "/codex/api/devices")).status(),
    401,
  );
  await context.request.get(base + "/test/login");
  await page.goto(base + "/codex/");
  await page.getByRole("button", { name: /协议集成测试/ }).waitFor();
  await page.getByRole("button", { name: /协议集成测试/ }).click();
  await page.getByText("本机测试会话", { exact: true }).waitFor();
  assert.equal((await page.locator(".katex").count()) > 0, true);
  assert.equal((await page.locator("pre code").count()) > 0, true);
  assert.equal(await page.evaluate(() => window.xss), undefined);
  assert.equal(
    await page.getByRole("button", { name: "发送", exact: true }).isDisabled(),
    true,
  );
  const bg = await page
    .locator("body")
    .evaluate(
      (el) => getComputedStyle(document.documentElement).backgroundColor,
    );
  assert.notEqual(bg, "rgba(0, 0, 0, 0)");
  assert.notEqual(bg, "rgb(255, 255, 255)");
  await page.getByRole("button", { name: "只读模式", exact: true }).click();
  await page.getByRole("textbox", { name: "动态验证码" }).fill(totp());
  await page.getByRole("button", { name: "解锁远程控制", exact: true }).click();
  await page.getByRole("button", { name: "立即锁定控制" }).waitFor();
  await page.keyboard.press("Escape");
  // Library modal may use its own close label; close by exact accessible button.
  if (await page.getByRole("button", { name: "立即锁定控制" }).isVisible()) {
    await page
      .locator('[role="dialog"]')
      .getByRole("button", { name: /关闭/ })
      .first()
      .click();
  }
  await page.getByRole("button", { name: "连接此会话", exact: true }).click();
  await page
    .getByRole("textbox", { name: "给 Codex 的指令" })
    .fill("测试远程审批");
  await page.getByRole("button", { name: "发送", exact: true }).click();
  await page
    .getByRole("button", { name: "仅批准本次" })
    .waitFor({ timeout: 15000 });
  await page.getByRole("button", { name: "仅批准本次" }).click();
  await page
    .getByText("审批响应已收到，测试完成。", { exact: true })
    .waitFor({ timeout: 15000 });
  await mkdir("test-results", { recursive: true });
  await page.screenshot({ path: "test-results/desktop.png", fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth > innerWidth,
    ),
    false,
  );
  await page.screenshot({ path: "test-results/mobile.png", fullPage: true });
  await context.setOffline(true);
  await page.waitForTimeout(2500);
  await context.setOffline(false);
  await page
    .getByText("已连接栖站", { exact: true })
    .waitFor({ timeout: 15000 });
  await context.request.get(base + "/test/logout");
  await page
    .getByRole("alert")
    .filter({ hasText: "请先登录" })
    .waitFor({ timeout: 15000 });
  assert.equal(await page.locator(".message").count(), 0);
  assert.deepEqual(errors, []);
  console.log(
    "PASS real browser: authenticated relay + outbound agent + Codex fixture, TOTP, approval, Markdown, XSS, mobile layout, reconnect and logout",
  );
} finally {
  await browser.close();
}
