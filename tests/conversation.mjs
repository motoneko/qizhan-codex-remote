import { chromium } from "playwright";
import assert from "node:assert/strict";
const base = process.env.QIZHAN_TEST_URL || "http://127.0.0.1:8095";
const browser = await chromium.launch({ headless: true, args: ["--no-sandbox"] });
try {
  const context = await browser.newContext({ serviceWorkers: "block" });
  await context.request.get(base + "/test/login");
  const page = await context.newPage(), errors = [], calls = [];
  page.on("pageerror", e => errors.push(e.message));
  const user = (id, text) => ({ id, type: "userMessage", content: [{ type: "text", text }] });
  const question = { id: "q", type: "agentMessage", phase: "commentary", questions: [{ title: "部署在哪里？", options: ["WSL", "VPS"] }] };
  const reply = user("wsl-reply", "");
  // Build the native envelope without relying on application serialization.
  reply.content[0].text = "<send_user_message_question_reply>\n" + JSON.stringify([{ answer: "WSL", question: "部署在哪里？", questionItemId: JSON.stringify(["request_user_input_async", "q", 0]) }]) + "\n</send_user_message_question_reply>";
  const items = [user("original", "原始任务"), question,
    ...Array.from({ length: 65 }, (_, i) => ({ id: `tool-${i}`, type: "commandExecution", command: "echo ok", aggregatedOutput: "TOOL_OUTPUT_MUST_STAY_LAZY", status: "completed" })),
    reply, user("wsl-steer", "WSL 中途补充要求")];
  let status = "inProgress", release, delayed = true;
  const gate = new Promise(resolve => { release = resolve; });
  const thread = { id: "sync", name: "WSL 同步验收", cwd: "/work/sync", status: { type: "active" } };
  await page.route("**/codex/api/devices", r => r.fulfill({ json: [{ online: true, device: { id: "d", name: "WSL", info: { ready: true, projects: [thread.cwd], capabilities: ["interactive-settings", "conversation-sync"] } } }] }));
  await page.route("**/codex/api/session", r => r.fulfill({ json: { control: true } }));
  await page.route("**/codex/api/events?*", r => r.fulfill({ json: { events: [], cursor: 0 } }));
  await page.route("**/codex/api/rpc", async route => {
    const { rpc } = route.request().postDataJSON(), p = rpc.params;
    calls.push(rpc);
    let result = {};
    switch (rpc.method) {
      case "bridge/projects": result = { snapshot: "s", directories: [{ path: thread.cwd, count: 1 }] }; break;
      case "bridge/project/threads": result = { data: [thread], total: 1 }; break;
      case "thread/read": result = { thread }; break;
      case "bridge/state": result = { pending: [], queue: [] }; break;
      case "model/list": result = { data: [] }; break;
      case "thread/turns/list": result = { data: [{ id: "t", status, itemsView: "summary", items: [items[0]] }] }; break;
      case "bridge/messages": {
        const start = p.cursor ? Number(p.cursor) : p.after ? items.findIndex(i => i.id === p.after) + 1 : 0;
        const chunk = items.slice(start, start + 30);
        if (start >= 60 && delayed) { delayed = false; await gate; }
        const end = start + chunk.length;
        result = { items: chunk.filter(i => i.type === "userMessage" || i.questions),
          nextCursor: end < items.length ? String(end) : null,
          after: items[Math.max(start, end - 2)]?.id || p.after };
        break;
      }
      case "thread/items/list": result = { data: items.slice(-20).reverse().map(item => ({ turnId: "t", item })), nextCursor: "older" }; break;
      case "turn/steer": items.push(user("web-steer", p.input[0].text)); result = { turnId: "t" }; break;
    }
    await route.fulfill({ json: { result } });
  });
  const open = async () => {
    await page.goto(base + "/codex/");
    await page.locator(".directory-toggle").click();
    await page.getByRole("button", { name: /WSL 同步验收/ }).click();
  };
  await open();
  await page.getByText("正在核对其他客户端的回答状态…").waitFor();
  assert.equal(await page.locator(".async-questions .question-form").count(), 0, "cannot answer a question before paging its existing reply");
  release();
  await page.locator(".turn-prompts").getByText("部署在哪里？", {exact:true}).waitFor();
  assert.equal(await page.locator(".async-questions").count(),0);
  await page.getByText("WSL 中途补充要求", { exact: true }).waitFor();
  assert.equal(calls.filter(c => c.method === "thread/items/list").length, 0);
  assert.equal(await page.getByText("TOOL_OUTPUT_MUST_STAY_LAZY").count(), 0);
  await page.getByRole("textbox", { name: "给 Codex 的指令" }).fill("网页中途补充要求");
  await page.getByRole("button", { name: "补充指令", exact: true }).click();
  await page.getByText("网页中途补充要求", { exact: true }).waitFor();
  assert.equal(calls.filter(c => c.method === "turn/steer").length, 1);
  const count = calls.length;
  items.push(user("later-wsl", "后来从 WSL 发出的补充"));
  await page.getByText("后来从 WSL 发出的补充", { exact: true }).waitFor({ timeout: 15000 });
  assert.ok(calls.slice(count).some(c => c.method === "bridge/messages" && c.params.after), "live sync uses an item checkpoint");
  await page.locator(".turn-toggle").click();
  await page.getByText("原始任务", { exact: true }).waitFor();
  assert.equal(await page.locator(".async-questions").count(), 0, "expanding history must not duplicate an answered question");
  assert.equal(await page.locator(".turn-prompts").getByText("部署在哪里？", {exact:true}).count(),1);
  await page.locator(".turn-toggle").click();
  const liveQuestion = { id: "live-q", type: "agentMessage", phase: "commentary", text: "正在准备提问" };
  items.push(liveQuestion);
  const beforeLive = calls.filter(c => c.method === "bridge/messages").length;
  await page.waitForTimeout(6500);
  assert.ok(calls.filter(c => c.method === "bridge/messages").length > beforeLive);
  liveQuestion.questions = [{ title: "第二个问题？", options: ["继续"] }];
  await page.getByText("第二个问题？", { exact: true }).waitFor({ timeout: 15000 });
  items.push(user("live-answer", "<send_user_message_question_reply>" + JSON.stringify([{ answer: "继续", question: "第二个问题？", questionItemId: JSON.stringify(["request_user_input_async", "live-q", 0]) }]) + "</send_user_message_question_reply>"));
  await page.locator(".async-questions .question-form").waitFor({ state: "detached", timeout: 15000 });
  assert.equal(await page.locator(".async-questions").count(), 0, "WSL answer removes the entire pinned card, not only its form");
  assert.equal(await page.locator(".turn-prompts").getByText("第二个问题？", {exact:true}).count(),1);
  status = "completed";
  await open();
  await page.locator(".turn-prompts").getByText("第二个问题？", {exact:true}).waitFor();
  assert.equal(await page.locator(".async-questions").count(),0);
  for (const text of ["WSL 中途补充要求", "网页中途补充要求", "后来从 WSL 发出的补充"]) await page.getByText(text, { exact: true }).waitFor();
  assert.equal(await page.locator(".async-questions .question-form").count(), 0);
  assert.deepEqual(errors, []);
  console.log("PASS paginated WSL answers, steering from both clients, summary refresh, lazy traces and completed-session reload");
} finally { await browser.close(); }
