import React, { useId } from "react";
import { Button } from "animal-island-ui";
import { ArrowDownIcon } from "naive-icons";
import type { Obj } from "./api";
import { Item, Diff, Plan } from "./message-item";
import { duration, status, turnPreview } from "./timeline";
export function TurnCard({
  turn,
  page = {},
  open,
  online,
  onToggle,
  onLoad,
}: {
  turn: Obj;
  page?: Obj;
  open: boolean;
  online: boolean;
  onToggle: () => void;
  onLoad: () => void;
}) {
  const id = useId();
  return (
    <section className="turn" data-turn-id={turn.id}>
      <Button
        type="text"
        block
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
        <span className="turn-summary">
          <span className="turn-meta">
            <strong>{status(turn.status)}</strong>
            {turn.startedAt && (
              <span>{new Date(turn.startedAt * 1000).toLocaleString()}</span>
            )}
            {turn.durationMs != null && (
              <span>{duration(turn.durationMs)}</span>
            )}
            <span className="turn-toggle-label">
              {open ? "收起整轮" : "展开整轮"}
            </span>
          </span>
          <span className="turn-preview">{turnPreview(turn)}</span>
        </span>
      </Button>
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
            {turn.items?.map((it: Obj) => (
              <Item key={it.id} item={it} expanded />
            ))}
            {page.loaded && !turn.items?.length && (
              <p className="muted">
                {turn.status === "inProgress"
                  ? "任务仍在执行，正在等待调用记录…"
                  : "这一轮没有可读取的执行记录。"}
              </p>
            )}
            {turn.diff && (
              <section className="tool">
                <strong>本轮修改汇总</strong>
                <Diff text={turn.diff} />
              </section>
            )}
            {turn.error && (
              <p className="error">
                {turn.error.message || JSON.stringify(turn.error)}
              </p>
            )}
          </>
        )}
      </div>
    </section>
  );
}
