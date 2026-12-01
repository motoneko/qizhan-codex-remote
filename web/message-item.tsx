import React, { useState } from "react";
import { CopyButton } from "./copy-button";
import type { Obj } from "./api";
import { Markdown } from "./markdown";
import { AsyncQuestions } from "./questions";
import { parseReplies } from "./interactions";
import { status, duration } from "./timeline";
export function Diff({ text }: { text: string }) {
  return (
    <pre className="diff" aria-label="代码差异">
      <code>
        {text.split("\n").map((line, i) => (
          <span
            key={i}
            className={
              line.startsWith("@@")
                ? "diff-heading"
                : line.startsWith("+") && !line.startsWith("+++")
                  ? "diff-added"
                  : line.startsWith("-") && !line.startsWith("---")
                    ? "diff-removed"
                    : ""
            }
          >
            {line + "\n"}
          </span>
        ))}
      </code>
    </pre>
  );
}
const safeImage = (url: any) =>
  typeof url === "string" &&
  /^data:image\/(png|jpe?g|webp|gif);base64,/i.test(url)
    ? url
    : undefined;
function Content({ rows }: { rows: Obj[] }) {
  return (
    <>
      {rows.map((c, i) =>
        c.text ? (
          <Markdown
            key={i}
            text={
              parseReplies(c.text).length
                ? parseReplies(c.text)
                    .map(
                      (r) =>
                        `> ${r.question.replace(/\n/g, "\n> ")}\n\n${r.answer}`,
                    )
                    .join("\n\n")
                : c.text
            }
          />
        ) : safeImage(
            c.url ||
              c.imageUrl ||
              (c.data && `data:${c.mimeType};base64,${c.data}`),
          ) ? (
          <img
            key={i}
            className="message-image"
            src={safeImage(
              c.url || c.imageUrl || `data:${c.mimeType};base64,${c.data}`,
            )}
            alt="会话图片"
          />
        ) : (
          <p className="path" key={i}>
            {c.path || c.uri || c.name || "附件"}
            {c.type === "localImage" ? "（图片保存在本机）" : ""}
          </p>
        ),
      )}
    </>
  );
}
export function Plan({
  steps,
  explanation,
}: {
  steps: Obj[];
  explanation?: string;
}) {
  return (
    <section className="plan">
      <strong>任务计划</strong>
      {explanation && <p>{explanation}</p>}
      <ol>
        {steps.map((s, i) => (
          <li key={i} data-state={s.status}>
            <span>{s.step}</span>
            <small>{status(s.status)}</small>
          </li>
        ))}
      </ol>
    </section>
  );
}
function CommandExecution({ item }: { item: Obj }) {
  const [open, setOpen] = useState(false);
  const command = item.command || "等待命令信息…";
  const preview = command.replace(/\s+/g, " ").trim();
  return (
    <details
      className="tool tool-commandExecution"
      open={open}
      onToggle={(event) => setOpen(event.currentTarget.open)}
    >
      <summary>
        <span className="command-summary">
          <span>命令执行</span>
          <code>
            {preview.length > 200 ? preview.slice(0, 200) + "…" : preview}
          </code>
        </span>
        <small className="command-status">
          <span>{status(item.status)}</span>
          {item.exitCode != null && item.exitCode !== 0 && (
            <span>退出码 {item.exitCode}</span>
          )}
          {item.durationMs != null && <span>{duration(item.durationMs)}</span>}
        </small>
      </summary>
      {open && (
        <>
          <div className="message-label">
            <span>命令</span>
            <CopyButton text={item.command || ""} label="复制命令" />
          </div>
          <pre className="command">
            <code>{command}</code>
          </pre>
          {item.cwd && <p className="path">目录：{item.cwd}</p>}
          {item.aggregatedOutput != null && (
            <pre className="command-output">
              <code>{item.aggregatedOutput || "（无输出）"}</code>
            </pre>
          )}
          <p className="tool-meta">
            {item.exitCode != null
              ? `退出码 ${item.exitCode}`
              : status(item.status)}{" "}
            {duration(item.durationMs)}
          </p>
          {item.error && (
            <p className="error" role="alert">
              {typeof item.error === "string"
                ? item.error
                : item.error.message || JSON.stringify(item.error)}
            </p>
          )}
        </>
      )}
    </details>
  );
}
export function Item({
  item,
  expanded = false,
}: {
  item: Obj;
  expanded?: boolean;
}) {
  const [toolOpen, setToolOpen] = useState(expanded);
  if (item.type === "userMessage")
    return (
      <article className="message user">
        <div className="message-label">
          <strong className="sr-only">你</strong>
          <CopyButton
            text={(item.content || [])
              .map((c: Obj) => c.text || "")
              .filter(Boolean)
              .join("\n")}
            label="复制指令"
          />
        </div>
        <Content rows={item.content || []} />
      </article>
    );
  if (item.type === "agentMessage")
    return (
      <article
        className={
          "message assistant" +
          (item.phase === "commentary" ? " commentary" : "")
        }
      >
        <div className="message-label">
          <strong className="sr-only">
            {item.phase === "commentary" ? "Codex · 进度" : "Codex"}
          </strong>
          <CopyButton text={item.text || ""} label="复制回复" />
        </div>
        <Markdown text={item.text || ""} />
        <AsyncQuestions item={item} />
        {item.delivery?.status === "blocked" && (
          <p className="error">这条回复未能交付。</p>
        )}
      </article>
    );
  if (item.type === "reasoning")
    return (
      <details
        className="tool reasoning"
        open={toolOpen}
        onToggle={(event) => setToolOpen(event.currentTarget.open)}
      >
        <summary>
          <span>推理摘要</span>
          <small className="reasoning-preview">
            {(item.summary || []).join(" ").slice(0, 90)}
          </small>
        </summary>
        {toolOpen && (
          <Markdown
            text={(item.summary || []).join("\n\n") || "尚无可显示的推理摘要。"}
          />
        )}
      </details>
    );
  if (item.type === "plan")
    return (
      <section className="plan">
        <strong>任务计划</strong>
        <Markdown text={item.text || ""} />
        <AsyncQuestions item={item} />
      </section>
    );
  if (item.type === "contextCompaction")
    return (
      <p className="system-event">上下文已压缩，任务继续使用保留的摘要。</p>
    );
  if (item.type === "enteredReviewMode" || item.type === "exitedReviewMode")
    return (
      <section className="system-event">
        <strong>
          {item.type === "enteredReviewMode" ? "进入代码审查" : "代码审查结束"}
        </strong>
        <Markdown text={item.review || ""} />
      </section>
    );
  if (item.type === "commandExecution") return <CommandExecution item={item} />;
  const labels: Obj = {
    fileChange: "文件修改",
    mcpToolCall: "工具调用",
    dynamicToolCall: "工具调用",
    functionCallOutput: "工具结果",
    webSearch: "网页搜索",
    collabAgentToolCall: "协作任务",
    subAgentActivity: "子任务",
    imageView: "查看图片",
    imageGeneration: "图片生成",
    sleep: "等待",
    hookPrompt: "运行钩子",
  };
  const toolName = [item.server || item.namespace, item.tool || item.name]
    .filter(Boolean)
    .join(" / ");
  const common = (
    <>
      {item.durationMs != null && (
        <small>耗时 {duration(item.durationMs)}</small>
      )}
      {item.error && (
        <p className="error" role="alert">
          {typeof item.error === "string"
            ? item.error
            : item.error.message || JSON.stringify(item.error)}
        </p>
      )}
    </>
  );
  return (
    <details
      className={"tool tool-" + item.type}
      open={toolOpen}
      onToggle={(event) => setToolOpen(event.currentTarget.open)}
    >
      <summary>
        <span>
          {labels[item.type] || "其他记录"}
          {toolName ? " · " + toolName : ""}
          {item.type === "fileChange" && item.changes?.length
            ? ` · ${item.changes.length} 个文件`
            : ""}
        </span>
        {item.status && <small>{status(item.status)}</small>}
      </summary>
      {toolOpen && (
        <>
          {item.type === "fileChange" ? (
            <>
              {(item.changes || []).map((c: Obj, i: number) => (
                <section className="file-change" key={i}>
                  <strong>
                    {({ add: "新增", delete: "删除", update: "修改" } as Obj)[
                      c.kind?.type
                    ] || "修改"}{" "}
                    · {c.path}
                  </strong>
                  {c.kind?.move_path && (
                    <p className="path">移动到 {c.kind.move_path}</p>
                  )}
                  <Diff text={c.diff || ""} />
                </section>
              ))}
              {item.output && <pre>{item.output}</pre>}
            </>
          ) : item.type === "mcpToolCall" || item.type === "dynamicToolCall" ? (
            <>
              {item.progress && <p role="status">{item.progress}</p>}
              <details className="tool-arguments" open>
                <summary>调用参数</summary>
                <pre>{JSON.stringify(item.arguments, null, 2)}</pre>
              </details>
              <Content rows={item.result?.content || item.contentItems || []} />
              {item.result?.structuredContent && (
                <pre>
                  {JSON.stringify(item.result.structuredContent, null, 2)}
                </pre>
              )}
              {common}
            </>
          ) : item.type === "functionCallOutput" ? (
            <>
              {typeof item.output === "string" ? (
                <Markdown text={item.output} />
              ) : (
                <pre>{JSON.stringify(item.output, null, 2)}</pre>
              )}
            </>
          ) : item.type === "webSearch" ? (
            <>
              <p>搜索：{item.query || item.action?.query || "网页资料"}</p>
              {(item.results || []).map((r: Obj, i: number) => (
                <p key={i}>
                  {/^https?:\/\//i.test(r.url || "") ? (
                    <a href={r.url} target="_blank" rel="noreferrer noopener">
                      {r.title || r.url}
                    </a>
                  ) : (
                    r.title
                  )}
                  {r.snippet && <span> — {r.snippet}</span>}
                </p>
              ))}
            </>
          ) : item.type === "collabAgentToolCall" ? (
            <>
              <p>{item.prompt}</p>
              {Object.entries(item.agentsStates || {}).map(([id, value]) => {
                const state = value as Obj;
                return (
                  <div className="subagent" key={id}>
                    <p className="path">
                      {id} · {status(state.status)}
                    </p>
                    {state.message && <Markdown text={state.message} />}
                  </div>
                );
              })}
              {common}
            </>
          ) : item.type === "subAgentActivity" ? (
            <p>
              {item.agentPath} · {item.kind} {item.model}
            </p>
          ) : item.type === "imageView" || item.type === "imageGeneration" ? (
            <>
              {safeImage(item.result) ? (
                <img
                  className="message-image"
                  src={safeImage(item.result)}
                  alt="生成图片"
                />
              ) : item.type === "imageGeneration" &&
                typeof item.result === "string" &&
                /^[A-Za-z0-9+/=\s]+$/.test(item.result) ? (
                <img
                  className="message-image"
                  src={"data:image/png;base64," + item.result}
                  alt="生成图片"
                />
              ) : (
                <p className="path">
                  图片保存在本机：
                  {item.savedPath || item.path || item.fileId || "路径未上报"}
                </p>
              )}
              {item.revisedPrompt && <Markdown text={item.revisedPrompt} />}
              <p>{item.failure?.message}</p>
            </>
          ) : (
            <pre>{JSON.stringify(item, null, 2)}</pre>
          )}
        </>
      )}
    </details>
  );
}
