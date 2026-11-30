import { chromium } from "playwright";
import assert from "node:assert/strict";
import { mkdir } from "node:fs/promises";
const base = process.env.QIZHAN_TEST_URL || "http://127.0.0.1:8095";
const browser = await chromium.launch({
  headless: true,
  executablePath: process.env.PLAYWRIGHT_EXECUTABLE_PATH || undefined,
  args: ["--no-sandbox"],
});
try {
  const c = await browser.newContext({
      viewport: { width: 1440, height: 1050 },
    }),
    p = await c.newPage();
  const errors = [];
  p.on("pageerror", (e) => errors.push(e.message));
  await c.request.get(base + "/test/login");
  const devices = [
    {
      online: false,
      device: {
        id: "offline",
        name: "旧离线电脑",
        info: { ready: false, projects: ["/work"], platform: "linux" },
      },
    },
    {
      online: true,
      device: {
        id: "waiting",
        name: "等待 Codex",
        info: { ready: false, projects: ["/work"], platform: "linux" },
      },
    },
    {
      online: true,
      device: {
        id: "ready",
        name: "在线 WSL",
        info: { ready: true, projects: ["/work"], platform: "linux" },
      },
    },
  ];
  await p.route("**/codex/api/devices", (r) => r.fulfill({ json: devices }));
  await p.route("**/codex/api/events?*", (r) =>
    r.fulfill({ json: { events: [], cursor: 0 } }),
  );
  let listCalls = [],
    offlineCalls = 0;
  const a = {
      id: "a",
      name: "项目甲会话",
      cwd: "/work/a",
      status: { type: "notLoaded" },
    },
    b = {
      id: "b",
      name: "项目乙会话",
      cwd: "/work/b",
      status: { type: "idle" },
    },
    opened = {
      id: "old-open",
      name: "终端中已打开的旧会话",
      cwd: "/work/b",
      status: { type: "active" },
    },
    arch = {
      id: "arch",
      name: "已归档项目会话",
      cwd: "/work/a",
      status: { type: "notLoaded" },
    };
  await p.route("**/codex/api/rpc", async (r) => {
    const q = r.request().postDataJSON(),
      x = q.rpc.params,
      m = q.rpc.method;
    if (q.device === "offline") offlineCalls++;
    let result = {};
    if (m === "thread/list") {
      listCalls.push(x);
      if (x.archived) result = { data: [arch], nextCursor: null };
      else if (!x.cursor) result = { data: [], nextCursor: "page-2" };
      else if (x.cursor === "page-2")
        result = { data: [a], nextCursor: "page-3" };
      else result = { data: [b], nextCursor: null };
    } else if (m === "thread/loaded/list")
      result = { data: [opened.id, "ephemeral"], nextCursor: null };
    else if (m === "thread/read")
      result = {
        thread:
          x.threadId === "ephemeral"
            ? { ...opened, id: "ephemeral", name: "临时任务", ephemeral: true }
            : opened,
      };
    else if (m === "thread/turns/list")
      result = {
        data: [
          {
            id: "turn",
            status: "completed",
            items: [
              { id: "message", type: "agentMessage", text: "本机终端会话内容" },
            ],
          },
        ],
      };
    else if (m === "bridge/state") result = { pending: [], queue: [] };
    else if (m === "model/list") result = { data: [] };
    await r.fulfill({ json: { result } });
  });
  await p.goto(base + "/codex/");
  await p.getByRole("button", { name: /项目乙会话/ }).waitFor();
  assert.match(
    await p.getByRole("combobox", { name: "设备", exact: true }).textContent(),
    /在线 WSL/,
  );
  assert.equal(offlineCalls, 0);
  assert.ok(listCalls.some((x) => x.cursor === "page-3"));
  assert.ok(
    listCalls.every(
      (x) =>
        x.sortKey === "updated_at" &&
        Array.isArray(x.modelProviders) &&
        x.modelProviders.length === 0,
    ),
  );
  assert.equal(await p.locator(".thread-group").count(), 2);
  await p.getByRole("combobox", { name: "项目目录筛选" }).click();
  await p.getByRole("option").filter({ hasText: "/work/b" }).click();
  assert.equal(await p.getByRole("button", { name: /项目甲会话/ }).count(), 0);
  await p.getByRole("button", { name: /项目乙会话/ }).waitFor();
  await p.getByRole("combobox", { name: "会话范围" }).click();
  await p.getByRole("option", { name: "当前已打开", exact: true }).click();
  await p.getByRole("button", { name: /终端中已打开的旧会话/ }).click();
  await p.getByText("本机终端会话内容", { exact: true }).waitFor();
  await p.getByRole("button", { name: /临时任务/ }).click();
  await p.getByText(/当前 Codex 不提供此类会话的历史读取接口/).waitFor();
  assert.equal(
    await p.getByRole("textbox", { name: "给 Codex 的指令" }).count(),
    0,
  );

  await p.getByRole("combobox", { name: "会话范围" }).click();
  await p.getByRole("option", { name: "已归档", exact: true }).click();
  await p.getByRole("button", { name: /已归档项目会话/ }).waitFor();
  assert.ok(listCalls.some((x) => x.archived === true));
  assert.equal(
    await p.getByRole("button", { name: /终端中已打开的旧会话/ }).count(),
    0,
  );
  await p.getByRole("combobox", { name: "设备", exact: true }).click();
  await p.getByRole("option").filter({ hasText: "旧离线电脑" }).click();
  await p.waitForTimeout(1800);
  assert.match(
    await p.getByRole("combobox", { name: "设备", exact: true }).textContent(),
    /旧离线电脑/,
  );
  assert.equal(
    offlineCalls,
    0,
    "manual offline selection must be kept without calling an offline agent",
  );
  await p.getByRole("combobox", { name: "设备", exact: true }).click();
  await p.getByRole("option").filter({ hasText: "在线 WSL" }).click();
  await p.getByRole("button", { name: /已归档项目会话/ }).waitFor();
  await p.setViewportSize({ width: 390, height: 844 });
  await p.getByRole("button", { name: "设备与会话", exact: true }).click();
  assert.equal(
    await p.evaluate(() => document.documentElement.scrollWidth > innerWidth),
    false,
  );
  await mkdir("test-results", { recursive: true });
  await p.screenshot({
    path: "test-results/navigation-mobile.png",
    fullPage: true,
    animations: "disabled",
  });
  assert.deepEqual(errors, []);
  console.log(
    "PASS device online preference/manual selection, empty-page traversal, project groups/filter, loaded terminal history, archived query, mobile",
  );
} finally {
  await browser.close();
}
