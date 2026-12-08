import type { Obj } from "./api";

export const commandHelp = [
  ["/fast", "切换 Fast；可指定 on / off"],
  ["/model", "选择模型；支持 --reasoning=high、--speed=fast"],
  ["/reasoning", "选择推理强度，如 /reasoning high"],
  ["/status", "查看本会话的模型、推理强度和速度"],
  ["/compact", "压缩当前会话上下文"],
  ["/new", "在允许的项目中创建会话"],
  ["/fork", "从当前会话分叉"],
  ["/rename", "重命名，如 /rename 修复登录"],
  ["/help", "查看遥控台支持的交互命令"],
];

export function parseCommand(
  text: string,
): { name: string; args: string[] } | null {
  const value = text.trim();
  if (!value.startsWith("/")) return null;
  const [name, ...args] = value.split(/\s+/);
  if (!commandHelp.some(([cmd]) => cmd === name.toLowerCase()))
    throw new Error(
      `未支持 ${name}。输入 /help 查看可用命令；命令不会作为聊天内容发送。`,
    );
  return { name: name.slice(1).toLowerCase(), args };
}
export const modelName = (model: Obj) => model.model || model.id;
export const findModel = (models: Obj[], name: string) =>
  models.find((m) => modelName(m) === name || m.id === name);
export function speedTiers(model?: Obj): Obj[] {
  if (Array.isArray(model?.serviceTiers) && model.serviceTiers.length)
    return model.serviceTiers;
  return (model?.additionalSpeedTiers || []).map((id: string) => ({
    id,
    name: id === "fast" || id === "priority" ? "Fast" : id,
  }));
}
export function fastTier(model?: Obj): Obj | undefined {
  return speedTiers(model).find(
    (t) =>
      ["fast", "priority"].includes(t.id) || t.name?.toLowerCase() === "fast",
  );
}
export function resolveSpeed(model: Obj, value: string): string | null {
  if (["default", "off", "standard"].includes(value.toLowerCase())) return null;
  const tier =
    speedTiers(model).find(
      (t) => t.id === value || t.name?.toLowerCase() === value.toLowerCase(),
    ) || (["fast", "priority"].includes(value) ? fastTier(model) : undefined);
  if (!tier)
    throw new Error("该模型未提供这个速度档位，请使用页面中的可选项。");
  return tier.id;
}
export function validateSettings(
  models: Obj[],
  currentModel: string,
  patch: Obj,
): Obj {
  const model = findModel(models, patch.model || currentModel);
  if (!model) throw new Error("模型目录尚未加载，或当前模型不在目录中。");
  const result = { ...patch };
  if (result.model) result.model = modelName(model);
  if (
    result.effort &&
    !model.supportedReasoningEfforts?.some(
      (e: Obj) => e.reasoningEffort === result.effort,
    )
  )
    throw new Error("该模型未提供这个推理强度，请使用页面中的可选项。");
  if (typeof result.serviceTier === "string")
    result.serviceTier = resolveSpeed(model, result.serviceTier);
  return result;
}
export function modelCommand(args: string[]): Obj {
  const patch: Obj = {};
  for (const arg of args) {
    if (arg.startsWith("--reasoning=")) patch.effort = arg.slice(12);
    else if (arg.startsWith("--speed=")) patch.serviceTier = arg.slice(8);
    else if (!arg.startsWith("--") && !patch.model) patch.model = arg;
    else throw new Error("用法：/model 模型名 --reasoning=high --speed=fast");
  }
  if (Object.values(patch).some((v) => v === ""))
    throw new Error("命令选项不能为空。");
  return patch;
}

const start = "<send_user_message_question_reply>";
const end = "</send_user_message_question_reply>";
export const questionId = (item: string, index: number) =>
  JSON.stringify(["request_user_input_async", item, index]);
export function questionAnswered(item: Obj, answered: Set<string>): boolean {
  return Array.isArray(item.questions) && item.questions.length > 0 &&
    (answered.has(item.id) || item.questions.every((_: Obj, i: number) => answered.has(questionId(item.id, i))));
}
export function questionReply(
  item: Obj,
  answers: Record<string, string>,
): string {
  return (
    start +
    "\n" +
    JSON.stringify(
      item.questions.map((q: Obj, i: number) => ({
        questionItemId: questionId(item.id, i),
        question: q.title,
        answer: answers[String(i)],
      })),
    ) +
    "\n" +
    end
  );
}
export function parseReplies(text: string): Obj[] {
  const t = text.trim();
  if (!t.startsWith(start) || !t.endsWith(end)) return [];
  try {
    const payload = JSON.parse(t.slice(start.length, -end.length));
    const rows = Array.isArray(payload) ? payload : [payload];
    return rows.length &&
      rows.every(
        (r) =>
          r &&
          [r.questionItemId, r.question, r.answer].every(
            (s) => typeof s === "string",
          ),
      )
      ? rows
      : [];
  } catch {
    return [];
  }
}
export function answeredQuestions(turns: Obj[]): Set<string> {
  return new Set(
    turns.flatMap((t) =>
      (t.items || [])
        .filter((i: Obj) => i.type === "userMessage")
        .flatMap((i: Obj) =>
          (i.content || []).flatMap((c: Obj) =>
            parseReplies(c.text || "").map((r) => r.questionItemId),
          ),
        ),
    ),
  );
}

// One instance per device/thread selection. Tool details remain independently
// lazy; these cursors track only the small conversation projection.
export class ConversationSync {
  pages = new Map<string, { after: string | null; cursor: string | null; status: string | null }>();
  answered = new Set<string>();
  ready = false;
  tail: Promise<void> = Promise.resolve();

  sync(
    turns: Obj[],
    read: (params: Obj) => Promise<Obj>,
    current: () => boolean,
    receive: (turnId: string, items: Obj[]) => void,
  ): Promise<void> {
    const run = async () => {
      if (!current()) return;
      this.ready = false;
      // Newest first so answers in later turns are known before old questions.
      for (const turn of [...turns].reverse()) {
        const page = this.pages.get(turn.id) || { after: null, cursor: null, status: null };
        if (page.status === turn.status && turn.status !== "inProgress") continue;
        do {
          if (!current()) return;
          const result = await read({ turnId: turn.id, cursor: page.cursor, after: page.after });
          if (!current()) return;
          const items = result.items || [];
          for (const id of answeredQuestions([{ items }])) this.answered.add(id);
          receive(turn.id, items);
          if (result.nextCursor && result.nextCursor === page.cursor)
            throw new Error("会话同步游标未前进，请重试同步。");
          page.after = result.after || page.after;
          page.cursor = result.nextCursor || null;
          this.pages.set(turn.id, page);
        } while (page.cursor);
        page.status = turn.status;
      }
      if (current()) this.ready = true;
    };
    const job = this.tail.then(run);
    this.tail = job.catch(() => {});
    return job;
  }
}
