import React, { useState, useEffect, useId, useRef } from "react";
import { createRoot } from "react-dom/client";
import { Button, Tag } from "animal-island-ui";
import {
  AlertCircleIcon,
  ArrowUpIcon,
  ClockIcon,
  LeafIcon,
  LockIcon,
  MaximizeIcon,
  MinimizeIcon,
  RefreshIcon,
  SendIcon,
  ShieldAlertIcon,
  StopCircleIcon,
  UnlinkIcon,
} from "naive-icons";
import "animal-island-ui/style";
import "./style.css";
import "./share.css";
import type { Obj } from "./api";
import { TurnCard } from "./turn-card";
import { Approval } from "./approval";
import { PasswordInput } from "./password-input";
import { mergeHistory, mergeItems, applyTimelineEvent } from "./timeline";

const base = location.pathname.replace(/\/*$/, "/");
const initialSecret = location.hash.slice(1);
const tab = crypto.randomUUID();

function ShareApp() {
  const passwordId = useId();
  const [password, setPassword] = useState(""),
    [unlocked, setUnlocked] = useState(false),
    [joining, setJoining] = useState(false),
    [joinError, setJoinError] = useState("");
  const [session, setSession] = useState<Obj | null>(null),
    [thread, setThread] = useState<Obj>({}),
    [turns, setTurns] = useState<Obj[]>([]),
    [pending, setPending] = useState<Obj[]>([]),
    [queue, setQueue] = useState<Obj[]>([]),
    [cursor, setCursor] = useState<string | null>(null),
    [open, setOpen] = useState<Record<string, boolean>>({}),
    [pages, setPages] = useState<Obj>({}),
    [draft, setDraft] = useState(""),
    [error, setError] = useState(""),
    [invalid, setInvalid] = useState(false),
    [busy, setBusy] = useState(false),
    [ready, setReady] = useState(false),
    [full, setFull] = useState(false);
  const historyLoaded = useRef(false),
    cursorRef = useRef<string | null>(null),
    seq = useRef(0),
    version = useRef(0),
    pendingVersion = useRef(0),
    activeRef = useRef<Obj | null>(null),
    stopped = useRef(false),
    refreshing = useRef(false),
    attempts = useRef(new Map<string, string>()),
    bottom = useRef<HTMLDivElement>(null),
    follow = useRef(true);
  const active = turns.find((t) => t.status === "inProgress");
  activeRef.current = active || null;
  const canWrite = !!session?.online && !busy && ready && !invalid;

  function clear() {
    stopped.current = true;
    setInvalid(true);
    setSession(null);
    setThread({});
    setTurns([]);
    setPending([]);
    setQueue([]);
    setDraft("");
    document.title = "共享会话";
  }

  useEffect(() => {
    if (!unlocked || invalid || !session) return;
    const title = thread.name || session.title;
    document.title = title ? `${title} · 共享会话` : "共享会话";
  }, [unlocked, invalid, session, thread.name]);

  async function api(path: string, body?: unknown) {
    const res = await fetch(base + "api/" + path, {
      method: body === undefined ? "GET" : "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: body === undefined ? {} : { "Content-Type": "application/json" },
      body: body === undefined ? undefined : JSON.stringify(body),
      signal: AbortSignal.timeout(50000),
    });
    if (res.status === 401 || res.status === 403) {
      clear();
      throw new Error("分享链接无效、已撤销或已过期。请联系分享者获取新链接。");
    }
    const data = await res.json();
    if (!res.ok) throw new Error(data.error || "请求失败");
    return data;
  }

  async function rpc(method: string, params: Obj = {}, write = false) {
    const key = JSON.stringify({ method, params });
    let command = write ? attempts.current.get(key) : undefined;
    if (!command) {
      command = crypto.randomUUID();
      if (write) attempts.current.set(key, command);
    }
    const out = await api("rpc", { command, tab, rpc: { method, params } });
    if (out.error) throw new Error(out.error.message);
    if (write) attempts.current.delete(key);
    return out.result || {};
  }

  async function sync(more = false) {
    if (refreshing.current || stopped.current) return;
    refreshing.current = true;
    try {
      const s = await api("session");
      if (stopped.current) return;
      setSession(s);
      if (!s.online) {
        setReady(false);
        return;
      }
      const v = version.current,
        pv = pendingVersion.current;
      const [detail, h, state] = await Promise.all([
        rpc("thread/read", { threadId: s.thread }),
        rpc("thread/turns/list", {
          threadId: s.thread,
          limit: 8,
          sortDirection: "desc",
          itemsView: "summary",
          cursor: more ? cursorRef.current : null,
        }),
        rpc("bridge/state"),
      ]);
      if (stopped.current) return;
      setThread(detail.thread || {});
      setTurns((old) =>
        mergeHistory(
          old,
          (h.data || []).reverse(),
          more,
          v !== version.current,
        ),
      );
      if (more || !historyLoaded.current) {
        historyLoaded.current = true;
        cursorRef.current = h.nextCursor || null;
        setCursor(cursorRef.current);
      }
      if (pv === pendingVersion.current) setPending(state.pending || []);
      setQueue(state.queue || []);
      setReady(true);
    } finally {
      refreshing.current = false;
    }
  }

  async function action(fn: () => Promise<void>) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await fn();
    } catch (e: any) {
      if (!stopped.current) setError(e.message);
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => {
    if (!unlocked) return;
    let timer: ReturnType<typeof setTimeout>;
    let disposed = false,
      polling = false;
    async function poll() {
      if (polling) return;
      polling = true;
      try {
        const ev = await api("events?after=" + seq.current);
        if (disposed || stopped.current) return;
        seq.current = ev.cursor;
        for (const item of ev.events || []) {
          if (item.rpc) {
            version.current++;
            setTurns((old) =>
              applyTimelineEvent(old, item.rpc.method, item.rpc.params || {}),
            );
          }
        }
        await sync();
      } catch (e: any) {
        if (!stopped.current) setError(e.message);
      } finally {
        polling = false;
        if (!disposed && !stopped.current)
          timer = setTimeout(poll, document.hidden ? 5000 : 1500);
      }
    }
    void poll();
    const wake = () => {
      if (!document.hidden && !disposed && !stopped.current) {
        clearTimeout(timer);
        void poll();
      }
    };
    document.addEventListener("visibilitychange", wake);
    return () => {
      disposed = true;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", wake);
    };
  }, [unlocked]);

  useEffect(() => {
    if (follow.current) bottom.current?.scrollIntoView({ block: "nearest" });
  }, [turns, pending, queue]);

  async function loadItems(t: Obj, more = false) {
    if (!session) return;
    setPages((p: Obj) => ({ ...p, [t.id]: { ...p[t.id], loading: true } }));
    try {
      const res = await rpc("thread/items/list", {
        threadId: session.thread,
        turnId: t.id,
        limit: 30,
        cursor: more ? pages[t.id]?.cursor : null,
        sortDirection: "desc",
      });
      if (stopped.current) return;
      setTurns((old) =>
        old.map((row) =>
          row.id === t.id
            ? {
                ...row,
                items: mergeItems(
                  row.items,
                  (res.data || [])
                    .map((entry: Obj) => entry.item || entry)
                    .reverse(),
                  more,
                ),
                itemsLoaded: true,
              }
            : row,
        ),
      );
      setPages((p: Obj) => ({
        ...p,
        [t.id]: { cursor: res.nextCursor, loaded: true },
      }));
    } catch (e: any) {
      setPages((p: Obj) => ({
        ...p,
        [t.id]: { loading: false, error: e.message },
      }));
    }
  }

  async function connect() {
    if ((thread.status?.type || thread.status) === "notLoaded") {
      const out = await rpc(
        "thread/resume",
        { threadId: session!.thread },
        true,
      );
      setThread(out.thread || thread);
    }
  }

  async function send() {
    if (!draft.trim() || !canWrite) return;
    const text = draft;
    await connect();
    const running = activeRef.current;
    await rpc(
      running ? "bridge/queue/add" : "turn/start",
      {
        threadId: session!.thread,
        input: [{ type: "text", text }],
        ...(running ? { waitForTurn: running.id } : {}),
      },
      true,
    );
    setDraft((old) => (old === text ? "" : old));
    follow.current = true;
    await sync();
  }

  useEffect(() => {
    if (initialSecret) return;
    void fetch(base + "api/session", {
      credentials: "same-origin",
      cache: "no-store",
    })
      .then((res) => {
        if (res.ok) setUnlocked(true);
        else setJoinError("请使用分享者提供的完整链接。");
      })
      .catch(() => setJoinError("网络暂时不可用，请重试。"));
  }, []);

  async function join() {
    if (joining) return;
    setJoining(true);
    setJoinError("");
    try {
      const res = await fetch(base + "api/join", {
        method: "POST",
        credentials: "same-origin",
        cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ secret: initialSecret, password }),
        signal: AbortSignal.timeout(15000),
      });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error || "密码验证失败");
      setPassword("");
      history.replaceState(null, "", location.pathname);
      setUnlocked(true);
    } catch (e: any) {
      setJoinError(e.message);
    } finally {
      setJoining(false);
    }
  }

  if (!unlocked)
    return (
      <main className="share-gate">
        <section className="share-gate-card" aria-labelledby="share-gate-title">
          <div className="share-gate-emblem" aria-hidden="true">
            <LockIcon size={24} color="currentColor" />
          </div>
          <h1 id="share-gate-title">共享会话</h1>
          <p className="share-gate-desc">
            请输入分享者设置的独立密码。验证后可查看会话、发送指令和处理审批。
          </p>
          <form
            className="share-gate-form"
            aria-busy={joining}
            onSubmit={(e) => {
              e.preventDefault();
              void join();
            }}
          >
            <div className="share-field">
              <label className="share-field-label" htmlFor={passwordId}>
                分享密码
              </label>
              <PasswordInput
                id={passwordId}
                name="password"
                size="large"
                autoComplete="current-password"
                placeholder="输入分享者提供的密码"
                value={password}
                maxLength={128}
                disabled={joining || !initialSecret}
                status={joinError ? "error" : undefined}
                onChange={(e) => setPassword(e.target.value)}
              />
            </div>
            {joinError && (
              <p role="alert" className="share-alert share-alert-error">
                <AlertCircleIcon
                  size={16}
                  color="currentColor"
                  aria-hidden="true"
                />
                <span>{joinError}</span>
              </p>
            )}
            <Button
              htmlType="submit"
              type="primary"
              size="large"
              block
              loading={joining}
              disabled={joining || !password || !initialSecret}
            >
              {joining ? "验证中…" : "进入会话"}
            </Button>
          </form>
        </section>
      </main>
    );

  if (invalid)
    return (
      <main className="share-gate">
        <section
          className="share-gate-card share-gate-card-centered"
          aria-labelledby="share-invalid-title"
        >
          <div className="share-gate-emblem is-error" aria-hidden="true">
            <UnlinkIcon size={24} color="currentColor" />
          </div>
          <h1 id="share-invalid-title">分享不可用</h1>
          <p className="share-gate-desc">
            链接无效、已撤销或已过期。请联系分享者获取新链接。
          </p>
        </section>
      </main>
    );

  if (!session)
    return (
      <main className="share-gate">
        <section
          className="share-gate-card share-gate-card-centered"
          aria-labelledby="share-loading-title"
        >
          <div className="share-gate-emblem" aria-hidden="true">
            <LeafIcon size={24} color="currentColor" />
          </div>
          <h1 id="share-loading-title">共享会话</h1>
          <p
            role={error ? "alert" : "status"}
            className={
              error ? "share-alert share-alert-error" : "share-gate-desc"
            }
          >
            {error && (
              <AlertCircleIcon
                size={16}
                color="currentColor"
                aria-hidden="true"
              />
            )}
            <span>{error || "正在连接…"}</span>
          </p>
          {error && (
            <Button type="primary" onClick={() => location.reload()}>
              重试
            </Button>
          )}
        </section>
      </main>
    );

  return (
    <main
      className={"share-workspace" + (full ? " share-full" : "")}
      aria-busy={busy}
    >
      <header className="conversation-head">
        <div className="share-head-main">
          <div className="share-head-eyebrow">
            <span className="share-brand-pill">
              <LeafIcon size={15} color="currentColor" aria-hidden="true" />
              <span>agy · 共享会话</span>
            </span>
            <Tag
              size="small"
              variant="soft"
              color={
                !session.online ? "default" : active ? "app-teal" : "app-green"
              }
            >
              {!session.online ? "设备离线" : active ? "执行中" : "在线"}
            </Tag>
          </div>
          <h1>{thread.name || session.title || "共享会话"}</h1>
        </div>
        <div className="row share-head-actions">
          <Button
            size="middle"
            icon={
              full ? (
                <MinimizeIcon
                  size={16}
                  color="currentColor"
                  aria-hidden="true"
                />
              ) : (
                <MaximizeIcon
                  size={16}
                  color="currentColor"
                  aria-hidden="true"
                />
              )
            }
            onClick={() => setFull((v) => !v)}
          >
            {full ? "退出全屏" : "网页全屏"}
          </Button>
          <Button
            size="middle"
            disabled={busy}
            icon={
              <RefreshIcon size={16} color="currentColor" aria-hidden="true" />
            }
            onClick={() => void action(() => sync())}
          >
            同步
          </Button>
        </div>
      </header>

      <div className="share-scope">
        <span className="share-scope-item">
          <ShieldAlertIcon size={14} color="currentColor" aria-hidden="true" />
          <span>可操作此会话，含发送指令和执行审批</span>
        </span>
        <span className="share-scope-item share-scope-expiry">
          <ClockIcon size={14} color="currentColor" aria-hidden="true" />
          <span>有效至 {new Date(session.expires * 1000).toLocaleString()}</span>
        </span>
      </div>

      {error && (
        <div className="share-error-wrap">
          <p role="alert" className="error share-alert share-alert-error">
            <AlertCircleIcon
              size={16}
              color="currentColor"
              aria-hidden="true"
            />
            <span>{error}</span>
          </p>
        </div>
      )}

      <section
        className="share-timeline"
        aria-label="会话消息"
        onScroll={(e) => {
          const el = e.currentTarget;
          follow.current =
            el.scrollHeight - el.scrollTop - el.clientHeight < 100;
        }}
      >
        <div className="share-timeline-inner">
          {cursor && (
            <div className="share-history-load">
              <Button
                disabled={busy}
                icon={
                  <ArrowUpIcon
                    size={15}
                    color="currentColor"
                    aria-hidden="true"
                  />
                }
                onClick={() => void action(() => sync(true))}
              >
                加载更早记录
              </Button>
            </div>
          )}

          {!ready && (
            <p role="status" className="share-status-banner">
              {session.online
                ? "正在同步会话…"
                : "分享者的设备离线，重新上线后会自动恢复。"}
            </p>
          )}

          {ready && !turns.length && !pending.length && !queue.length && (
            <p className="share-empty-state muted">
              这个会话还没有消息，可以在下方发送指令。
            </p>
          )}

          {turns.map((t) => (
            <TurnCard
              key={t.id}
              turn={t}
              page={pages[t.id]}
              open={!!open[t.id]}
              online={session.online}
              onToggle={() => {
                setOpen((v) => ({ ...v, [t.id]: !v[t.id] }));
                if (!open[t.id]) void loadItems(t);
              }}
              onLoad={() => void loadItems(t, true)}
            />
          ))}

          {pending.length > 0 && (
            <div className="share-pending-list" aria-label="待处理请求">
              {pending.map((p) => (
                <Approval
                  key={JSON.stringify(p.id)}
                  request={p}
                  disabled={!canWrite}
                  onRespond={async (id, result) => {
                    setError("");
                    try {
                      await rpc(
                        "bridge/respond",
                        { requestId: id, result },
                        true,
                      );
                      pendingVersion.current++;
                      setPending((old) => old.filter((v) => v.id !== id));
                      await sync();
                    } catch (e: any) {
                      setError(e.message);
                      await sync();
                      throw e;
                    }
                  }}
                />
              ))}
            </div>
          )}

          {queue.length > 0 && (
            <section className="share-queue-list" aria-label="待执行队列">
              <div className="share-queue-head">
                <span>待执行队列 · {queue.length}</span>
              </div>
              {queue.map((q) => (
                <div key={q.id} className="share-link-row share-queue-item">
                  <span className="share-queue-text">
                    {q.input?.map((i: Obj) => i.text).join("\n")}
                    <small className="share-queue-status">
                      {" "}
                      · {q.status === "queued" ? "排队中" : q.status}
                    </small>
                  </span>
                  <Button
                    size="small"
                    disabled={!canWrite}
                    onClick={() =>
                      void action(async () => {
                        await rpc(
                          "bridge/queue/remove",
                          { threadId: session.thread, id: q.id },
                          true,
                        );
                        await sync();
                      })
                    }
                  >
                    移除队列
                  </Button>
                </div>
              ))}
            </section>
          )}

          <div ref={bottom} />
        </div>
      </section>

      <form
        className="share-composer"
        aria-busy={busy}
        onSubmit={(e) => {
          e.preventDefault();
          void action(send);
        }}
      >
        <div className="share-composer-inner">
          <textarea
            aria-label="发送指令"
            placeholder={
              active
                ? "补充指令将在当前任务完成后执行"
                : "向这个 agy 会话发送指令"
            }
            value={draft}
            maxLength={100000}
            onChange={(e) => setDraft(e.target.value)}
            onKeyDown={(e) => {
              if (
                (e.ctrlKey || e.metaKey) &&
                e.key === "Enter" &&
                !e.nativeEvent.isComposing &&
                canWrite &&
                draft.trim()
              ) {
                e.preventDefault();
                void action(send);
              }
            }}
            rows={3}
          />
          <div className="share-composer-bar">
            <span className="share-composer-hint">
              Enter 换行 · Ctrl / ⌘ + Enter 发送
            </span>
            <div className="row share-composer-actions">
              {active && (
                <Button
                  danger
                  disabled={!canWrite}
                  icon={
                    <StopCircleIcon
                      size={16}
                      color="currentColor"
                      aria-hidden="true"
                    />
                  }
                  onClick={() =>
                    void action(async () => {
                      await rpc(
                        "turn/interrupt",
                        { threadId: session.thread, turnId: active.id },
                        true,
                      );
                      await sync();
                    })
                  }
                >
                  停止任务
                </Button>
              )}
              <Button
                htmlType="submit"
                type="primary"
                loading={busy}
                disabled={!canWrite || !draft.trim()}
                icon={
                  <SendIcon size={16} color="currentColor" aria-hidden="true" />
                }
              >
                {busy ? "处理中…" : active ? "加入队列" : "发送"}
              </Button>
            </div>
          </div>
        </div>
      </form>
    </main>
  );
}

createRoot(document.getElementById("root")!).render(<ShareApp />);
