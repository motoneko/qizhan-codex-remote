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
    pageCalls = [],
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
    if (m === "bridge/projects") {
      listCalls.push(x);
      result = {
        snapshot: x.mode,
        directories:
          x.mode === "active"
            ? [
                { path: "/work/a", count: 8 },
                { path: "/work/b", count: 1 },
              ]
            : [
                {
                  path: x.mode === "archived" ? "/work/a" : "/work/b",
                  count: x.mode === "loaded" ? 2 : 1,
                },
              ],
      };
    } else if (m === "bridge/project/threads") {
      pageCalls.push(x);
      if (x.snapshot === "archived") result = { data: [arch], total: 1 };
      else if (x.snapshot === "loaded")
        result = {
          data: [
            opened,
            { ...opened, id: "ephemeral", name: "临时任务", ephemeral: true },
          ],
          total: 2,
        };
      else if (x.cwd === "/work/b") result = { data: [b], total: 1 };
      else
        result = {
          data: Array.from({ length: x.cursor ? 3 : 5 }, (_, i) => ({
            ...a,
            id: `a${Number(x.cursor || 0) + i}`,
            name: `项目甲会话 ${Number(x.cursor || 0) + i + 1}`,
          })),
          nextCursor: x.cursor ? null : "5",
          total: 8,
        };
    } else if (m === "thread/read")
      result = {
        thread:
          x.threadId === "ephemeral"
            ? { ...opened, id: "ephemeral", name: "临时任务", ephemeral: true }
            : { ...opened, id: x.threadId },
      };
    else if (m === "thread/items/list")
      result = {
        data: [
          {
            turnId: "turn",
            item: {
              id: "message",
              type: "agentMessage",
              text: "本机终端会话内容",
            },
          },
        ],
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
  await p.locator(".thread-group").first().waitFor();
  assert.match(
    await p.getByRole("combobox", { name: "会话范围" }).textContent(),
    /当前已打开/,
  );
  assert.ok(
    listCalls.length > 0 && listCalls.every((call) => call.mode === "loaded"),
  );
  assert.equal(
    pageCalls.length,
    0,
    "initial opened-session directories remain lazy",
  );
  assert.match(
    await p.getByRole("combobox", { name: "设备", exact: true }).textContent(),
    /在线 WSL/,
  );
  await p.getByRole("combobox", { name: "会话范围" }).click();
  await p
    .getByRole("option", { name: "全部未归档 · 最近更新", exact: true })
    .click();
  await p.locator(".thread-group").nth(1).waitFor();
  await p
    .getByRole("navigation", { name: "全站导航" })
    .getByRole("link", { name: "Obsidian 笔记" })
    .waitFor();
  assert.equal(
    await p
      .getByRole("link", { name: "Codex 遥控台", exact: true })
      .getAttribute("aria-current"),
    "page",
  );
  assert.match(
    await p.getByRole("combobox", { name: "设备", exact: true }).textContent(),
    /在线 WSL/,
  );
  assert.equal(offlineCalls, 0);
  assert.equal(
    pageCalls.length,
    0,
    "collapsed directories must not fetch thread metadata",
  );
  assert.equal(await p.locator(".thread-name").count(), 0);
  assert.equal(
    await p.locator(".directory-toggle[aria-expanded=false]").count(),
    2,
  );
  const first = p.locator(".thread-group").first();
  await first.locator(".directory-toggle").click();
  await first.getByRole("button", { name: /项目甲会话 5/ }).waitFor();
  assert.equal(await first.locator(".thread-name").count(), 5);
  await first.getByRole("button", { name: "下一页" }).click();
  await first.getByRole("button", { name: /项目甲会话 8/ }).waitFor();
  assert.equal(await first.locator(".thread-name").count(), 3);
  assert.equal(
    await first.getByRole("button", { name: /项目甲会话 1/ }).count(),
    0,
  );
  await first.getByRole("button", { name: "上一页" }).click();
  await first.getByRole("button", { name: /项目甲会话 1/ }).waitFor();
  assert.equal(await first.locator(".thread-name").count(), 5);
  await first.locator(".directory-toggle").click();
  assert.equal(await first.locator(".thread-name").count(), 0);
  assert.ok(
    pageCalls.every((x) => x.cwd === "/work/a"),
    "other directory must remain unloaded",
  );
  await p.getByRole("combobox", { name: "项目目录筛选" }).click();
  await p.getByRole("option").filter({ hasText: "/work/b" }).click();
  assert.equal(await p.getByRole("button", { name: /项目甲会话/ }).count(), 0);
  await p.locator(".directory-toggle").click();
  await p.getByRole("button", { name: /项目乙会话/ }).waitFor();
  await p.getByRole("combobox", { name: "会话范围" }).click();
  await p.getByRole("option", { name: "当前已打开", exact: true }).click();
  await p.locator(".directory-toggle[aria-expanded=false]").first().click();
  await p.getByRole("button", { name: /终端中已打开的旧会话/ }).click();
  await p.locator('.turn-toggle[aria-expanded="false"]').click();
  await p
    .locator(".turn-answer")
    .getByText("本机终端会话内容", { exact: true })
    .waitFor();
  await p.getByRole("button", { name: /临时任务/ }).click();
  await p.getByText(/当前 Codex 不提供此类会话的历史读取接口/).waitFor();
  assert.equal(
    await p.getByRole("textbox", { name: "给 Codex 的指令" }).count(),
    0,
  );

  await p.getByRole("combobox", { name: "会话范围" }).click();
  await p.getByRole("option", { name: "已归档", exact: true }).click();
  await p.locator(".directory-toggle[aria-expanded=false]").first().click();
  await p.getByRole("button", { name: /已归档项目会话/ }).waitFor();
  assert.ok(listCalls.some((x) => x.mode === "archived"));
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
  await p.locator(".directory-toggle[aria-expanded=false]").first().click();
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
  await p.getByRole("combobox", { name: "设备", exact: true }).click();
  await p.getByRole("option").filter({ hasText: "旧离线电脑" }).click();
  listCalls = [];
  await p.reload();
  await p.getByRole("button", { name: "设备与会话", exact: true }).click();
  await p.locator(".thread-group").first().waitFor();
  assert.match(
    await p.getByRole("combobox", { name: "设备", exact: true }).textContent(),
    /在线 WSL/,
  );
  assert.match(
    await p.getByRole("combobox", { name: "会话范围" }).textContent(),
    /当前已打开/,
  );
  assert.ok(
    listCalls.length > 0 && listCalls.every((call) => call.mode === "loaded"),
  );
  assert.deepEqual(errors, []);
  console.log(
    "PASS device online preference/manual selection, collapsed lazy directories, five-row pagination, navigation, project groups/filter, loaded terminal history, archived query, mobile",
  );
} finally {
  await browser.close();
}
