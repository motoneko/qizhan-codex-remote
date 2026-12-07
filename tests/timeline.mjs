import test from "node:test";
import assert from "node:assert/strict";
import {
  applyTimelineEvent,
  mergeHistory,
  mergeItems,
} from "../web/timeline.ts";
test("out-of-order streaming creates items and completion preserves their order", () => {
  let rows = applyTimelineEvent([], "item/agentMessage/delta", {
    turnId: "t",
    itemId: "a",
    delta: "hello",
  });
  rows = applyTimelineEvent(rows, "item/started", {
    turnId: "t",
    item: { id: "a", type: "agentMessage", text: "" },
  });
  rows = applyTimelineEvent(rows, "item/started", {
    turnId: "t",
    item: { id: "b", type: "commandExecution", command: "echo ok" },
  });
  rows = applyTimelineEvent(rows, "item/agentMessage/delta", {
    turnId: "t",
    itemId: "a",
    delta: " world",
  });
  assert.equal(rows[0].items[0].text, "hello world");
  rows = applyTimelineEvent(rows, "item/completed", {
    turnId: "t",
    item: {
      id: "a",
      type: "agentMessage",
      text: "hello world",
      phase: "final_answer",
    },
  });
  assert.deepEqual(
    rows[0].items.map((x) => x.id),
    ["a", "b"],
  );
  rows = applyTimelineEvent(rows, "turn/completed", {
    turn: { id: "t", status: "completed", items: [] },
  });
  assert.equal(rows[0].status, "completed");
  assert.equal(rows[0].items.length, 2);
});
test("reasoning summaries, command output, plan, diff and errors update independently", () => {
  let rows = [];
  for (const [m, p] of [
    [
      "item/reasoning/summaryTextDelta",
      { itemId: "r", summaryIndex: 0, delta: "检查" },
    ],
    [
      "item/reasoning/summaryTextDelta",
      { itemId: "r", summaryIndex: 0, delta: "输入" },
    ],
    [
      "item/reasoning/textDelta",
      { itemId: "r", contentIndex: 0, delta: "not a display summary" },
    ],
    ["item/commandExecution/outputDelta", { itemId: "c", delta: "line1\n" }],
    ["item/commandExecution/outputDelta", { itemId: "c", delta: "line2\n" }],
    ["turn/plan/updated", { plan: [{ step: "验证", status: "inProgress" }] }],
    ["turn/diff/updated", { diff: "+line" }],
    ["error", { error: { message: "failed" }, willRetry: false }],
  ])
    rows = applyTimelineEvent(rows, m, { turnId: "t", ...p });
  assert.deepEqual(rows[0].items[0].summary, ["检查输入"]);
  assert.equal(rows[0].items[0].content, undefined);
  assert.equal(rows[0].items[1].aggregatedOutput, "line1\nline2\n");
  assert.equal(rows[0].plan[0].step, "验证");
  assert.equal(rows[0].diff, "+line");
  assert.equal(rows[0].status, "failed");
});
test("history sync retains previously paged turns and expanded tool records", () => {
  const old = [
    { id: "older", items: [{ id: "m", text: "old" }] },
    {
      id: "recent",
      itemsLoaded: true,
      items: [
        { id: "cmd", command: "test" },
        { id: "reply", text: "stream" },
      ],
    },
  ];
  const result = mergeHistory(old, [
    {
      id: "recent",
      status: "completed",
      itemsView: "summary",
      items: [{ id: "reply", text: "done" }],
    },
  ]);
  assert.equal(result.length, 2);
  assert.equal(result[1].items[0].id, "cmd");
  assert.equal(result[1].items[1].text, "done");
  const older = mergeHistory(result, [{ id: "first", items: [] }], true);
  assert.deepEqual(
    older.map((x) => x.id),
    ["first", "older", "recent"],
  );
  assert.deepEqual(
    mergeItems(
      [{ id: "b", text: "new" }, { id: "c" }],
      [{ id: "a" }, { id: "b", text: "historical" }],
      true,
    ).map((x) => x.id),
    ["a", "b", "c"],
  );
});

test("conversation answers stay outside the trace, including older unphased history", async () => {
  const { turnMessages } = await import("../web/timeline.ts");
  const user = { id: "u", type: "userMessage", content: [{ text: "task" }] };
  const progress = {
    id: "p",
    type: "agentMessage",
    phase: "commentary",
    text: "working",
  };
  const command = { id: "c", type: "commandExecution" };
  const answer = {
    id: "a",
    type: "agentMessage",
    phase: "final_answer",
    text: "done",
  };
  const view = turnMessages({
    status: "completed",
    items: [user, progress, command, answer],
  });
  assert.deepEqual(view.users, [user]);
  assert.deepEqual(view.answers, [answer]);
  assert.deepEqual(view.process, [progress, command]);
  assert.equal(view.latest, progress);
  const unphased = { ...answer, phase: undefined };
  assert.deepEqual(
    turnMessages({ status: "inProgress", items: [user, unphased] }).answers,
    [],
  );
  assert.deepEqual(
    turnMessages({ status: "completed", items: [user, unphased] }).answers,
    [unphased],
  );
  assert.deepEqual(
    turnMessages({ status: "completed", items: [user, progress] }).answers,
    [],
  );
});

test("history orders late-arriving earlier turns before live turns without replacing deltas", () => {
  const live = [{id:"new",status:"inProgress",items:[{id:"a",text:"fresh delta"}]}];
  const snapshot = [{id:"old",items:[]},{id:"new",status:"inProgress",items:[{id:"u",type:"userMessage"},{id:"a",text:"stale"}]}];
  const merged = mergeHistory(live,snapshot,false,true);
  assert.deepEqual(merged.map(x=>x.id),["old","new"]);
  assert.deepEqual(merged[1].items.map(x=>x.id),["u","a"]);
  assert.equal(merged[1].items[1].text,"fresh delta");
});
test("full detail restores omitted middle items and repairs existing inverted order", () => {
  const merged = mergeItems([{id:"answer"},{id:"user"}], [{id:"user"},{id:"tool"},{id:"answer"}]);
  assert.deepEqual(merged.map(x=>x.id),["user","tool","answer"]);
  const old = [{id:"first",items:[]},{id:"last",items:[]}];
  const result = mergeHistory(old,[{id:"first",items:[]},{id:"middle",items:[]},{id:"last",items:[]}]);
  assert.deepEqual(result.map(x=>x.id),["first","middle","last"]);
});
test("history racing with events preserves older pages and live-only items", () => {
 const old=[{id:"older",items:[]},{id:"recent",items:[{id:"u"},{id:"a",text:"new"},{id:"tool"}]}];
 const result=mergeHistory(old,[{id:"recent",items:[{id:"u"},{id:"a",text:"old"}]}],false,true);
 assert.deepEqual(result.map(x=>x.id),["older","recent"]);
 assert.deepEqual(result[1].items.map(x=>x.id),["u","a","tool"]);
 assert.equal(result[1].items[1].text,"new");
});
