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
      permissions: ["clipboard-read", "clipboard-write"],
    }),
    p = await c.newPage();
  const errors = [];
  p.on("pageerror", (e) => errors.push(e.message));
  await c.request.get(base + "/test/login");
  let deviceOnline = true;
  let control = false,
    events = [],
    seq = 0,
    sent = [],
    historyCalls = [],
    itemCalls = [];
  let failFullItems = true,
    holdNextItems = false,
    releaseItems,
    itemHeld;
  const itemGate = new Promise((resolve) => {
    releaseItems = resolve;
  });
  const itemReachedGate = new Promise((resolve) => {
    itemHeld = resolve;
  });
  let liveTurn = null,
    liveItems = [];
  const thread = {
    id: "workspace",
    name: "工作台展示验收",
    cwd: "/work/demo",
    status: { type: "idle" },
    modelProvider: "test",
    model: "fixture-model",
    reasoningEffort: "high",
    gitInfo: { branch: "main" },
  };
  const rich = [
    {
      id: "user",
      type: "userMessage",
      content: [
        {
          type: "text",
          text: "解释公式 $X \\in \\mathbb{R}^{L \\times d}$ 并检查代码。",
        },
      ],
    },
    {
      id: "reason",
      type: "reasoning",
      summary: ["先核对矩阵维度，再检查边界。"],
      content: ["INTERNAL_NOT_FOR_DISPLAY"],
    },
    {
      id: "cmd",
      type: "commandExecution",
      command: "python test.py",
      cwd: "/work/demo",
      status: "completed",
      aggregatedOutput: "test passed\n<script>window.PAYLOAD=true</script>",
      exitCode: 0,
      durationMs: 1250,
    },
    {
      id: "files",
      type: "fileChange",
      status: "completed",
      changes: [
        {
          path: "demo.py",
          kind: { type: "update" },
          diff: "@@ -1 +1 @@\n-old\n+new",
        },
      ],
    },
    {
      id: "mcp",
      type: "mcpToolCall",
      server: "docs",
      tool: "lookup",
      status: "completed",
      arguments: { query: "shape" },
      result: { content: [{ type: "text", text: "文档工具返回的结果" }] },
      durationMs: 200,
    },
    {
      id: "search",
      type: "webSearch",
      query: "tensor",
      results: [
        {
          title: "Tensor docs",
          url: "https://example.com/docs",
          snippet: "矩阵说明",
        },
      ],
    },
    {
      id: "reply",
      type: "agentMessage",
      text:
        "## 展示完成\n\n" +
        Array(35).fill("这是一段用于滚动验收的正文。").join("\n\n") +
        '\n\n```python\nprint("safe <script>")\n```\n\n| 符号 | 含义 |\n| --- | --- |\n| $L$ | sequence length |',
    },
  ];
  await p.route("**/codex/api/devices", (r) =>
    r.fulfill({
      json: [
        {
          online: deviceOnline,
          device: {
            id: "device",
            name: "展示测试设备",
            info: { ready: true, projects: ["/work/demo"], platform: "linux" },
          },
        },
      ],
    }),
  );
  await p.route("**/codex/api/session", (r) =>
    r.fulfill({
      json: {
        control,
        controlExpiresAt: control
          ? Math.floor(Date.now() / 1000) + 7 * 24 * 3600
          : 0,
      },
    }),
  );
  await p.route("**/codex/api/unlock", (r) => {
    assert.equal(r.request().postDataJSON().code, "123456");
    control = true;
    return r.fulfill({ json: { ok: true } });
  });
  await p.route("**/codex/api/events?*", (r) => {
    const batch = events;
    events = [];
    return r.fulfill({ json: { events: batch, cursor: seq } });
  });
  await p.route("**/codex/api/rpc", async (r) => {
    const q = r.request().postDataJSON(),
      m = q.rpc.method,
      x = q.rpc.params;
    let result = {};
    if (m === "bridge/projects")
      result = {
        snapshot: "s",
        directories: [{ path: "/work/demo", count: 1 }],
      };
    if (m === "bridge/project/threads") result = { data: [thread], total: 1 };
    if (m === "thread/read") result = { thread };
    if (m === "thread/turns/list") {
      historyCalls.push(x);
      result = {
        data: [
          ...(liveTurn
            ? [
                {
                  ...liveTurn,
                  itemsView: "summary",
                  items: liveItems.filter(
                    (it) =>
                      it.type === "userMessage" || it.type === "agentMessage",
                  ),
                },
              ]
            : []),
          {
            id: "history",
            status: "completed",
            itemsView: "summary",
            items: [rich[0], rich.at(-1)],
            startedAt: 1800000000,
            durationMs: 2500,
          },
        ],
        nextCursor: x.cursor ? null : "older-turns",
      };
    }
    if (m === "thread/items/list") {
      itemCalls.push(x);
      if (failFullItems) {
        failFullItems = false;
        return r.fulfill({
          json: { error: { message: "执行记录暂不可用，请重试" } },
        });
      }
      if (holdNextItems) {
        holdNextItems = false;
        itemHeld();
        await itemGate;
      }
      result = {
        data: (x.turnId === "live"
          ? liveItems
          : x.cursor
            ? [
                {
                  id: "earlier",
                  type: "agentMessage",
                  text: "更早的一条执行记录",
                },
              ]
            : rich
        )
          .map((item) => ({ turnId: x.turnId, item }))
          .reverse(),
        nextCursor: x.turnId === "live" || x.cursor ? null : "older-items",
      };
    }
    if (m === "bridge/state") result = { pending: [], queue: [] };
    if (m === "model/list")
      result = { data: [{ id: "fixture-model", displayName: "Fixture" }] };
    if (m === "turn/start") {
      sent.push(q);
      result = { turn: { id: "sent", status: "inProgress" } };
    }
    await r.fulfill({ json: { result } });
  });
  await p.goto(base + "/codex/");
  await p.locator(".directory-toggle").click();
  await p.getByRole("button", { name: /工作台展示验收/ }).click();
  const historyCard = p.locator('[data-turn-id="history"]');
  await historyCard.locator('.turn-toggle[aria-expanded="false"]').waitFor();
  assert.equal(itemCalls.length, 0, "collapsed turns must not read full items");
  assert.equal(
    await p
      .locator(
        ".turn-content .message, .turn-content .tool, .turn-content .katex",
      )
      .count(),
    0,
    "collapsed turns must not mount details",
  );
  await historyCard.locator(".turn-prompts .user").waitFor();
  await historyCard
    .locator(".turn-answer")
    .getByRole("heading", { name: "展示完成" })
    .waitFor();
  await historyCard.locator(".turn-toggle").click();
  await historyCard
    .getByRole("alert")
    .getByText("执行记录暂不可用，请重试", { exact: false })
    .waitFor();
  holdNextItems = true;
  await historyCard
    .getByRole("button", { name: "重试读取", exact: true })
    .click();
  await itemReachedGate;
  const inFlightCalls = itemCalls.length;
  await historyCard.locator(".turn-toggle").click();
  await historyCard.locator(".turn-toggle").click();
  assert.equal(
    itemCalls.length,
    inFlightCalls,
    "reopening during a request must not duplicate it",
  );
  releaseItems();
  await p.locator(".tool-commandExecution").waitFor();
  await p.getByRole("heading", { name: "展示完成" }).waitFor();
  await p.locator(".tool-commandExecution").waitFor();
  assert.ok(historyCalls.every((x) => x.itemsView === "summary"));
  assert.equal(itemCalls[0].limit, 20);
  assert.equal(itemCalls[0].sortDirection, "desc");
  const historyCommand = historyCard.locator(".tool-commandExecution");
  assert.equal(await historyCommand.getAttribute("open"), null);
  assert.match(
    await historyCommand.locator("summary").innerText(),
    /python test.py/,
  );
  assert.match(await historyCommand.locator("summary").innerText(), /完成/);
  assert.match(await historyCommand.locator("summary").innerText(), /1.3 秒/);
  assert.equal(
    await historyCommand.locator(".command-output, .command").count(),
    0,
  );
  await historyCommand.locator("summary").focus();
  await p.keyboard.press("Enter");
  assert.match(await p.locator(".command-output").innerText(), /test passed/);
  await p.getByText("退出码 0 1.3 秒").waitFor();
  assert.equal(await p.locator(".tool-fileChange[open]").count(), 0);
  assert.equal(await p.locator(".diff-added").count(), 0);
  await p.locator(".tool-fileChange > summary").click();
  await p.locator(".diff-added").waitFor();
  assert.equal(await p.locator(".diff-added").count(), 1);
  assert.equal(await p.locator(".diff-removed").count(), 1);
  assert.equal(await p.locator(".tool-mcpToolCall[open]").count(), 0);
  await p.locator(".tool-mcpToolCall > summary").click();
  await p.getByText("文档工具返回的结果").waitFor();
  assert.equal(await p.locator(".reasoning[open]").count(), 0);
  await p.locator(".reasoning > summary").click();
  await p
    .locator(".reasoning .markdown")
    .getByText("先核对矩阵维度，再检查边界。")
    .waitFor();
  assert.ok(
    !(await p.locator("body").innerText()).includes("INTERNAL_NOT_FOR_DISPLAY"),
  );
  assert.equal(await p.evaluate(() => window.PAYLOAD), undefined);
  assert.ok((await p.locator(".katex").count()) > 0);
  assert.equal(await p.locator(".markdown table").count(), 1);
  await p.getByRole("button", { name: "复制代码", exact: true }).click();
  assert.equal(
    await p.evaluate(() => navigator.clipboard.readText()),
    'print("safe <script>")',
  );
  await p
    .getByRole("button", { name: "加载这轮更早的记录", exact: true })
    .click();
  await p.getByText("更早的一条执行记录", { exact: true }).waitFor();
  assert.equal(await p.getByRole("heading", { name: "展示完成" }).count(), 1);
  const beforeReopen = itemCalls.length;
  await historyCard.locator(".turn-toggle").click();
  assert.equal(
    await historyCard
      .locator(".turn-content .message, .turn-content .tool")
      .count(),
    0,
  );
  await historyCard.locator(".turn-toggle").focus();
  await p.keyboard.press("Enter");
  await p.getByText("更早的一条执行记录", { exact: true }).waitFor();
  assert.equal(
    itemCalls.length,
    beforeReopen,
    "reopening cached history must not fetch again",
  );
  await p.getByRole("button", { name: "同步", exact: true }).click();
  await p.getByRole("heading", { name: "展示完成" }).waitFor();
  // Read-only users can prepare a draft and unlock next to the input.
  await p
    .getByRole("textbox", { name: "给 Codex 的指令" })
    .fill("保留这条草稿");
  assert.equal(
    await p.getByRole("button", { name: "发送", exact: true }).isDisabled(),
    true,
  );
  await p.getByRole("button", { name: "全屏", exact: true }).click();
  await p.waitForFunction(() => !!document.fullscreenElement);
  assert.ok(await p.getByRole("navigation", { name: "全站导航" }).isVisible());
  await p.getByRole("button", { name: "解锁控制", exact: true }).click();
  await p.getByRole("dialog").waitFor();
  await p.getByText(/解锁后 7 天内保持有效/).waitFor();
  assert.ok(await p.getByRole("dialog").isVisible());
  await p.getByRole("textbox", { name: "动态验证码" }).fill("123456");
  await p.getByRole("button", { name: "解锁远程控制", exact: true }).click();
  await p.getByRole("button", { name: "立即锁定控制", exact: true }).waitFor();
  await p
    .getByRole("dialog")
    .getByRole("button", { name: "关闭", exact: true })
    .last()
    .click();
  assert.equal(
    await p.getByRole("textbox", { name: "给 Codex 的指令" }).inputValue(),
    "保留这条草稿",
  );
  await p.getByRole("button", { name: "发送", exact: true }).click();
  await p.getByText("指令已发送。", { exact: true }).waitFor();
  assert.equal(sent.length, 1);
  assert.equal(sent[0].rpc.params.input[0].text, "保留这条草稿");
  assert.equal(
    await p.getByRole("textbox", { name: "给 Codex 的指令" }).inputValue(),
    "",
  );
  await p.getByRole("button", { name: "退出全屏", exact: true }).click();
  await p.waitForFunction(() => !document.fullscreenElement);
  await p.locator(".workspace-focused").waitFor({ state: "detached" });
  assert.equal(await p.locator(".workspace-focused").count(), 0);
  await p.locator(".session-options > summary").click();
  await p.getByRole("button", { name: "重命名", exact: true }).click();
  await p
    .getByRole("textbox", { name: "会话名称", exact: true })
    .fill("重新命名的工作台");
  await p.getByRole("button", { name: "确认重命名", exact: true }).click();
  await p
    .getByRole("heading", { name: "重新命名的工作台", exact: true })
    .waitFor();
  await p.getByRole("button", { name: "归档", exact: true }).click();
  await p
    .getByRole("dialog")
    .getByRole("button", { name: "取消", exact: true })
    .click();
  await p
    .getByRole("heading", { name: "重新命名的工作台", exact: true })
    .waitFor();
  await p.locator(".session-options > summary").click();
  // Stream a new turn that does not exist in the loaded history.
  const emit = (method, params) =>
    events.push({
      seq: ++seq,
      kind: "rpc",
      rpc: {
        method,
        params: { threadId: thread.id, turnId: "live", ...params },
      },
    });
  liveTurn = { id: "live", status: "inProgress", items: [] };
  liveItems = [
    {
      id: "live-user",
      type: "userMessage",
      content: [{ type: "text", text: "检查正在执行的每次调用" }],
    },
    { id: "live-message", type: "agentMessage", text: "正在处理实时任务" },
    {
      id: "live-cmd",
      type: "commandExecution",
      command: "run-live",
      status: "inProgress",
      aggregatedOutput: "live output",
    },
  ];
  const beforeLive = itemCalls.length;
  emit("turn/started", {
    turn: { id: "live", status: "inProgress", items: [] },
  });
  emit("turn/plan/updated", {
    plan: [{ step: "检验实时事件", status: "inProgress" }],
  });
  emit("item/agentMessage/delta", {
    itemId: "live-message",
    delta: "正在处理实时任务",
  });
  emit("item/commandExecution/outputDelta", {
    itemId: "live-cmd",
    delta: "live output",
  });
  emit("thread/tokenUsage/updated", {
    tokenUsage: {
      total: { totalTokens: 1234 },
      last: { totalTokens: 500 },
      modelContextWindow: 1000,
    },
  });
  const liveCard = p.locator('[data-turn-id="live"]');
  await liveCard.locator('.turn-toggle[aria-expanded="false"]').waitFor();
  await p.getByText(/累计 1,234 tokens/).waitFor();
  assert.equal(
    itemCalls.length,
    beforeLive,
    "incoming events must not auto-fetch collapsed turns",
  );
  assert.equal(
    await liveCard
      .locator(
        ".turn-content .message, .turn-content .tool, .turn-content .plan",
      )
      .count(),
    0,
  );
  await liveCard.locator(".turn-toggle").click();
  const liveCommand = liveCard
    .locator(".tool-commandExecution")
    .filter({ hasText: "run-live" });
  await liveCommand.waitFor();
  assert.equal(await liveCommand.getAttribute("open"), null);
  assert.equal(await liveCommand.locator(".command-output").count(), 0);
  liveItems[2].aggregatedOutput += "\noutput while collapsed";
  liveItems[1].text += "，命令已输出";
  emit("item/commandExecution/outputDelta", {
    itemId: "live-cmd",
    delta: "\noutput while collapsed",
  });
  emit("item/agentMessage/delta", {
    itemId: "live-message",
    delta: "，命令已输出",
  });
  await liveCard
    .locator(".turn-content")
    .getByText("正在处理实时任务，命令已输出", { exact: true })
    .waitFor();
  assert.equal(
    await liveCommand.getAttribute("open"),
    null,
    "streaming must not open a collapsed command",
  );
  assert.equal(await liveCommand.locator(".command-output").count(), 0);
  await liveCommand.locator("summary").click();
  await liveCommand
    .locator(".command-output")
    .getByText("output while collapsed", { exact: false })
    .waitFor();
  liveItems[2].aggregatedOutput += "\noutput while expanded";
  emit("item/commandExecution/outputDelta", {
    itemId: "live-cmd",
    delta: "\noutput while expanded",
  });
  await liveCommand
    .locator(".command-output")
    .getByText("output while expanded", { exact: false })
    .waitFor();
  assert.equal(
    await liveCommand.evaluate((el) => el.open),
    true,
    "streaming must preserve manual expansion",
  );
  await liveCommand.locator("summary").click();
  Object.assign(liveItems[2], {
    status: "failed",
    exitCode: 1,
    durationMs: 950,
  });
  emit("item/completed", { item: liveItems[2] });
  await liveCommand
    .locator("summary")
    .getByText("退出码 1", { exact: true })
    .waitFor();
  assert.match(await liveCommand.locator("summary").innerText(), /失败/);
  assert.equal(
    await liveCommand.getAttribute("open"),
    null,
    "completion must preserve manual collapse",
  );
  assert.equal(await liveCommand.locator(".command-output").count(), 0);
  assert.equal(
    await liveCard.locator(".turn-toggle").getAttribute("aria-expanded"),
    "true",
  );
  await p.getByText("检验实时事件", { exact: true }).waitFor();
  await p.getByText(/累计 1,234 tokens/).waitFor();
  assert.match(await p.locator(".composer-hint").innerText(), /上下文 50%/);
  await p.getByRole("button", { name: "专注模式", exact: true }).click();
  await p.locator(".workspace-focused").waitFor();
  await p.locator(".timeline").evaluate((el) => {
    el.scrollTop = 0;
    el.dispatchEvent(new Event("scroll"));
  });
  await p.getByRole("button", { name: "回到最新", exact: true }).waitFor();
  liveItems[1].text += "，新内容";
  emit("item/agentMessage/delta", {
    itemId: "live-message",
    delta: "，新内容",
  });
  await p
    .getByText("正在处理实时任务，命令已输出，新内容", { exact: true })
    .waitFor();
  assert.ok(await p.locator(".timeline").evaluate((el) => el.scrollTop < 80));
  liveItems.push({
    id: "poll-only-call",
    type: "commandExecution",
    command: "snapshot-call --project=" + "x".repeat(240) + "\n--verbose",
    status: "inProgress",
    aggregatedOutput: "终端只读补采的实时输出",
  });
  const snapshotCommand = liveCard
    .locator(".tool-commandExecution")
    .filter({ hasText: "snapshot-call" });
  await snapshotCommand.waitFor({ timeout: 15000 });
  assert.equal(
    await snapshotCommand.getAttribute("open"),
    null,
    "commands discovered by polling default to collapsed",
  );
  assert.equal(await snapshotCommand.locator(".command-output").count(), 0);
  assert.equal(
    await liveCommand.getAttribute("open"),
    null,
    "polling must preserve manual collapse",
  );
  await snapshotCommand.locator("summary").click();
  await liveCard
    .locator(".command-output")
    .getByText("终端只读补采的实时输出", { exact: true })
    .waitFor({ timeout: 15000 });
  await liveCard.locator(".turn-toggle").click();
  const beforeClosedSync = itemCalls.filter((x) => x.turnId === "live").length;
  await p.getByRole("button", { name: "同步", exact: true }).click();
  assert.equal(
    await liveCard.locator(".turn-toggle").getAttribute("aria-expanded"),
    "false",
  );
  assert.equal(await liveCard.locator(".tool").count(), 0);
  assert.equal(
    itemCalls.filter((x) => x.turnId === "live").length,
    beforeClosedSync,
  );
  await liveCard.locator(".turn-toggle").click();
  await snapshotCommand.waitFor();
  assert.equal(await snapshotCommand.getAttribute("open"), null);
  await snapshotCommand.locator("summary").click();
  await liveCard
    .locator(".command-output")
    .getByText("终端只读补采的实时输出", { exact: true })
    .waitFor();
  await snapshotCommand.locator("summary").click();
  // Collapsing command output can make the viewport reach the bottom again.
  // Scroll away explicitly before exercising the follow-latest action.
  await p.locator(".timeline").evaluate((el) => {
    el.scrollTop = 0;
    el.dispatchEvent(new Event("scroll"));
  });
  await p.getByRole("button", { name: "回到最新", exact: true }).click();
  await p.getByRole("button", { name: "暂停跟随", exact: true }).waitFor();
  await p
    .getByRole("textbox", { name: "给 Codex 的指令" })
    .fill("解锁过期也保留");
  control = false;
  await p.getByRole("button", { name: "解锁控制", exact: true }).waitFor();
  assert.equal(
    await p.getByRole("textbox", { name: "给 Codex 的指令" }).inputValue(),
    "解锁过期也保留",
  );
  deviceOnline = false;
  await p
    .getByText("设备暂时离线。草稿会保留，重新连接后可继续。", { exact: true })
    .waitFor();
  assert.equal(
    await p.getByRole("textbox", { name: "给 Codex 的指令" }).inputValue(),
    "解锁过期也保留",
  );
  deviceOnline = true;
  await p.getByText("Codex 已连接", { exact: false }).waitFor();
  assert.equal(
    await p.getByRole("textbox", { name: "给 Codex 的指令" }).inputValue(),
    "解锁过期也保留",
  );
  await mkdir("test-results", { recursive: true });
  await p.screenshot({
    path: "test-results/workspace-desktop.png",
    animations: "disabled",
  });
  await p.setViewportSize({ width: 390, height: 844 });
  await p.getByRole("button", { name: "设备与会话", exact: true }).waitFor();
  await p.locator(".conversation").waitFor({ state: "visible" });
  assert.ok(await p.locator(".conversation").isVisible());
  assert.equal(
    await p.evaluate(() => document.documentElement.scrollWidth > innerWidth),
    false,
  );
  assert.ok(await p.locator(".module-nav").isVisible());
  assert.ok(
    await snapshotCommand
      .locator("summary code")
      .evaluate((el) => el.scrollWidth > el.clientWidth),
    "long command summaries are truncated on mobile",
  );
  const commandBounds = await snapshotCommand.locator("summary").boundingBox();
  assert.ok(
    commandBounds &&
      commandBounds.width > 0 &&
      commandBounds.x + commandBounds.width <= 390,
    "command summary fits the mobile viewport",
  );
  const mobileSend = await p
    .getByRole("button", { name: "补充指令", exact: true })
    .boundingBox();
  const composerBounds = await p.locator(".composer").boundingBox();
  assert.ok(
    mobileSend &&
      composerBounds &&
      mobileSend.y + mobileSend.height <=
        composerBounds.y + composerBounds.height,
    "mobile send action remains visible without scrolling the composer",
  );
  await p.getByRole("button", { name: /模型与推理/ }).click();
  const modelSheet = p.getByRole("dialog", { name: "模型、推理与速度" });
  await modelSheet
    .getByRole("combobox", { name: "推理强度", exact: true })
    .waitFor();
  assert.equal(
    await modelSheet
      .getByRole("combobox", { name: "推理强度", exact: true })
      .isDisabled(),
    true,
  );
  await p.screenshot({
    path: "test-results/model-controls-mobile.png",
    animations: "disabled",
  });
  await modelSheet.getByRole("button", { name: "完成", exact: true }).click();
  await p.screenshot({
    path: "test-results/workspace-mobile.png",
    animations: "disabled",
  });
  await liveCard.locator(".turn-toggle").click();
  const beforeCompleted = itemCalls.filter((x) => x.turnId === "live").length;
  liveTurn.status = "completed";
  const finalReply = {
    id: "live-final",
    type: "agentMessage",
    phase: "final_answer",
    text: "这一轮已经完成，结果直接显示。",
  };
  liveItems.push(finalReply);
  emit("item/completed", { item: finalReply });
  emit("turn/completed", {
    turn: { id: "live", status: "completed", items: [] },
  });
  await liveCard
    .locator(".turn-meta strong")
    .getByText("已工作", { exact: true })
    .waitFor();
  await p.getByRole("button", { name: "发送", exact: true }).waitFor();
  await liveCard
    .locator(".turn-answer")
    .getByText("这一轮已经完成，结果直接显示。", { exact: true })
    .waitFor();
  assert.equal(
    await liveCard.locator(".turn-toggle").getAttribute("aria-expanded"),
    "false",
  );
  assert.equal(
    await liveCard
      .locator(
        ".turn-content .tool, .turn-content .message, .turn-content .plan",
      )
      .count(),
    0,
  );
  assert.equal(
    itemCalls.filter((x) => x.turnId === "live").length,
    beforeCompleted,
    "completion must not expand or fetch a closed turn",
  );
  await p.keyboard.press("Escape");
  await p.locator(".workspace-focused").waitFor({ state: "detached" });
  assert.equal(await p.locator(".workspace-focused").count(), 0);
  // iPhone/WebView fallback must remain usable without the Fullscreen API.
  await p.evaluate(() =>
    Object.defineProperty(document, "fullscreenEnabled", {
      configurable: true,
      value: false,
    }),
  );
  await p.getByRole("button", { name: "全屏", exact: true }).click();
  await p.getByText(/此浏览器不支持系统全屏/).waitFor();
  assert.equal(await p.evaluate(() => !!document.fullscreenElement), false);
  assert.equal(await p.locator(".workspace-focused").count(), 1);
  await p.getByRole("button", { name: "退出专注", exact: true }).click();
  await p.locator(".workspace-focused").waitFor({ state: "detached" });
  assert.equal(await p.locator(".workspace-focused").count(), 0);
  assert.deepEqual(errors, []);
  console.log(
    "PASS full execution history/pagination, Markdown/code copy, tools/diff, model metadata, streaming, plan/tokens, read-only unlock/draft, fullscreen/dialog/escape/fallback, scroll follow and mobile",
  );
} finally {
  await browser.close();
}
