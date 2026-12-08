import React, { useId, useContext } from "react";
import { Button } from "animal-island-ui";
import { ArrowDownIcon } from "naive-icons";
import type { Obj } from "./api";
import { QuestionActions } from "./questions";
import { questionAnswered } from "./interactions";
import { Item, Diff, Plan } from "./message-item";
import { duration, status, turnMessages } from "./timeline";
export function TurnCard({
  turn,
  page = {},
  open,
  online,
  onToggle,
  onLoad,
  questions = {},
  onQuestions,
}: {
  turn: Obj;
  page?: Obj;
  open: boolean;
  online: boolean;
  onToggle: () => void;
  onLoad: () => void;
  questions?: Obj;
  onQuestions?: () => void;
}) {
  const id = useId();
  const { answered } = useContext(QuestionActions);
  const resolvedQuestions = new Set<string>((turn.items || []).filter((item: Obj) => questionAnswered(item, answered)).map((item: Obj) => item.id));
  const { users, answers, process, latest } = turnMessages(turn, resolvedQuestions);
  const running = turn.status === "inProgress";
  const calls = process.filter(
    (item) =>
      !["agentMessage", "reasoning", "plan", "contextCompaction"].includes(
        item.type,
      ),
  ).length;
  return (
    <section
      className={"turn" + (running ? " turn-running" : "")}
      data-turn-id={turn.id}
    >
      <div className="turn-prompts">
        {users.map((item) => (
          <Item key={item.id} item={item} />
        ))}
      </div>
      <div className="turn-work">
        <Button
          type="text"
          className="turn-toggle"
          aria-expanded={open}
          aria-controls={id}
          onClick={onToggle}
          icon={
            <span className={"turn-chevron" + (open ? " expanded" : "")}>
              <ArrowDownIcon />
            </span>
          }
        >
          <span className="turn-meta">
            {running && (
              <span className="working-indicator" aria-hidden="true" />
            )}
            <strong>
              {running
                ? "执行中"
                : turn.status === "completed"
                  ? "已工作"
                  : status(turn.status)}
            </strong>
            {turn.durationMs != null && (
              <span>{duration(turn.durationMs)}</span>
            )}
            {calls > 0 && (
              <span className="turn-call-count">
                {page.cursor ? "已加载 " : ""}
                {calls} 次调用
              </span>
            )}
            <span className="turn-toggle-label">
              {open ? "收起过程" : "查看过程"}
            </span>
          </span>
        </Button>
        {!open && running && latest?.text && (
          <div className="live-progress">
            <Item item={latest} />
          </div>
        )}
        <div id={id} className="turn-content" hidden={!open}>
          {open && (
            <>
              {page.loading && (
                <p className="muted" role="status">
                  正在加载这一轮的执行记录…
                </p>
              )}
              {page.error && (
                <div className="error" role="alert">
                  {page.error}
                  <Button
                    size="small"
                    disabled={!online || page.loading}
                    onClick={onLoad}
                  >
                    重试读取
                  </Button>
                </div>
              )}
              {page.loaded && page.cursor && (
                <Button
                  size="small"
                  loading={page.loading}
                  disabled={!online || page.loading}
                  onClick={onLoad}
                >
                  加载这轮更早的记录
                </Button>
              )}
              {!page.loaded && !page.loading && !page.error && (
                <p className="muted">设备离线，恢复连接后可读取这一轮。</p>
              )}
              {turn.plan && (
                <Plan steps={turn.plan} explanation={turn.planExplanation} />
              )}
              {process.map((item) => (
                <Item key={item.id} item={item} />
              ))}
              {page.loaded && !process.length && (
                <p className="muted">
                  {running
                    ? "任务仍在执行，正在等待调用记录…"
                    : "这一轮没有额外的执行记录。"}
                </p>
              )}
              {turn.diff && (
                <details className="tool turn-diff">
                  <summary>本轮修改汇总</summary>
                  <Diff text={turn.diff} />
                </details>
              )}
            </>
          )}
        </div>
      </div>
      <div className="turn-answer">
        {answers.map((item) => (
          <Item key={item.id} item={item} />
        ))}
      </div>
      {(questions.cursor || questions.error) && (
        <div className="question-history">
          {questions.error && (
            <p className="error" role="alert">
              提问同步失败：{questions.error}
            </p>
          )}
          <Button
            size="small"
            disabled={!online || questions.loading}
            onClick={onQuestions}
          >
            {questions.loading
              ? "正在检查提问…"
              : questions.error
                ? "重试同步提问"
                : "检查本轮更早的提问"}
          </Button>
        </div>
      )}
      {turn.error && (
        <p className="error" role="alert">
          {turn.error.message || JSON.stringify(turn.error)}
        </p>
      )}
    </section>
  );
}
