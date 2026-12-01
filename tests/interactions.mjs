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
