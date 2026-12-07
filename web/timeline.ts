import type { Obj } from "./api";
// Snapshot order is authoritative; retain local-only rows beside their next
// shared anchor (or at the tail). Value precedence is independent of ordering.
export function mergeOrder(old: Obj[], incoming: Obj[], prepend = false): string[] {
  const known = new Set(incoming.map(x => x.id));
  if (!old.some(x => known.has(x.id)))
    return [...new Set((prepend ? [...incoming, ...old] : [...old, ...incoming]).map(x => x.id))];
  const before = new Map<string, string[]>();
  let pending: string[] = [];
  let lastShared: string | undefined;
  for (const row of old) {
    if (known.has(row.id)) { before.set(row.id, pending); pending = []; lastShared = row.id; }
    else pending.push(row.id);
  }
  return [...new Set(incoming.flatMap(row => [...(before.get(row.id) || []), row.id, ...(row.id === lastShared ? pending : [])]))];
}
export function mergeItems(
  old: Obj[] = [], incoming: Obj[] = [], prepend = false, preferOld = false,
): Obj[] {
  const byID = new Map(old.map(item => [item.id, item]));
  for (const item of incoming)
    byID.set(item.id, preferOld ? {...item, ...byID.get(item.id)} : {...byID.get(item.id), ...item});
  return mergeOrder(old, incoming, prepend).map(id => byID.get(id)!);
}
export function mergeHistory(
  old: Obj[],
  incoming: Obj[],
  older = false,
  preferOld = false,
): Obj[] {
  const map = new Map(old.map((turn) => [turn.id, turn]));
  for (const turn of incoming) {
    const previous = map.get(turn.id);
    map.set(turn.id, {
      ...(preferOld ? { ...turn, ...previous } : { ...previous, ...turn }),
      items:
        previous?.itemsLoaded && turn.itemsView !== "full"
          ? mergeItems(previous.items, turn.items, false, preferOld)
          : mergeItems(
              (previous?.items || []).filter(
                (item: Obj) =>
                  preferOld ||
                  item.questions?.length ||
                  (item.type === "userMessage" &&
                    item.content?.some((c: Obj) =>
                      c.text
                        ?.trim()
                        .startsWith("<send_user_message_question_reply>"),
                    )) ||
                  turn.items?.some((next: Obj) => next.id === item.id),
              ),
              turn.items || [],
              false,
              preferOld,
            ),
      itemsLoaded: previous?.itemsLoaded || turn.itemsView === "full",
    });
  }
  return mergeOrder(old, incoming, older).map(id => map.get(id)!);
}
// Events may arrive before history or item/started. Materialize placeholders and
// update them in place so streaming text is not lost or moved to the end.
export function applyTimelineEvent(
  turns: Obj[],
  method: string,
  p: Obj,
): Obj[] {
  const id = p.turnId || p.turn?.id;
  if (!id) return turns;
  const supported =
    method.startsWith("turn/") ||
    method.startsWith("item/") ||
    method === "error";
  if (!supported) return turns;
  const exists = turns.some((t) => t.id === id);
  const rows = exists
    ? turns
    : [...turns, { id, status: "inProgress", items: [], itemsLoaded: false }];
  return rows.map((turn) => {
    if (turn.id !== id) return turn;
    if (method === "turn/started" || method === "turn/completed")
      return {
        ...turn,
        ...p.turn,
        items: mergeItems(turn.items, p.turn?.items),
        itemsLoaded: turn.itemsLoaded,
      };
    if (method === "turn/plan/updated")
      return { ...turn, plan: p.plan, planExplanation: p.explanation };
    if (method === "turn/diff/updated") return { ...turn, diff: p.diff };
    if (method === "error")
      return {
        ...turn,
        error: p.error,
        status: p.willRetry ? turn.status : "failed",
      };
    if (method === "item/started" || method === "item/completed") {
      const existing = turn.items?.find((it: Obj) => it.id === p.item?.id);
      const item =
        method === "item/started" && existing
          ? { ...p.item, ...existing }
          : p.item;
      return item ? { ...turn, items: mergeItems(turn.items, [item]) } : turn;
    }
    if (!p.itemId) return turn;
    const item = turn.items?.find((it: Obj) => it.id === p.itemId);
    let update: Obj | undefined;
    if (method === "item/agentMessage/delta" || method === "item/plan/delta")
      update = {
        type: method === "item/plan/delta" ? "plan" : "agentMessage",
        ...item,
        text: (item?.text || "") + (p.delta || ""),
      };
    if (method === "item/commandExecution/outputDelta")
      update = {
        type: "commandExecution",
        status: "inProgress",
        ...item,
        aggregatedOutput: (item?.aggregatedOutput || "") + (p.delta || ""),
      };
    if (
      method === "item/reasoning/summaryTextDelta" ||
      method === "item/reasoning/summaryPartAdded"
    ) {
      const index = p.summaryIndex;
      if (!Number.isInteger(index) || index < 0 || index > 1000) return turn;
      const summary = [...(item?.summary || [])];
      summary[index] = (summary[index] || "") + (p.delta || "");
      update = { type: "reasoning", ...item, summary };
    }
    if (method === "item/fileChange/outputDelta")
      update = {
        type: "fileChange",
        ...item,
        output: (item?.output || "") + (p.delta || ""),
      };
    if (method === "item/fileChange/patchUpdated")
      update = { type: "fileChange", ...item, changes: p.changes };
    if (method === "item/mcpToolCall/progress")
      update = {
        type: "mcpToolCall",
        ...item,
        progress: p.message || p.status,
      };
    return update
      ? {
          ...turn,
          items: mergeItems(turn.items, [{ ...update, id: p.itemId }]),
        }
      : turn;
  });
}
export const status = (value: any): string =>
  (
    ({
      active: "运行中",
      idle: "空闲",
      notLoaded: "未加载",
      systemError: "异常",
      completed: "完成",
      inProgress: "执行中",
      in_progress: "执行中",
      pending: "待执行",
      failed: "失败",
      interrupted: "已中断",
      declined: "已拒绝",
      cancelled: "已取消",
    }) as Obj
  )[typeof value === "string" ? value : value?.type] || "状态未上报";
export function duration(ms: any): string {
  return typeof ms === "number" && ms >= 0
    ? ms < 1000
      ? `${Math.round(ms)} ms`
      : `${(ms / 1000).toFixed(1)} 秒`
    : "";
}

export function turnPreview(turn: Obj): string {
  if (turn.preview) return turn.preview;
  const user = turn.items?.find((item: Obj) => item.type === "userMessage");
  const text =
    user?.content?.map((item: Obj) => item.text || "").join(" ") ||
    turn.items?.findLast((item: Obj) => item.type === "agentMessage")?.text;
  return (
    text?.replace(/\s+/g, " ").slice(0, 140) ||
    (turn.status === "inProgress"
      ? "任务正在执行，展开查看每次调用"
      : "展开查看本轮消息与调用过程")
  );
}

// Display conversation messages independently of the lazy execution trace.
// Older clients omit phase: only their final message in a finished turn is
// treated as the answer; a live unphased delta remains progress, not a result.
export function turnMessages(turn: Obj) {
  const items: Obj[] = turn.items || [];
  const users = items.filter((item) => item.type === "userMessage");
  let answers = items.filter(
    (item) => item.type === "agentMessage" && item.phase === "final_answer",
  );
  if (!answers.length && turn.status !== "inProgress") {
    const last = [...items]
      .reverse()
      .find((item) => item.type === "agentMessage");
    if (last && !last.phase) answers = [last];
  }
  const visibleIDs = new Set(answers.map((item) => item.id));
  answers = items.filter(
    (item) =>
      visibleIDs.has(item.id) ||
      (item.type === "agentMessage" && item.questions?.length),
  );
  const answerIDs = new Set(answers.map((item) => item.id));
  const process = items.filter(
    (item) => item.type !== "userMessage" && !answerIDs.has(item.id),
  );
  const latest = [...process]
    .reverse()
    .find((item) => item.type === "agentMessage");
  return { users, answers, process, latest };
}
