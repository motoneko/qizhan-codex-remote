import { chromium } from "playwright";
import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { mkdir } from "node:fs/promises";
const base = process.env.QIZHAN_TEST_URL || "http://127.0.0.1:8095";
function totp() {
  const abc = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567",
    bits = [..."JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"]
      .map((c) => abc.indexOf(c).toString(2).padStart(5, "0"))
      .join("");
  const step = Buffer.alloc(8);
  step.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)));
  const h = createHmac(
    "sha1",
    Buffer.from(bits.match(/.{8}/g).map((x) => parseInt(x, 2))),
  )
    .update(step)
    .digest();
  return String((h.readUInt32BE(h[19] & 15) & 0x7fffffff) % 1000000).padStart(
    6,
    "0",
  );
}
const browser = await chromium.launch({
  headless: true,
  args: ["--no-sandbox"],
});
async function choose(page, label, value) {
  await page.getByLabel(label, { exact: true }).click();
  await page.getByRole("option", { name: value, exact: true }).click();
}
try {
  const c = await browser.newContext({
    viewport: { width: 1440, height: 1000 },
  });
  await c.request.get(base + "/test/login");
  let r = await c.request.post(base + "/codex/api/unlock", {
    headers: { Origin: base },
    data: { code: totp() },
  });
  if (r.status() === 403) {
    await new Promise((r) => setTimeout(r, 31000 - (Date.now() % 30000)));
    r = await c.request.post(base + "/codex/api/unlock", {
      headers: { Origin: base },
      data: { code: totp() },
    });
  }
  assert.equal(r.status(), 200);
  const p = await c.newPage(),
    errors = [];
  p.on("pageerror", (e) => errors.push(e.message));
  await p.goto(base + "/codex/");
  await p.locator(".directory-toggle").first().click();
  await p.getByRole("button", { name: /协议集成测试/ }).click();
  await choose(p, "会话审批模式", "YOLO · 完全访问、免审批");
  await p
    .getByText("已由本机确认，后续指令使用此设置。", { exact: true })
    .waitFor();
  assert.match(
    await p.getByLabel("会话审批模式", { exact: true }).innerText(),
    /YOLO/,
  );
  await choose(p, "会话审批模式", "标准 · 工作区内编辑");
  await p
    .getByLabel("会话审批模式", { exact: true })
    .getByText(/标准/)
    .waitFor();
  await p.reload();
  await p.locator(".directory-toggle").first().click();
  await p.getByRole("button", { name: /协议集成测试/ }).click();
  await p
    .getByLabel("会话审批模式", { exact: true })
    .getByText(/标准/)
    .waitFor();
  await c.request.post(base + "/codex/api/lock", {
    headers: { Origin: base },
    data: {},
  });
  await p.reload();
  await p.locator(".directory-toggle").first().click();
  await p.getByRole("button", { name: /协议集成测试/ }).click();
  assert.equal(
    await p
      .getByLabel("会话审批模式", { exact: true })
      .getAttribute("aria-disabled"),
    "true",
  );
  await c.close();
  // Deterministic native option changes: a model switch changes available effort levels.
  const a = await browser.newContext({
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
  });
  await a.request.get(base + "/test/login");
  const q = await a.newPage();
  q.on("pageerror", (e) => errors.push(e.message));
  let state = {
      approvalMode: "default",
      configOptions: [
        {
          category: "model",
          currentValue: "neon",
          options: [
            { value: "neon", name: "Neon" },
            { value: "carbon", name: "Carbon" },
          ],
        },
        {
          category: "thought_level",
          currentValue: "high",
          options: [
            { value: "low", name: "Low" },
            { value: "high", name: "High" },
          ],
        },
      ],
    },
    writes = [];
  await q.route("**/codex/api/devices", (r) =>
    r.fulfill({
      json: [
        {
          online: true,
          device: {
            id: "agy-controls",
            name: "AGY",
            info: {
              provider: "agy",
              ready: true,
              projects: ["/fixture"],
              capabilities: ["session-controls", "agy-acp"],
            },
          },
        },
      ],
    }),
  );
  await q.route("**/codex/api/session", (r) =>
    r.fulfill({ json: { control: true } }),
  );
  await q.route("**/codex/api/events?*", (r) =>
    r.fulfill({ json: { cursor: 0, events: [] } }),
  );
  await q.route("**/codex/api/rpc", (r) => {
    const req = r.request().postDataJSON().rpc,
      method = req.method,
      p = req.params;
    let result = { data: [] };
    if (method === "bridge/projects")
      result = {
        snapshot: "controls",
        directories: [{ path: "/fixture", count: 1 }],
      };
    if (method === "bridge/project/threads")
      result = {
        data: [
          {
            id: "controls",
            name: "设置测试",
            cwd: "/fixture",
            opened: true,
            status: { type: "idle" },
          },
        ],
      };
    if (method === "thread/read" || method === "thread/resume")
      result = {
        thread: {
          id: "controls",
          name: "设置测试",
          cwd: "/fixture",
          status: { type: "idle" },
        },
      };
    if (method === "bridge/state") result = { pending: [], queue: [] };
    if (method === "bridge/session/settings/update") {
      writes.push(p);
      if (p.approvalMode) state.approvalMode = p.approvalMode;
      if (p.model) {
        state.configOptions[0].currentValue = p.model;
        state.configOptions[1] = {
          category: "thought_level",
          currentValue: "low",
          options: [{ value: "low", name: "Low" }],
        };
      }
      if (p.effort) state.configOptions[1].currentValue = p.effort;
    }
    if (method.startsWith("bridge/session/settings/")) result = state;
    return r.fulfill({ json: { result } });
  });
  await q.goto(base + "/codex/?provider=agy");
  await q.getByRole("button", { name: "设备与会话", exact: true }).click();
  await q.locator(".directory-toggle").first().click();
  await q.getByRole("button", { name: /设置测试/ }).click();
  await q.getByRole("button", { name: /模型与推理/ }).click();
  const dialog = q.getByRole("dialog");
  await dialog.getByText("Neon", { exact: true }).waitFor();
  await choose(dialog, "agy 推理强度", "Low");
  await dialog
    .getByText("已由本机确认，后续指令使用此设置。", { exact: true })
    .waitFor();
  await choose(dialog, "agy 模型", "Carbon");
  await dialog.getByText("Carbon", { exact: true }).waitFor();
  await choose(dialog, "会话审批模式", "Dangerous · 免审批");
  await dialog.getByText("Dangerous · 免审批", { exact: true }).waitFor();
  assert(writes.some((x) => x.model === "carbon"));
  assert(writes.some((x) => x.effort === "low"));
  assert(writes.some((x) => x.approvalMode === "dangerous"));
  assert.equal(
    await q.evaluate(
      () => document.documentElement.scrollWidth > innerWidth + 2,
    ),
    false,
  );
  await mkdir("test-results", { recursive: true });
  await q.screenshot({ path: "test-results/session-controls-mobile.png" });
  assert.deepEqual(errors, []);
  console.log(
    "PASS session controls: real Codex preset/refresh/lock, agy model-dependent effort and dangerous, mobile",
  );
} finally {
  await browser.close();
}
