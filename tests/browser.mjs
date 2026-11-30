import { chromium } from "playwright";
import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { mkdir, mkdtemp, readFile, rm, chmod } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { execFileSync, spawn } from "node:child_process";
let installerDirectory, installerAgent;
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
  await page.locator(".directory-toggle").first().click();
  await page.getByRole("button", { name: /协议集成测试/ }).waitFor();
  await page.getByRole("button", { name: /协议集成测试/ }).click();
  await page.locator('.turn-toggle[aria-expanded="false"]').first().click();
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
  const dialog = page.getByRole("dialog");
  await dialog
    .getByText("第一次使用？验证码从哪里来？", { exact: true })
    .waitFor({ timeout: 1500 });
  await dialog
    .getByText("第一次使用？验证码从哪里来？", { exact: true })
    .click();
  await dialog.getByText(/它不是站点密码/).waitFor({ timeout: 500 });
  const invalidCode = (route) =>
    route.fulfill({
      status: 403,
      contentType: "application/json",
      body: JSON.stringify({ error: "验证码无效或已使用" }),
    });
  await page.route("**/codex/api/unlock", invalidCode);
  await page.getByRole("textbox", { name: "动态验证码" }).fill("000000");
  await page.getByRole("button", { name: "解锁远程控制", exact: true }).click();
  await dialog
    .getByRole("alert")
    .filter({ hasText: "验证码无效或已使用" })
    .waitFor();
  await page.unroute("**/codex/api/unlock", invalidCode);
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
  await page.locator('.turn-toggle[aria-expanded="false"]').last().click();
  await page
    .locator(".turn-answer")
    .getByText("审批响应已收到，测试完成。", { exact: true })
    .waitFor({ timeout: 15000 });
  await mkdir("test-results", { recursive: true });
  // Reproduce a previously selected computer being offline before setup opens.
  const unavailableList = async (route) => {
    if (route.request().postDataJSON()?.rpc?.method === "bridge/projects") {
      await route.fulfill({
        status: 503,
        contentType: "application/json",
        body: JSON.stringify({ error: "现有测试设备暂时离线" }),
      });
    } else await route.continue();
  };
  await page.route("**/codex/api/rpc", unavailableList);
  await page
    .getByRole("textbox", { name: "搜索会话" })
    .fill("offline-setup-check");
  await page
    .locator("main > .error")
    .filter({ hasText: "现有测试设备暂时离线" })
    .waitFor();
  await page.unroute("**/codex/api/rpc", unavailableList);
  await page.getByRole("button", { name: "连接新电脑", exact: true }).click();
  await page
    .getByRole("textbox", { name: "新设备名称" })
    .fill("下载绑定测试电脑");
  for (const label of ["Apple Silicon", "Intel"]) {
    await page.getByRole("combobox", { name: "安装系统" }).click();
    await page.getByRole("option").filter({ hasText: label }).click();
    await page.getByText("bash ./install-macos.sh", { exact: true }).waitFor();
    await page
      .getByText("Codex - Qizhan Remote.command", { exact: true })
      .waitFor();
    assert.equal(
      await page
        .getByRole("button", { name: "下载并绑定这台电脑", exact: true })
        .isEnabled(),
      true,
    );
  }
  await page.getByRole("combobox", { name: "安装系统" }).click();
  await page.getByRole("option").filter({ hasText: "Windows 10/11" }).click();
  assert.equal(await page.locator("main > .error").count(), 0);
  let downloadRequests = 0;
  page.on("request", (req) => {
    if (req.url().endsWith("/codex/api/install/download")) downloadRequests++;
  });
  const canceledDownload = page.waitForEvent("download");
  await page
    .getByRole("button", { name: "下载并绑定这台电脑", exact: true })
    .click();
  const canceled = await canceledDownload;
  assert.equal(canceled.suggestedFilename(), "qizhan-windows-amd64-setup.zip");
  const fallbackDownload = page.waitForEvent("download");
  await page.getByRole("button", { name: "保存安装包", exact: true }).click();
  const fallback = await fallbackDownload;
  assert.equal(fallback.suggestedFilename(), canceled.suggestedFilename());
  assert.deepEqual(
    await readFile(await fallback.path()),
    await readFile(await canceled.path()),
  );
  assert.equal(
    downloadRequests,
    1,
    "saving again must reuse the same pairing package",
  );
  await page.getByRole("button", { name: "取消本次绑定", exact: true }).click();
  await page
    .getByRole("heading", { name: "安装包已过期或取消", exact: true })
    .waitFor();
  await page.getByRole("combobox", { name: "安装系统" }).click();
  await page.getByRole("option").filter({ hasText: "WSL / Linux" }).click();
  const packageDownload = page.waitForEvent("download");
  await page
    .getByRole("button", { name: "重新下载安装包", exact: true })
    .click();
  const downloaded = await packageDownload;
  assert.equal(downloaded.suggestedFilename(), "qizhan-linux-amd64-setup.zip");
  installerDirectory = await mkdtemp(join(tmpdir(), "qizhan-browser-install-"));
  const archive = join(installerDirectory, "client.zip");
  await downloaded.saveAs(archive);
  execFileSync("python3", [
    "-c",
    "import zipfile,sys; z=zipfile.ZipFile(sys.argv[1]); assert all('/' not in n and '..' not in n for n in z.namelist()); z.extractall(sys.argv[2])",
    archive,
    installerDirectory,
  ]);
  const pairing = JSON.parse(
    await readFile(join(installerDirectory, "pairing.json"), "utf8"),
  );
  assert.equal(pairing.relay, base);
  assert.equal(pairing.name, "下载绑定测试电脑");
  assert.equal(pairing.token, undefined);
  assert.equal(pairing.code.length, 64);
  const endpoint = (
    await (await context.request.get(base + "/test/codex-endpoint")).json()
  ).endpoint;
  const executable = join(installerDirectory, "qizhan-agent"),
    config = join(installerDirectory, "agent.json");
  await chmod(executable, 0o755);
  execFileSync(
    executable,
    [
      "pair",
      "--bundle",
      join(installerDirectory, "pairing.json"),
      "--config",
      config,
      "--projects",
      installerDirectory,
      "--endpoint",
      endpoint,
    ],
    { stdio: "pipe" },
  );
  installerAgent = spawn(executable, ["run", "--config", config], {
    stdio: "ignore",
  });
  await page
    .getByRole("heading", { name: "连接完成，可以使用", exact: true })
    .waitFor({ timeout: 30000 });
  assert.equal(
    (
      await context.request.post(base + "/codex/agent/enroll", {
        data: { code: pairing.code, info: { name: "replay" } },
      })
    ).status(),
    403,
  );
  await page.screenshot({
    path: "test-results/setup-desktop.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 390, height: 844 });
  assert.equal(
    await page.evaluate(
      () => document.documentElement.scrollWidth > innerWidth,
    ),
    false,
  );
  await page.screenshot({
    path: "test-results/setup-mobile.png",
    fullPage: true,
  });
  await page.setViewportSize({ width: 1440, height: 1050 });
  const deviceList = await (
    await context.request.get(base + "/codex/api/devices")
  ).json();
  const added = deviceList.find((x) => x.device.name === "下载绑定测试电脑");
  assert.ok(added);
  await page.evaluate(async (id) => {
    const r = await fetch("/codex/api/revoke", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ device: id }),
    });
    if (!r.ok) throw new Error("Test device revocation failed");
  }, added.device.id);
  installerAgent.kill();
  installerAgent = undefined;
  await page.getByRole("button", { name: "返回会话", exact: true }).click();
  console.log(
    "PASS website download -> packaged native agent enrollment -> live connection status; cancellation, single-use code, mobile onboarding",
  );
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
  await page.waitForURL(base + "/", { timeout: 15000 });
  assert.equal(await page.locator(".module-nav").count(), 0);
  assert.equal(await page.locator(".message").count(), 0);
  assert.deepEqual(errors, []);
  console.log(
    "PASS real browser: authenticated relay + outbound agent + Codex fixture, TOTP, approval, Markdown, XSS, mobile layout, reconnect and logout",
  );
} finally {
  installerAgent?.kill();
  if (installerDirectory)
    await rm(installerDirectory, { recursive: true, force: true });
  await browser.close();
}
