import React, { useState, useEffect, useRef } from "react";
import { createRoot } from "react-dom/client";
import { Button, Tag } from "animal-island-ui";
import "animal-island-ui/style";
import "./style.css";
import "./share.css";
import type { Obj } from "./api";
import { TurnCard } from "./turn-card";
import { Approval } from "./approval";
import { mergeHistory, mergeItems, applyTimelineEvent } from "./timeline";
const base = location.pathname.replace(/\/*$/, "/");
const initialSecret = location.hash.slice(1);

const tab = crypto.randomUUID();
function ShareApp() {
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
        <h1>共享会话</h1>
        <p>
          请输入分享者设置的独立密码。验证后可查看会话、发送指令和处理审批。
        </p>
        <form
          onSubmit={(e) => {
            e.preventDefault();
            void join();
          }}
        >
          <label>
            分享密码
            <input
              type="password"
              autoComplete="current-password"
              value={password}
              maxLength={128}
              onChange={(e) => setPassword(e.target.value)}
            />
          </label>
          {joinError && <p role="alert">{joinError}</p>}
          <Button
            htmlType="submit"
            type="primary"
            disabled={joining || !password || !initialSecret}
          >
            {joining ? "验证中…" : "进入会话"}
          </Button>
        </form>
      </main>
    );
  if (invalid)
    return (
      <main className="share-gate">
        <h1>分享不可用</h1>
        <p>链接无效、已撤销或已过期。请联系分享者获取新链接。</p>
      </main>
    );
  if (!session)
    return (
      <main className="share-gate">
        <h1>共享会话</h1>
        <p role="status">{error || "正在连接…"}</p>
        {error && <Button onClick={() => location.reload()}>重试</Button>}
      </main>
    );
  return (
    <main className={"share-workspace" + (full ? " share-full" : "")}>
      <header className="conversation-head">
        <div>
          <p className="muted">agy · 共享会话</p>
          <h1>{thread.name || session.title || "共享会话"}</h1>
          <Tag color={session.online ? "app-teal" : "default"}>
            {!session.online ? "设备离线" : active ? "执行中" : "在线"}
          </Tag>
        </div>
        <div className="row">
          <Button onClick={() => setFull((v) => !v)}>
            {full ? "退出全屏" : "网页全屏"}
          </Button>
          <Button disabled={busy} onClick={() => void action(() => sync())}>
            同步
          </Button>
        </div>
      </header>
      <p className="share-scope">
        可操作此会话，含发送指令和执行审批 · 有效至{" "}
        {new Date(session.expires * 1000).toLocaleString()}
      </p>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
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
        {cursor && (
          <Button disabled={busy} onClick={() => void action(() => sync(true))}>
            加载更早记录
          </Button>
        )}
        {!ready && (
          <p role="status">
            {session.online
              ? "正在同步会话…"
              : "分享者的设备离线，重新上线后会自动恢复。"}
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
        {pending.map((p) => (
          <Approval
            key={JSON.stringify(p.id)}
            request={p}
            disabled={!canWrite}
            onRespond={async (id, result) => {
              setError("");
              try {
                await rpc("bridge/respond", { requestId: id, result }, true);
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
        {queue.map((q) => (
          <div key={q.id} className="share-link-row">
            <span>
              {q.input?.map((i: Obj) => i.text).join("\n")} · {q.status}
            </span>
            <Button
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
        <div ref={bottom} />
      </section>
      <form
        className="share-composer"
        onSubmit={(e) => {
          e.preventDefault();
          void action(send);
        }}
      >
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
          rows={3}
        />
        <div className="row">
          {active && (
            <Button
              disabled={!canWrite}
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
            disabled={!canWrite || !draft.trim()}
          >
            {busy ? "处理中…" : active ? "加入队列" : "发送"}
          </Button>
        </div>
      </form>
    </main>
  );
}
createRoot(document.getElementById("root")!).render(<ShareApp />);
