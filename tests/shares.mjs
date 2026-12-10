import { chromium } from "playwright";
import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { mkdir } from "node:fs/promises";
const base = process.env.QIZHAN_TEST_URL || "http://127.0.0.1:8095";
async function assertContrast(page, selector, dark = false) {
  const colors = await page
    .locator(selector)
    .first()
    .evaluate((el) => {
      const style = getComputedStyle(el);
      let background = "rgb(255, 255, 255)";
      for (let node = el; node; node = node.parentElement) {
        const c = getComputedStyle(node).backgroundColor;
        if (c !== "rgba(0, 0, 0, 0)" && c !== "transparent") {
          background = c;
          break;
        }
      }
      return { color: style.color, background };
    });
  const luminance = (css) => {
    const rgb = css
      .match(/[\d.]+/g)
      .slice(0, 3)
      .map(Number)
      .map((x) => {
        x /= 255;
        return x <= 0.04045 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4;
      });
    return rgb[0] * 0.2126 + rgb[1] * 0.7152 + rgb[2] * 0.0722;
  };
  const a = luminance(colors.color),
    b = luminance(colors.background),
    ratio = (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
  if (dark) assert.ok(b < 0.18, `${selector} must follow system dark appearance`);
  assert.ok(
    ratio >= 4.5,
    `${selector} text contrast ${ratio.toFixed(2)} must meet 4.5:1`,
  );
}
async function assertFits(page) {
  const header = page.locator(".share-workspace .conversation-head");
  if (await header.count()) {
    const bounds = await header.boundingBox();
    assert.ok(bounds.height < 180, "mobile header must leave room for conversation history");
  }
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth > innerWidth + 2,
    ),
    false,
    "mobile horizontal overflow",
  );
}

const browser = await chromium.launch({
  headless: true,
  args: ["--no-sandbox"],
});
function totp() {
  const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const bits = [..."JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"]
    .map((c) => abc.indexOf(c).toString(2).padStart(5, "0"))
    .join("");
  const key = Buffer.from(bits.match(/.{8}/g).map((x) => parseInt(x, 2)));
  const step = Buffer.alloc(8);
  step.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)));
  const h = createHmac("sha1", key).update(step).digest();
  return String((h.readUInt32BE(h[19] & 15) & 0x7fffffff) % 1000000).padStart(
    6,
    "0",
  );
}
try {
  const owner = await browser.newContext({ serviceWorkers: "block" });
  await owner.request.get(base + "/test/login");
  let unlock = await owner.request.post(base + "/codex/api/unlock", {
    headers: { Origin: base },
    data: { code: totp() },
  });
  if (unlock.status() === 403) {
    await new Promise((r) => setTimeout(r, 31000 - (Date.now() % 30000)));
    unlock = await owner.request.post(base + "/codex/api/unlock", {
      headers: { Origin: base },
      data: { code: totp() },
    });
  }
  assert.equal(unlock.status(), 200);
  const page = await owner.newPage(),
    errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(base + "/codex/?provider=agy");
  await page
    .locator(".directory-toggle")
    .filter({ hasText: "/fixture" })
    .click();
  await page.getByRole("button", { name: /共享测试会话/ }).click();
  await page.getByRole("button", { name: "分享会话", exact: true }).click();
  const dialog = page.getByRole("dialog");
  await page.setViewportSize({ width: 390, height: 844 });
  assert.equal(
    await dialog
      .getByRole("button", { name: "生成分享链接", exact: true })
      .isDisabled(),
    true,
  );
  await assertFits(page);
  await dialog.getByLabel("独立分享密码").fill("test-share-password-8");
  await dialog
    .getByRole("button", { name: "生成分享链接", exact: true })
    .click();
  const linkInput = dialog.getByLabel(/分享链接（仅本次显示/);
  await linkInput.waitFor();
  const link = await linkInput.inputValue();
  assert.ok(new URL(link).hash.length === 65);
  await assertFits(page);
  await mkdir("test-results", { recursive: true });
  await page.screenshot({ path: "test-results/agy-share-owner-mobile.png" });

  const guest = await browser.newContext({
    serviceWorkers: "block",
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
  });
  const g = await guest.newPage();
  g.on("pageerror", (e) => errors.push(e.message));
  const requests = [];
  g.on("request", (r) => requests.push(r.url()));
  await g.goto(link);
  await g.getByRole("heading", { name: "共享会话", exact: true }).waitFor();
  assert.equal(await g.getByText("Shared history", { exact: true }).count(), 0);
  assert.equal(await g.locator("nav").count(), 0);
  await assertFits(g);
  await assertContrast(g, ".share-gate");
  await g.screenshot({ path: "test-results/agy-share-password-light.png" });
  await g.emulateMedia({ colorScheme: "dark", reducedMotion: "reduce" });
  await assertContrast(g, ".share-gate", true);
  await assertContrast(g, "input[type=password]");
  await g.screenshot({ path: "test-results/agy-share-password-dark.png" });

  await g.getByLabel("分享密码", { exact: true }).fill("wrong-password");
  await g.getByRole("button", { name: "进入会话" }).click();
  await g.getByRole("alert").filter({ hasText: "链接或密码无效" }).waitFor();
  assert.equal(await g.locator(".share-workspace").count(), 0);
  await g.getByLabel("分享密码", { exact: true }).fill("test-share-password-8");
  await g.getByRole("button", { name: "进入会话" }).click();
  await g.getByRole("heading", { name: "共享测试会话" }).waitFor();
  await g.getByRole("heading", { name: "Shared history" }).waitFor();
  assert.equal(new URL(g.url()).hash, "");
  await assertContrast(g, ".share-workspace", true);
  await assertContrast(g, "textarea");
  await assertFits(g);
  await g.screenshot({ path: "test-results/agy-share-dark.png" });
  await g.emulateMedia({ colorScheme: "light" });
  await assertContrast(g, ".share-workspace");

  assert.equal(
    await guest.request
      .get(base + "/codex/api/devices")
      .then((r) => r.status()),
    401,
  );
  assert.equal(
    (await g.locator("body").innerText()).includes("PRIVATE"),
    false,
  );
  await g.getByRole("button", { name: "网页全屏", exact: true }).click();
  assert.equal(await g.locator(".share-full").count(), 1);
  await g.getByRole("button", { name: "退出全屏" }).click();
  await g
    .getByLabel("发送指令", { exact: true })
    .fill("share browser instruction");
  await g.getByRole("button", { name: "发送", exact: true }).click();
  await g.getByText("Shared execution approval", { exact: true }).waitFor();
  await g.getByRole("button", { name: "仅批准本次", exact: true }).click();
  await g.getByText("Choose fixture option", { exact: true }).waitFor();
  await g.getByRole("button", { name: "Continue", exact: true }).click();
  await g.getByRole("button", { name: "提交回答", exact: true }).click();
  await g.getByText("Shared task completed", { exact: true }).waitFor();
  assert.equal(await g.locator(".approval").count(), 0);
  await g.reload();
  await g.getByRole("heading", { name: "共享测试会话" }).waitFor();
  assert.equal(
    await g.getByLabel("分享密码", { exact: true }).count(),
    0,
    "scoped guest cookie must survive reload",
  );
  assert.equal(
    await g.evaluate(
      () => document.documentElement.scrollWidth > innerWidth + 2,
    ),
    false,
    "mobile horizontal overflow",
  );
  await g.locator(".code-block").first().waitFor();
  await mkdir("test-results", { recursive: true });
  await g.screenshot({ path: "test-results/agy-share-mobile.png" });
  assert.ok(
    requests.every((url) => !url.includes(new URL(link).hash.slice(1))),
    "fragment secret leaked into HTTP URL",
  );
  assert.ok(
    requests.every(
      (url) => !url.includes("/portal-api/") && !url.includes("/codex/api/"),
    ),
    "guest UI requested owner resources",
  );
  await dialog.getByRole("button", { name: "撤销", exact: true }).click();
  await g
    .getByRole("heading", { name: "分享不可用", exact: true })
    .waitFor({ timeout: 10000 });
  assert.equal(
    await g.getByText("Shared task completed", { exact: true }).count(),
    0,
  );
  const fresh = await browser.newContext();
  const denied = await fresh.request.post(link.split("#")[0] + "api/join", {
    headers: { Origin: base },
    data: {
      secret: new URL(link).hash.slice(1),
      password: "test-share-password-8",
    },
  });
  assert.equal(denied.status(), 403);
  assert.deepEqual(errors, []);
  console.log(
    "PASS password-protected agy sharing: owner UI, anonymous gate, full operation, scoped cookie, mobile, revocation",
  );
} finally {
  await browser.close();
}
