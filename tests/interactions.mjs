import test from "node:test";
import assert from "node:assert/strict";
import {
  parseCommand,
  modelCommand,
  validateSettings,
  fastTier,
  questionReply,
  parseReplies,
  answeredQuestions,
  ConversationSync,
} from "../web/interactions.ts";
import {
  turnMessages,
  applyTimelineEvent,
  mergeHistory,
} from "../web/timeline.ts";
const models = [
  {
    id: "catalog-id",
    model: "model",
    supportedReasoningEfforts: [{ reasoningEffort: "high" }],
    serviceTiers: [
      { id: "priority", name: "Fast" },
      { id: "ultrafast", name: "Ultrafast" },
    ],
  },
];
test("commands use the catalog's canonical model and Fast tier, never invent unsupported options", () => {
  assert.deepEqual(parseCommand(" /fast on "), { name: "fast", args: ["on"] });
  assert.equal(parseCommand("解释 /fast"), null);
  assert.throws(() => parseCommand("/unsupported"), /未支持/);
  assert.throws(() => modelCommand(["model", "--bad"]));
  assert.throws(() => modelCommand(["--reasoning="]));
  assert.deepEqual(
    validateSettings(
      models,
      "model",
      modelCommand(["catalog-id", "--reasoning=high", "--speed=fast"]),
    ),
    { model: "model", effort: "high", serviceTier: "priority" },
  );
  assert.throws(() => validateSettings(models, "model", { effort: "made-up" }));
  assert.throws(() =>
    validateSettings(models, "model", { serviceTier: "made-up" }),
  );
  assert.equal(
    fastTier({ serviceTiers: [{ id: "ultrafast", name: "Ultrafast" }] }),
    undefined,
  );
  assert.equal(
    validateSettings(models, "model", { serviceTier: "off" }).serviceTier,
    null,
  );
});

test("conversation recovery crosses tool-only pages, retains WSL answers, resumes after failure and polls incrementally", async () => {
  const sync = new ConversationSync();
  const q = { id: "question", type: "agentMessage", questions: [{ title: "Which?" }] };
  const reply = { id: "reply", type: "userMessage", content: [{ text: questionReply(q, { 0: "WSL" }) }] };
  const steer = { id: "steer", type: "userMessage", content: [{ text: "补充指令" }] };
  let fail = true, requests = [], recovered = [];
  const read = async p => {
    requests.push(p);
    if (!p.cursor && !p.after) return { items: [q], nextCursor: "tools", after: "q" };
    if (p.cursor === "tools") return { items: [], nextCursor: "answer", after: "tool" };
    if (p.cursor === "answer") {
      if (fail) { fail = false; throw new Error("offline"); }
      return { items: [reply, steer], after: "reply" };
    }
    return { items: [steer], after: "reply" };
  };
  const turns = [{ id: "turn", status: "inProgress" }];
  const receive = (_, items) => { recovered = mergeHistory([{ id: "turn", items: recovered }], [{ id: "turn", items }])[0].items; };
  await assert.rejects(sync.sync(turns, read, () => true, receive), /offline/);
  assert.equal(sync.ready, false);
  assert.equal(sync.pages.get("turn").cursor, "answer");
  await sync.sync(turns, read, () => true, receive);
  assert.equal(sync.ready, true);
  assert.equal(sync.answered.has('["request_user_input_async","question",0]'), true);
  await sync.sync(turns, read, () => true, receive);
  assert.equal(requests.at(-1).after, "reply");
  assert.equal(requests.at(-1).cursor, null);
  assert.deepEqual(recovered.map(i => i.id), ["question", "reply", "steer"]);
  await sync.sync([{ id: "turn", status: "completed" }], read, () => true, receive);
  const count = requests.length;
  await sync.sync([{ id: "turn", status: "completed" }], read, () => true, receive);
  assert.equal(requests.length, count, "completed turns are not rescanned");
});

test("switching sessions discards late conversation replies", async () => {
  const sync = new ConversationSync();
  let current = true, received = false;
  await sync.sync([{ id: "t", status: "inProgress" }], async () => {
    current = false;
    return { items: [{ id: "private-other-thread", type: "userMessage" }] };
  }, () => current, () => { received = true; });
  assert.equal(received, false);
  assert.equal(sync.ready, false);
  assert.equal(sync.pages.size, 0);
});

test("native summaries cannot erase supplemental instructions from either client", () => {
  const users = ["original", "wsl-steering", "web-steering"].map(id => ({ id, type: "userMessage", content: [{ text: id }] }));
  const next = mergeHistory([{ id: "t", items: users }], [{ id: "t", itemsView: "summary", items: [users[0]] }]);
  assert.deepEqual(next[0].items.map(i => i.id), users.map(i => i.id));
});
test("async question identity roundtrips native envelopes and resolves answers from other clients", () => {
  const item = {
    id: "call-123",
    type: "agentMessage",
    phase: "commentary",
    questions: [{ title: "环境？" }, { title: "配色？" }],
  };
  const text = questionReply(item, { 0: "预览", 1: "绿色" });
  assert.equal(
    parseReplies(text)[0].questionItemId,
    '["request_user_input_async","call-123",0]',
  );
  assert.deepEqual(
    [
      ...answeredQuestions([
        { items: [{ type: "userMessage", content: [{ text }] }] },
      ]),
    ],
    [
      '["request_user_input_async","call-123",0]',
      '["request_user_input_async","call-123",1]',
    ],
  );
  assert.deepEqual(parseReplies("Quoted: " + text), []);
  assert.deepEqual(
    parseReplies(
      "<send_user_message_question_reply>[null]</send_user_message_question_reply>",
    ),
    [],
  );
});
test("streamed questions stay outside collapsed process without hiding legacy final answers", () => {
  const item = {
    id: "q",
    type: "agentMessage",
    phase: "commentary",
    questions: [{ title: "Which?" }],
  };
  const rows = applyTimelineEvent([], "item/completed", { turnId: "t", item });
  const messages = turnMessages(rows[0]);
  assert.deepEqual(
    messages.answers.map((i) => i.id),
    ["q"],
  );
  assert.equal(messages.process.length, 0);
  assert.deepEqual(
    turnMessages({
      status: "completed",
      items: [item, { id: "final", type: "agentMessage", text: "Done" }],
    }).answers.map((i) => i.id),
    ["q", "final"],
  );
});

test("periodic native summaries retain streamed question and answer messages without retaining tool output", () => {
  const q = { id: "q", type: "agentMessage", questions: [{ title: "Which?" }] };
  const reply = {
    id: "reply",
    type: "userMessage",
    content: [{ text: questionReply(q, { 0: "Green" }) }],
  };
  const old = [
    {
      id: "turn",
      items: [
        { id: "user", type: "userMessage" },
        q,
        reply,
        { id: "cmd", type: "commandExecution", aggregatedOutput: "large" },
      ],
    },
  ];
  const next = mergeHistory(old, [
    {
      id: "turn",
      itemsView: "summary",
      items: [
        { id: "user", type: "userMessage" },
        { id: "final", type: "agentMessage", text: "Done" },
      ],
    },
  ]);
  assert.deepEqual(
    next[0].items.map((i) => i.id),
    ["user", "q", "reply", "final"],
  );
  assert.equal(answeredQuestions(next).size, 1);
});

test("Fast alias compatibility and unknown model are explicit", () => {
  assert.equal(fastTier({ additionalSpeedTiers: ["fast"] }).id, "fast");
  assert.throws(
    () => validateSettings(models, "missing", { serviceTier: "priority" }),
    /模型/,
  );
});

test("answered async questions leave the pinned answer and progress areas, preserving their history", () => {
 const q={id:"q",type:"agentMessage",phase:"commentary",text:"Choose a target",questions:[{title:"Where?"}]};
 const final={id:"f",type:"agentMessage",phase:"final_answer",text:"Delivered"};
 const turn={status:"inProgress",items:[q]};
 assert.deepEqual(turnMessages(turn).answers,[q]);
 const done=turnMessages(turn,new Set(["q"]));
 assert.deepEqual(done.answers,[]);assert.equal(done.latest,undefined);assert.deepEqual(done.process,[q]);
 assert.deepEqual(turnMessages({...turn,items:[q,final]},new Set(["q"])).answers,[final]);
});
