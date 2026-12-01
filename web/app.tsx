import React, { useState, useEffect, useRef, useLayoutEffect } from "react";
import { createRoot } from "react-dom/client";
import {
  Button,
  Card,
  Title,
  Input,
  Select,
  Tag,
  Modal,
  Upload,
} from "animal-island-ui";
import {
  LeafIcon,
  SendIcon,
  RefreshIcon,
  LockIcon,
  PlusIcon,
  SettingsIcon,
  MenuIcon,
  MaximizeIcon,
  MinimizeIcon,
  ExpandIcon,
} from "naive-icons";
import "animal-island-ui/style";
import "./style.css";
import { api, rpc, Obj } from "./api";
import { Markdown } from "./markdown";
import { DeviceSetup } from "./device-setup";
import { AuthenticatorHelp } from "./authenticator-help";
import { PortalNavigation } from "./portal-navigation";
import { TurnCard } from "./turn-card";
import {
  applyTimelineEvent,
  mergeHistory,
  mergeItems,
  status,
  turnPreview,
} from "./timeline";
import { useWorkspaceView } from "./workspace-view";
const short = (s: string) => s?.split(/[\\/]/).filter(Boolean).pop() || s;
function Approval({
  request,
  disabled,
  onRespond,
}: {
  request: Obj;
  disabled: boolean;
  onRespond: (id: any, result: Obj) => void;
}) {
  const p = request.params || {};
  const [answers, setAnswers] = useState<Obj>({});
  const [content, setContent] = useState("{}");
  return (
    <Card>
      <div className="approval">
        <Tag color="app-orange">需要你处理</Tag>
        <p>{p.reason || p.message || "Codex 正在等待确认"}</p>
        {p.command && <pre>{p.command}</pre>}
        {p.cwd && <p className="path">工作目录：{p.cwd}</p>}
        {request.method === "item/tool/requestUserInput" ? (
          <>
            {(p.questions || []).map((q: Obj) => (
              <section key={q.id}>
                <p>{q.question}</p>
                {q.options?.map((o: Obj) => (
                  <Button
                    key={o.label}
                    size="small"
                    onClick={() => setAnswers({ ...answers, [q.id]: o.label })}
                  >
                    {o.label}
                  </Button>
                ))}
                <Input
                  aria-label={q.question}
                  value={answers[q.id] || ""}
                  onChange={(e) =>
                    setAnswers({ ...answers, [q.id]: e.target.value })
                  }
                />
              </section>
            ))}
            <Button
              disabled={
                disabled || p.questions.some((q: Obj) => !answers[q.id]?.trim())
              }
              onClick={() =>
                onRespond(request.id, {
                  answers: Object.fromEntries(
                    p.questions.map((q: Obj) => [
                      q.id,
                      { answers: [answers[q.id]] },
                    ]),
                  ),
                })
              }
            >
              提交回答
            </Button>
          </>
        ) : request.method === "item/permissions/requestApproval" ? (
          <>
            <pre>{JSON.stringify(p.permissions, null, 2)}</pre>
            <Button
              disabled={disabled}
              onClick={() => onRespond(request.id, { allow: true })}
            >
              本次允许
            </Button>
            <Button
              disabled={disabled}
              onClick={() => onRespond(request.id, { allow: false })}
            >
              拒绝
            </Button>
          </>
        ) : request.method === "mcpServer/elicitation/request" ? (
          <>
            <pre>{JSON.stringify(p.requestedSchema || p, null, 2)}</pre>
            <label>
              表单回答（JSON）
              <textarea
                value={content}
                onChange={(e) => setContent(e.target.value)}
              />
            </label>
            <Button
              disabled={disabled}
              onClick={() => {
                try {
                  onRespond(request.id, {
                    action: "accept",
                    content: JSON.parse(content),
                  });
                } catch {
                  alert("请输入有效 JSON");
                }
              }}
            >
              提交
            </Button>
            <Button
              disabled={disabled}
              onClick={() => onRespond(request.id, { action: "decline" })}
            >
              拒绝
            </Button>
          </>
        ) : (
          <div className="row">
            <Button
              type="primary"
              disabled={disabled}
              onClick={() => onRespond(request.id, { decision: "accept" })}
            >
              仅批准本次
            </Button>
            <Button
              disabled={disabled}
              onClick={() => onRespond(request.id, { decision: "decline" })}
            >
              拒绝
            </Button>
          </div>
        )}
      </div>
    </Card>
  );
}
function App() {
  const view = useWorkspaceView();
  const [historyLoading, setHistoryLoading] = useState(false),
    [historyError, setHistoryError] = useState("");
  const [itemPages, setItemPages] = useState<Record<string, Obj>>({}),
    [usage, setUsage] = useState<Obj | null>(null);
  const [operation, setOperation] = useState<"rename" | "archive" | null>(null),
    [newName, setNewName] = useState("");
  const [openTurns, setOpenTurns] = useState<Record<string, boolean>>({});
  const openTurnsRef = useRef<Record<string, boolean>>({});
  const itemInFlight = useRef(new Set<string>());
  const lastHistorySync = useRef(0);
  const priorActiveTurns = useRef(new Set<string>());
  const [sendNotice, setSendNotice] = useState("");
  const timeline = useRef<HTMLDivElement>(null),
    prependAnchor = useRef<{ height: number; top: number } | null>(null);
  const historyRequest = useRef(0),
    actionCount = useRef(0),
    sending = useRef(false),
    draftRef = useRef("");
  const sendAttempt = useRef<{ key: string; command: string } | null>(null);
  const lastDevice = useRef("");
  const dsReady = useRef(false);
  const eventVersion = useRef(0),
    selectionEpoch = useRef(0),
    itemRequests = useRef<Record<string, number>>({});

  const [devices, setDevices] = useState<Obj[]>([]),
    [device, setDevice] = useState(""),
    [directories, setDirectories] = useState<Obj[]>([]),
    [snapshot, setSnapshot] = useState(""),
    [pages, setPages] = useState<Record<string, Obj>>({}),
    [expanded, setExpanded] = useState<Record<string, boolean>>({}),
    [thread, setThread] = useState<Obj | null>(null),
    [turns, setTurns] = useState<Obj[]>([]),
    [cursor, setCursor] = useState<string | null>(null);
  const [pushKey, setPushKey] = useState("");
  const [setup, setSetup] = useState(
    new URLSearchParams(location.search).has("connect"),
  );
  const [control, setControl] = useState(false),
    [controlExpiresAt, setControlExpiresAt] = useState(0),
    [code, setCode] = useState(""),
    [controlError, setControlError] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [connected, setConnected] = useState(true),
    [settings, setSettings] = useState(false),
    [sidebar, setSidebar] = useState(() => innerWidth > 850),
    [newChat, setNewChat] = useState(false),
    [search, setSearch] = useState(""),
    [archived, setArchived] = useState(false),
    [showLoaded, setShowLoaded] = useState(false),
    [directory, setDirectory] = useState(""),
    [loadingThreads, setLoadingThreads] = useState(false),
    [project, setProject] = useState(""),
    [model, setModel] = useState(""),
    [models, setModels] = useState<Obj[]>([]),
    [draft, setDraft] = useState(""),
    [image, setImage] = useState(""),
    [pending, setPending] = useState<Obj[]>([]),
    [queue, setQueue] = useState<Obj[]>([]),
    [sendMode, setSendMode] = useState("steer"),
    [notice, setNotice] = useState<string[]>([]),
    [follow, setFollow] = useState(true);
  const threadRef = useRef<Obj | null>(null),
    selected = useRef(device),
    eventCursor = useRef(0),
    drafts = useRef<Record<string, string>>({}),
    mounted = useRef(true),
    manuallySelected = useRef(false),
    listRequest = useRef(0);
  useEffect(() => {
    const media = matchMedia("(max-width: 850px)");
    const change = (e: MediaQueryListEvent) => setSidebar(!e.matches);
    media.addEventListener("change", change);
    return () => media.removeEventListener("change", change);
  }, []);
  const d = devices.find((x) => x.device.id === device),
    online = !!d?.online && !!d?.device.info.ready,
    active = turns.find((t) => t.status === "inProgress"),
    canWrite = online && control && !busy;
  useEffect(() => {
    threadRef.current = thread;
  }, [thread]);
  useEffect(() => {
    selected.current = device;
  }, [device]);
  async function action(fn: () => Promise<void>) {
    actionCount.current++;
    setBusy(true);
    setError("");
    try {
      await fn();
    } catch (e: any) {
      setError(e.message);
    } finally {
      actionCount.current--;
      setBusy(actionCount.current > 0);
    }
  }
  async function session() {
    const s = await api("session");
    setControl(s.control);
    setControlExpiresAt(s.controlExpiresAt || 0);
    setPushKey(s.pushKey || "");
  }
  function selectDevice(id: string) {
    manuallySelected.current = true;
    selected.current = id;
    setDevice(id);
  }
  async function refreshDevices() {
    const ds = await api("devices");
    ds.sort((a: Obj, b: Obj) => {
      const rank = (x: Obj) => (x.online ? (x.device.info.ready ? 2 : 1) : 0);
      return rank(b) - rank(a) || a.device.name.localeCompare(b.device.name);
    });
    setDevices(ds);
    dsReady.current = !!ds.find(
      (x: Obj) =>
        x.device.id === selected.current && x.online && x.device.info.ready,
    );
    const current = ds.find((x: Obj) => x.device.id === selected.current);
    const rank = (x: Obj | undefined) =>
      x?.online ? (x.device.info.ready ? 2 : 1) : 0;
    if (
      !current ||
      (!manuallySelected.current && rank(ds[0]) > rank(current))
    ) {
      const next = ds[0]?.device.id || "";
      selected.current = next;
      setDevice(next);
    }
  }
  function clearCatalog() {
    setDirectories([]);
    setSnapshot("");
    setPages({});
    setExpanded({});
  }
  async function loadThreads() {
    const seq = ++listRequest.current;
    clearCatalog();
    if (!device || !online) {
      setLoadingThreads(false);
      return;
    }
    const valid = () =>
      selected.current === device && seq === listRequest.current;
    setLoadingThreads(true);
    try {
      const result = await rpc(device, "bridge/projects", {
        mode: archived ? "archived" : showLoaded ? "loaded" : "active",
        search,
      });
      if (!valid()) return;
      setDirectories(result.directories || []);
      setSnapshot(result.snapshot || "");
    } catch (e: any) {
      if (valid())
        throw new Error(
          e.message === "unsupported operation"
            ? "这台设备的连接程序需要更新，请从连接新电脑页面下载新版后更新本机程序。"
            : e.message,
        );
    } finally {
      if (valid()) setLoadingThreads(false);
    }
  }
  async function loadDirectory(path: string, offset = 0) {
    const seq = listRequest.current;
    const valid = () =>
      selected.current === device && seq === listRequest.current;
    setPages((old) => ({
      ...old,
      [path]: { ...old[path], loading: true, error: "" },
    }));
    try {
      const result = await rpc(device, "bridge/project/threads", {
        snapshot,
        cwd: path,
        cursor: offset ? String(offset) : null,
      });
      if (valid())
        setPages((old) => ({
          ...old,
          [path]: { ...result, offset, loading: false },
        }));
    } catch (e: any) {
      if (valid())
        setPages((old) => ({
          ...old,
          [path]: { ...old[path], loading: false, error: e.message },
        }));
    }
  }
  function toggleDirectory(path: string) {
    const open = !expanded[path];
    setExpanded((old) => ({ ...old, [path]: open }));
    if (open && !pages[path]) void loadDirectory(path);
  }
  function rememberScroll() {
    if (timeline.current)
      prependAnchor.current = {
        height: timeline.current.scrollHeight,
        top: timeline.current.scrollTop,
      };
    setFollow(false);
  }
  async function loadItems(
    tid: string,
    turnId: string,
    pageCursor: string | null = null,
  ) {
    const epoch = selectionEpoch.current,
      version = eventVersion.current,
      key = tid + ":" + turnId;
    const flight = `${epoch}:${device}:${key}`;
    if (itemInFlight.current.has(flight)) return;
    itemInFlight.current.add(flight);
    const seq = (itemRequests.current[key] || 0) + 1;
    itemRequests.current[key] = seq;
    const valid = () =>
      selected.current === device &&
      threadRef.current?.id === tid &&
      epoch === selectionEpoch.current &&
      seq === itemRequests.current[key];
    setItemPages((old) => ({
      ...old,
      [turnId]: { ...old[turnId], loading: true, error: "" },
    }));
    try {
      const res = await rpc(device, "thread/items/list", {
        threadId: tid,
        turnId,
        limit: 20,
        sortDirection: "desc",
        cursor: pageCursor,
      });
      if (!valid()) return;
      const items = (res.data || [])
        .filter((entry: Obj) => entry.turnId === turnId)
        .map((entry: Obj) => ({
          ...entry.item,
          startedAtMs: entry.startedAtMs ?? entry.item.startedAtMs,
          completedAtMs: entry.completedAtMs ?? entry.item.completedAtMs,
        }))
        .reverse();
      if (pageCursor) rememberScroll();
      setTurns((old) =>
        old.map((t) =>
          t.id === turnId
            ? {
                ...t,
                preview:
                  t.preview ||
                  turnPreview({ ...t, items: [...(t.items || []), ...items] }),
                items: pageCursor
                  ? mergeItems(t.items, items, true)
                  : eventVersion.current !== version
                    ? mergeItems(items, t.items)
                    : t.itemsLoaded
                      ? mergeItems(t.items, items)
                      : items,
                itemsLoaded: true,
              }
            : t,
        ),
      );
      setItemPages((old) => ({
        ...old,
        [turnId]: {
          loading: false,
          cursor:
            !pageCursor && old[turnId]?.loaded
              ? old[turnId].cursor
              : res.nextCursor || null,
          loaded: true,
          stale: false,
        },
      }));
    } catch (e: any) {
      if (valid())
        setItemPages((old) => ({
          ...old,
          [turnId]: {
            ...old[turnId],
            loading: false,
            error:
              e.message === "unsupported operation"
                ? "连接程序需更新后才能读取完整执行过程。"
                : e.message,
          },
        }));
    } finally {
      itemInFlight.current.delete(flight);
    }
  }
  function toggleTurn(turnId: string) {
    const next = !openTurnsRef.current[turnId];
    openTurnsRef.current = { ...openTurnsRef.current, [turnId]: next };
    setOpenTurns(openTurnsRef.current);
    setFollow(false);
    if (
      next &&
      thread &&
      online &&
      (!itemPages[turnId]?.loaded || itemPages[turnId]?.stale)
    )
      void loadItems(thread.id, turnId);
  }
  async function history(tid: string, more = false, live = false) {
    if (threadRef.current?.id === tid && threadRef.current.ephemeral) return;
    lastHistorySync.current = Date.now();
    const seq = ++historyRequest.current,
      version = eventVersion.current;
    if (!live) setHistoryLoading(true);
    setHistoryError("");
    try {
      const res = await rpc(device, "thread/turns/list", {
        threadId: tid,
        limit: 8,
        sortDirection: "desc",
        itemsView: "summary",
        cursor: more ? cursor : null,
      });
      if (
        threadRef.current?.id !== tid ||
        selected.current !== device ||
        seq !== historyRequest.current
      )
        return;
      const loaded = (res.data || []).reverse();
      if (more) rememberScroll();
      // Do not overwrite streamed deltas with an older in-flight HTTP snapshot.
      setTurns((old) =>
        eventVersion.current === version
          ? mergeHistory(old, loaded, more)
          : mergeHistory(loaded, old),
      );
      setCursor(res.nextCursor || null);
      if (!more) {
        // A sync never opens or fetches a collapsed turn. Invalidate its cache
        // so reopening can recover any events missed while offline.
        setItemPages((old) =>
          Object.fromEntries(
            Object.entries(old).map(([id, page]) => [
              id,
              openTurnsRef.current[id] ||
              (live &&
                !priorActiveTurns.current.has(id) &&
                !loaded.some(
                  (t: Obj) => t.id === id && t.status === "inProgress",
                ))
                ? page
                : { ...page, stale: true },
            ]),
          ),
        );
        await Promise.all(
          loaded
            .filter(
              (t: Obj) =>
                openTurnsRef.current[t.id] &&
                (!live ||
                  t.status === "inProgress" ||
                  priorActiveTurns.current.has(t.id)),
            )
            .map((t: Obj) => loadItems(tid, t.id)),
        );
      }
      if (!more)
        priorActiveTurns.current = new Set(
          loaded
            .filter((t: Obj) => t.status === "inProgress")
            .map((t: Obj) => t.id),
        );
    } catch (e: any) {
      if (threadRef.current?.id === tid && selected.current === device)
        setHistoryError(e.message);
    } finally {
      if (threadRef.current?.id === tid && seq === historyRequest.current)
        setHistoryLoading(false);
    }
  }
  async function selectThread(t: Obj, hydrate = true) {
    if (threadRef.current)
      drafts.current[device + threadRef.current.id] = draftRef.current;
    ++historyRequest.current;
    selectionEpoch.current++;
    eventVersion.current = 0;
    priorActiveTurns.current.clear();
    threadRef.current = t;
    setThread(t);
    setTurns([]);
    openTurnsRef.current = {};
    setOpenTurns({});
    setItemPages({});
    setUsage(null);
    setHistoryError("");
    setSendNotice("");
    setCursor(null);
    setFollow(true);
    setOperation(null);
    const saved = drafts.current[device + t.id] || "";
    draftRef.current = saved;
    setDraft(saved);
    setImage("");
    if (innerWidth <= 850) setSidebar(false);
    setHistoryLoading(hydrate && !t.ephemeral);
    if (hydrate) {
      try {
        const res = await rpc(device, "thread/read", { threadId: t.id });
        if (threadRef.current?.id !== t.id || selected.current !== device)
          return;
        const detail = { ...t, ...res.thread };
        threadRef.current = detail;
        setThread(detail);
        if (!detail.ephemeral) await history(t.id);
      } catch (e: any) {
        if (threadRef.current?.id === t.id && selected.current === device)
          setHistoryError(e.message);
      } finally {
        if (threadRef.current?.id === t.id && selected.current === device)
          setHistoryLoading(false);
      }
    }
    await syncPending();
  }
  async function syncPending() {
    const s = await rpc(device, "bridge/state");
    if (selected.current === device) {
      setPending(s.pending || []);
      setQueue(s.queue || []);
    }
  }
  async function notify(text: string) {
    setNotice((old) => [text, ...old].slice(0, 30));
    if (
      document.hidden &&
      "Notification" in window &&
      Notification.permission === "granted"
    )
      new Notification("栖站 Codex", { body: text });
  }
  useEffect(() => {
    mounted.current = true;
    action(async () => {
      await Promise.all([session(), refreshDevices()]);
    });
    return () => {
      mounted.current = false;
    };
  }, []);
  useEffect(() => {
    if (lastDevice.current !== device) {
      if (threadRef.current)
        drafts.current[lastDevice.current + threadRef.current.id] =
          draftRef.current;
      lastDevice.current = device;
      threadRef.current = null;
      setThread(null);
      ++historyRequest.current;
      selectionEpoch.current++;
      setTurns([]);
      openTurnsRef.current = {};
      setOpenTurns({});
      setItemPages({});
      setUsage(null);
      setHistoryError("");
      setHistoryLoading(false);
      setOperation(null);
      setPending([]);
      setQueue([]);
      eventCursor.current = 0;
      setModel("");
      setDirectory("");
      draftRef.current = "";
      setDraft("");
      setImage("");
      setSendNotice("");
      clearCatalog();
    }
    if (device && online)
      action(async () => {
        await Promise.all([
          loadThreads(),
          syncPending(),
          rpc(device, "model/list", {}).then((r) => {
            if (selected.current === device) setModels(r.data || []);
          }),
        ]);
        if (threadRef.current && !threadRef.current.ephemeral)
          await history(threadRef.current.id);
      });
    else {
      ++listRequest.current;
      setLoadingThreads(false);
    }
  }, [device, online]);
  useEffect(() => {
    listRequest.current++;
    clearCatalog();
    const timer = setTimeout(() => {
      if (device) action(() => loadThreads());
    }, 350);
    return () => clearTimeout(timer);
  }, [search, archived, showLoaded]);
  useEffect(() => {
    let stop = false;
    let timer: ReturnType<typeof setTimeout>;
    async function poll() {
      try {
        await Promise.all([session(), refreshDevices()]);
        if (stop) return;
        if (device) {
          const res = await api(
            `events?device=${encodeURIComponent(device)}&after=${eventCursor.current}`,
          );
          if (stop) return;
          eventCursor.current = res.cursor;
          let reload = res.resync;
          for (const e of res.events) {
            const m = e.rpc;
            if (!m) {
              if (e.kind === "online" || e.kind === "info") reload = true;
              if (e.kind === "offline") notify("设备已离线");
              continue;
            }
            const p = m.params || {};
            if (m.id !== undefined) {
              await syncPending();
              notify("有一项请求需要你确认");
            }
            if (m.method === "serverRequest/resolved") await syncPending();
            if (m.method === "thread/status/changed")
              setPages((old) =>
                Object.fromEntries(
                  Object.entries(old).map(([path, page]) => [
                    path,
                    {
                      ...page,
                      data: page.data?.map((t: Obj) =>
                        t.id === p.threadId ? { ...t, status: p.status } : t,
                      ),
                    },
                  ]),
                ),
              );
            if (p.threadId !== threadRef.current?.id) continue;
            eventVersion.current++;
            if (m.method === "thread/status/changed")
              setThread((old) => (old ? { ...old, status: p.status } : old));
            if (m.method === "thread/name/updated")
              setThread((old) =>
                old ? { ...old, name: p.threadName ?? p.name } : old,
              );
            if (m.method === "thread/settings/updated")
              setThread((old) =>
                old
                  ? {
                      ...old,
                      ...p.threadSettings,
                      reasoningEffort: p.threadSettings?.effort,
                    }
                  : old,
              );
            if (m.method === "thread/tokenUsage/updated")
              setUsage(p.tokenUsage);
            setTurns((old) => applyTimelineEvent(old, m.method, p));
            if (m.method === "turn/completed") reload = true;
            if (m.method === "turn/completed")
              notify(
                p.turn?.status === "completed"
                  ? "任务已完成"
                  : "任务已结束，请查看结果",
              );
          }
          if (reload) {
            if (threadRef.current) await history(threadRef.current.id);
            await syncPending();
          } else if (
            !document.hidden &&
            threadRef.current &&
            !threadRef.current.ephemeral &&
            dsReady.current &&
            Date.now() - lastHistorySync.current >= 5000
          ) {
            // A terminal-owned thread may not send this client notifications.
            // Read summaries to discover new turns; full items only for open,
            // active turns (plus their final transition to completed).
            await history(threadRef.current.id, false, true);
          }
        }
        setConnected(true);
      } catch (e: any) {
        setConnected(false);
        if (/登录/.test(e.message)) {
          setControl(false);
          setSetup(false);
          setSettings(false);
          setDevices([]);
          listRequest.current++;
          clearCatalog();
          setTurns([]);
          openTurnsRef.current = {};
          setOpenTurns({});
          setItemPages({});
          setPending([]);
          setThread(null);
          threadRef.current = null;
          setDraft("");
          setImage("");
          setQueue([]);
          drafts.current = {};
          setError(e.message);
        }
      } finally {
        if (!stop) timer = setTimeout(poll, document.hidden ? 10000 : 1500);
      }
    }
    // Initial session/device bootstrap already runs above. Avoid a second
    // startup request pair, including another pair on device selection.
    timer = setTimeout(poll, 1500);
    const wake = () => {
      if (!document.hidden) {
        if (threadRef.current) void history(threadRef.current.id);
      }
    };
    document.addEventListener("visibilitychange", wake);
    return () => {
      stop = true;
      clearTimeout(timer);
      document.removeEventListener("visibilitychange", wake);
    };
  }, [device]);
  useLayoutEffect(() => {
    const el = timeline.current;
    if (!el) return;
    if (prependAnchor.current) {
      el.scrollTop =
        prependAnchor.current.top +
        el.scrollHeight -
        prependAnchor.current.height;
      prependAnchor.current = null;
      return;
    }
    if (follow) el.scrollTop = el.scrollHeight;
  }, [turns, follow, itemPages, pending]);
  async function send() {
    if (!thread || !canWrite || sending.current || (!draft.trim() && !image))
      return;
    sending.current = true;
    setSendNotice("");
    const input: Obj[] = [];
    if (draft.trim()) input.push({ type: "text", text: draft });
    if (image) input.push({ type: "image", url: image });
    const id = thread.id,
      originalDraft = draft,
      originalImage = image;
    const queued = !!active && sendMode === "queue";
    const method = queued
      ? "bridge/queue/add"
      : active
        ? "turn/steer"
        : "turn/start";
    const params: Obj = {
      threadId: id,
      input,
      ...(queued
        ? { waitForTurn: active.id }
        : active
          ? { expectedTurnId: active.id }
          : model
            ? { model }
            : {}),
    };
    const key = JSON.stringify({ device, method, params });
    if (sendAttempt.current?.key !== key)
      sendAttempt.current = { key, command: crypto.randomUUID() };
    try {
      if ((thread.status?.type || thread.status) === "notLoaded")
        await rpc(device, "thread/resume", { threadId: id });
      await rpc(device, method, params, sendAttempt.current.command);
      sendAttempt.current = null;
      drafts.current[device + id] = "";
      if (selected.current === device && threadRef.current?.id === id) {
        if (draftRef.current === originalDraft) {
          draftRef.current = "";
          setDraft("");
        }
        setImage((current) => (current === originalImage ? "" : current));
        setFollow(true);
        setSendNotice(
          queued ? "已加入队列，当前任务完成后执行。" : "指令已发送。",
        );
        await history(id);
        await syncPending();
      }
    } finally {
      sending.current = false;
    }
  }
  async function createThread() {
    const r = await rpc(device, "thread/start", {
      cwd: project,
      ...(model ? { model } : {}),
    });
    setNewChat(false);
    await loadThreads();
    await selectThread(r.thread, false);
  }
  return (
    <main className={"island-shell" + (view.focus ? " workspace-focused" : "")}>
      <header className="top">
        <a className="brand" href="/">
          <LeafIcon />
          栖站
        </a>
        <div>
          <Title size="small">Codex 遥控台</Title>
          <p className="muted">把电脑上的工作，带在身边。</p>
        </div>
        <div className="row">
          <Tag color={connected ? "app-green" : "app-orange"}>
            {connected ? "已连接栖站" : "连接中断"}
          </Tag>
          <Button icon={<LockIcon />} onClick={() => setSettings(true)}>
            {control ? "控制已解锁" : "只读模式"}
          </Button>
          <Button icon={<PlusIcon />} onClick={() => setSetup(true)}>
            连接新电脑
          </Button>
          <Button
            aria-label="设置"
            icon={<SettingsIcon />}
            onClick={() => setSettings(true)}
          />
        </div>
      </header>
      <PortalNavigation />
      <div className="workspace-toolbar" hidden={setup}>
        <Button
          aria-label="设备与会话"
          aria-expanded={sidebar}
          icon={<MenuIcon />}
          onClick={() => setSidebar(!sidebar)}
        >
          设备与会话
        </Button>
        <span className="workspace-selection">
          {thread?.name || "选择一个会话"}
        </span>
        <Button
          size="small"
          icon={<ExpandIcon />}
          onClick={() => void view.toggleFocus()}
        >
          {view.focus ? "退出专注" : "专注模式"}
        </Button>
        <Button
          size="small"
          icon={view.fullscreen ? <MinimizeIcon /> : <MaximizeIcon />}
          onClick={() => void view.toggleFullscreen()}
        >
          {view.fullscreen ? "退出全屏" : "全屏"}
        </Button>
      </div>
      {view.notice && (
        <p className="view-notice" role="status">
          {view.notice}
        </p>
      )}
      {error && !setup && (
        <div className="error" role="alert">
          {error}
          <Button type="text" onClick={() => setError("")}>
            关闭
          </Button>
        </div>
      )}
      {setup && (
        <DeviceSetup
          control={control}
          onUnlock={() => setSettings(true)}
          onClose={() => setSetup(false)}
          onSelect={(id) => {
            selectDevice(id);
            setSetup(false);
            void refreshDevices();
          }}
        />
      )}
      <div
        className={"workspace " + (sidebar ? "sidebar-open" : "sidebar-closed")}
        hidden={setup}
      >
        <aside className={"sidebar " + (sidebar ? "visible" : "")}>
          <Card>
            <div className="stack">
              <Select
                aria-label="设备"
                options={devices.map((x) => ({
                  key: x.device.id,
                  label: `${x.device.name} · ${x.online ? "在线" : "离线"}`,
                }))}
                value={device}
                onChange={selectDevice}
                placeholder="尚未配对设备"
              />
              <p className="muted">
                {d?.device.info.platform} ·{" "}
                {online
                  ? "Codex 已连接"
                  : d?.device.info.diagnostic || "等待连接"}
              </p>
              <Button
                icon={<PlusIcon />}
                type="primary"
                disabled={!canWrite}
                onClick={() => {
                  setProject(d?.device.info.projects[0] || "");
                  setNewChat(true);
                }}
              >
                新建会话
              </Button>
              <Input
                aria-label="搜索会话"
                placeholder="搜索会话"
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
              <Select
                aria-label="会话范围"
                value={archived ? "archived" : showLoaded ? "loaded" : "all"}
                onChange={(v) => {
                  setArchived(v === "archived");
                  setShowLoaded(v === "loaded");
                  setDirectory("");
                  threadRef.current = null;
                  setThread(null);
                  setTurns([]);
                }}
                options={[
                  { key: "all", label: "全部未归档 · 最近更新" },
                  { key: "loaded", label: "当前已打开" },
                  { key: "archived", label: "已归档" },
                ]}
              />
              <Select
                aria-label="项目目录筛选"
                value={directory}
                onChange={setDirectory}
                options={[
                  { key: "", label: "全部共享项目目录" },
                  ...directories.map((group) => ({
                    key: group.path,
                    label: `${group.path} · ${group.count} 个会话`,
                  })),
                ]}
              />
              <p className="muted">
                {loadingThreads
                  ? "正在读取会话与项目目录…"
                  : `${directories.length} 个目录 · ${directories.reduce((n, g) => n + g.count, 0)} 个会话`}
                。仅显示最近 30 天活跃的授权会话，展开目录后每页显示 5 个。
              </p>
              {showLoaded && (
                <p className="muted">
                  当前已打开指连接到同一个 Codex 后台的会话；其他后台、其他 WSL
                  发行版及 Windows 桌面需分别连接。
                </p>
              )}
              <div className="row">
                <Button
                  size="small"
                  aria-label="刷新会话"
                  icon={<RefreshIcon />}
                  onClick={() => action(() => loadThreads())}
                />
              </div>
            </div>
          </Card>
          <nav className="thread-list" aria-label="会话列表">
            {directories
              .filter((group) => !directory || group.path === directory)
              .map((group) => {
                const path = group.path,
                  page = pages[path];
                return (
                  <section className="thread-group" key={path}>
                    <button
                      className="directory-toggle"
                      aria-expanded={!!expanded[path]}
                      onClick={() => toggleDirectory(path)}
                    >
                      <span aria-hidden="true">
                        {expanded[path] ? "▾" : "▸"}
                      </span>
                      <span>{path}</span>
                      <small>{group.count}</small>
                    </button>
                    {expanded[path] && (
                      <div
                        className="directory-content"
                        aria-busy={!!page?.loading}
                      >
                        {page?.loading && (
                          <p className="muted" role="status">
                            正在加载会话…
                          </p>
                        )}
                        {page?.error && (
                          <p className="error" role="alert">
                            {page.error}
                            <Button
                              size="small"
                              onClick={() =>
                                void loadDirectory(path, page.offset || 0)
                              }
                            >
                              重试
                            </Button>
                          </p>
                        )}
                        {(page?.data || []).map((t: Obj) => (
                          <Button
                            block
                            key={t.id}
                            type={thread?.id === t.id ? "primary" : "text"}
                            onClick={() => action(() => selectThread(t))}
                          >
                            <span className="thread-name">
                              {t.name ||
                                t.preview?.slice(0, 36) ||
                                "未命名会话"}
                              <small>
                                {status(t.status)}
                                {showLoaded ? " · 已打开" : ""}
                              </small>
                            </span>
                          </Button>
                        ))}
                        {page &&
                          !page.loading &&
                          !page.error &&
                          !page.data?.length && (
                            <p className="muted">
                              没有最近 30 天活跃的会话，请刷新目录。
                            </p>
                          )}
                        {page?.data?.length > 0 && (
                          <div className="directory-pagination">
                            <Button
                              size="small"
                              disabled={page.loading || !page.offset}
                              onClick={() =>
                                void loadDirectory(
                                  path,
                                  Math.max(0, page.offset - 5),
                                )
                              }
                            >
                              上一页
                            </Button>
                            <small>
                              {Math.floor(page.offset / 5) + 1} /{" "}
                              {Math.max(1, Math.ceil(page.total / 5))}
                            </small>
                            <Button
                              size="small"
                              disabled={page.loading || !page.nextCursor}
                              onClick={() =>
                                void loadDirectory(
                                  path,
                                  Number(page.nextCursor),
                                )
                              }
                            >
                              下一页
                            </Button>
                          </div>
                        )}
                      </div>
                    )}
                  </section>
                );
              })}
            {!loadingThreads && !directories.length && (
              <p className="empty">
                {!online
                  ? "先选择在线且 Codex 就绪的设备。"
                  : archived
                    ? "共享目录内没有最近 30 天活跃的归档会话。其他后台的归档需切换到对应设备查看。"
                    : "共享目录内没有最近 30 天活跃且符合筛选条件的会话。"}
              </p>
            )}
          </nav>
        </aside>
        <section
          className={
            "conversation" + (thread && !thread.ephemeral ? " has-thread" : "")
          }
        >
          {thread?.ephemeral ? (
            <div className="welcome" role="status">
              <h2>
                {thread.name || thread.preview?.slice(0, 36) || "临时会话"}
              </h2>
              <p>
                这是临时（ephemeral）会话。当前 Codex
                不提供此类会话的历史读取接口，请在原终端查看内容。
              </p>
              <p className="muted">
                会话仍在原后台运行；栖站仅展示其目录和状态，不会将缺失的历史显示成已同步。
              </p>
              <p className="path">
                {thread.cwd} · {status(thread.status)}
              </p>
            </div>
          ) : thread ? (
            <>
              <div className="conversation-head">
                <div>
                  <h2>{thread.name || "未命名会话"}</h2>
                  <div className="session-meta">
                    <Tag color={active ? "app-teal" : "default"}>
                      {!online
                        ? "设备离线"
                        : status(active ? "inProgress" : thread.status)}
                    </Tag>
                    <span>{thread.model || "模型未上报"}</span>
                    {thread.reasoningEffort && (
                      <span>推理强度 {thread.reasoningEffort}</span>
                    )}
                    {thread.gitInfo?.branch && (
                      <span>分支 {thread.gitInfo.branch}</span>
                    )}
                  </div>
                  <p className="path">
                    {d?.device.name} · {thread.cwd}
                  </p>
                </div>
                <div className="row">
                  <Button
                    disabled={!canWrite}
                    onClick={() =>
                      action(async () => {
                        await rpc(device, "thread/resume", {
                          threadId: thread.id,
                        });
                        await history(thread.id);
                        await syncPending();
                      })
                    }
                  >
                    连接此会话
                  </Button>
                  <Button
                    disabled={!online}
                    onClick={() => action(() => history(thread.id))}
                  >
                    同步
                  </Button>
                </div>
              </div>
              <details className="session-options">
                <summary>模型、分支与会话操作</summary>
                <p>
                  Provider：{thread.modelProvider} · 模型：
                  {thread.model || "沿用本机配置"} · 分支：
                  {thread.gitInfo?.branch || "无"}
                </p>
                <Select
                  aria-label="下一轮模型"
                  options={[
                    { key: "", label: "沿用本机模型" },
                    ...models.map((m) => ({
                      key: m.id,
                      label: m.displayName || m.id,
                    })),
                  ]}
                  value={model}
                  onChange={setModel}
                />
                <div className="row">
                  <Button
                    disabled={!canWrite}
                    onClick={() => {
                      setNewName(thread.name || "");
                      setOperation("rename");
                    }}
                  >
                    重命名
                  </Button>
                  <Button
                    disabled={!canWrite || !!active}
                    onClick={() =>
                      action(async () => {
                        const r = await rpc(device, "thread/fork", {
                          threadId: thread.id,
                        });
                        await loadThreads();
                        await selectThread(r.thread);
                      })
                    }
                  >
                    分叉会话
                  </Button>
                  <Button
                    disabled={!canWrite || !!active}
                    onClick={() => setOperation("archive")}
                  >
                    {archived ? "恢复归档" : "归档"}
                  </Button>
                </div>
              </details>
              <div
                className="timeline"
                ref={timeline}
                aria-label="会话消息"
                onScroll={() => {
                  const el = timeline.current;
                  if (el && !prependAnchor.current)
                    setFollow(
                      el.scrollHeight - el.scrollTop - el.clientHeight < 80,
                    );
                }}
              >
                {historyLoading && (
                  <p role="status" className="muted">
                    正在同步会话…
                  </p>
                )}
                {historyError && (
                  <div className="error" role="alert">
                    {historyError}
                    <Button
                      size="small"
                      onClick={() => void history(thread.id)}
                    >
                      重试同步
                    </Button>
                  </div>
                )}
                {!historyLoading && !historyError && !turns.length && (
                  <p className="empty">
                    这个会话还没有消息，可以发送第一条指令。
                  </p>
                )}
                {cursor && (
                  <Button
                    onClick={() => action(() => history(thread.id, true))}
                  >
                    加载更早的消息
                  </Button>
                )}
                {turns.map((t) => (
                  <TurnCard
                    key={t.id}
                    turn={t}
                    page={itemPages[t.id]}
                    open={!!openTurns[t.id]}
                    online={online}
                    onToggle={() => toggleTurn(t.id)}
                    onLoad={() =>
                      void loadItems(
                        thread.id,
                        t.id,
                        itemPages[t.id]?.cursor || null,
                      )
                    }
                  />
                ))}
                {pending
                  .filter((p) => p.params?.threadId === thread.id)
                  .map((p) => (
                    <Approval
                      key={p.id}
                      request={p}
                      disabled={!canWrite}
                      onRespond={(id, result) =>
                        action(async () => {
                          await rpc(device, "bridge/respond", {
                            requestId: id,
                            result,
                          });
                          await syncPending();
                        })
                      }
                    />
                  ))}
                <div className="timeline-end" />
              </div>
              <div className="composer">
                {!control && (
                  <div className="control-banner">
                    <span>只读浏览已开启。解锁后可发送指令和处理审批。</span>
                    <Button
                      size="small"
                      icon={<LockIcon />}
                      onClick={() => setSettings(true)}
                    >
                      解锁控制
                    </Button>
                  </div>
                )}
                {!online && (
                  <p className="error" role="status">
                    设备暂时离线。草稿会保留，重新连接后可继续。
                  </p>
                )}
                {pending.some((p) => p.params?.threadId === thread.id) && (
                  <div className="pending-banner">
                    <span>
                      {
                        pending.filter((p) => p.params?.threadId === thread.id)
                          .length
                      }{" "}
                      项请求等待确认
                    </span>
                    <Button
                      size="small"
                      onClick={() => {
                        const el = timeline.current,
                          approval = el?.querySelector(".approval");
                        if (el && approval) {
                          setFollow(false);
                          el.scrollTop +=
                            approval.getBoundingClientRect().top -
                            el.getBoundingClientRect().top;
                        }
                      }}
                    >
                      查看待确认
                    </Button>
                  </div>
                )}
                {sendNotice && (
                  <p className="send-notice" role="status">
                    {sendNotice}
                  </p>
                )}
                <div className="row">
                  <Tag color={active ? "app-teal" : "default"}>
                    {active ? "任务执行中" : "等待新任务"}
                  </Tag>
                  <Button size="small" onClick={() => setFollow(!follow)}>
                    {follow ? "暂停跟随" : "回到最新"}
                  </Button>
                  {active && (
                    <Button
                      size="small"
                      danger
                      disabled={!canWrite}
                      onClick={() =>
                        action(async () => {
                          await rpc(device, "turn/interrupt", {
                            threadId: thread.id,
                            turnId: active.id,
                          });
                          await history(thread.id);
                        })
                      }
                    >
                      停止当前执行
                    </Button>
                  )}
                </div>
                <label className="sr-only" htmlFor="message">
                  给 Codex 的指令
                </label>
                <textarea
                  id="message"
                  placeholder={
                    control ? "输入任务或补充要求…" : "解锁远程控制后发送指令"
                  }
                  value={draft}
                  onChange={(e) => {
                    draftRef.current = e.target.value;
                    setDraft(e.target.value);
                  }}
                  onKeyDown={(e) => {
                    if (
                      (e.ctrlKey || e.metaKey) &&
                      e.key === "Enter" &&
                      !e.nativeEvent.isComposing &&
                      canWrite
                    ) {
                      e.preventDefault();
                      action(send);
                    }
                  }}
                />
                {image && (
                  <div className="row">
                    <img src={image} className="attachment" alt="待发送图片" />
                    <Button onClick={() => setImage("")}>移除图片</Button>
                  </div>
                )}
                <div className="composer-actions">
                  <Upload
                    aria-label="添加图片"
                    accept="image/png,image/jpeg,image/webp"
                    showUploadList={false}
                    beforeUpload={(file) => {
                      if (file.size > 2 * 1024 * 1024) {
                        setError("图片不能超过 2 MB");
                        return false;
                      }
                      const r = new FileReader();
                      r.onload = () => setImage(String(r.result));
                      r.readAsDataURL(file);
                      return false;
                    }}
                  >
                    <Button
                      size="small"
                      icon={<PlusIcon />}
                      aria-label="添加图片"
                      disabled={!canWrite}
                    >
                      <span className="upload-label">添加图片</span>
                    </Button>
                  </Upload>
                  {active && (
                    <Select
                      aria-label="发送方式"
                      options={[
                        { key: "steer", label: "补充当前任务" },
                        { key: "queue", label: "完成后执行" },
                      ]}
                      value={sendMode}
                      onChange={setSendMode}
                    />
                  )}
                  <Button
                    type="primary"
                    size="small"
                    icon={<SendIcon />}
                    disabled={!canWrite || (!draft.trim() && !image)}
                    loading={busy}
                    onClick={() => action(send)}
                  >
                    {active
                      ? sendMode === "queue"
                        ? "加入队列"
                        : "补充指令"
                      : "发送"}
                  </Button>
                </div>
                <div className="composer-hint">
                  <span>Enter 换行 · Ctrl / ⌘ + Enter 发送</span>
                  <span>
                    {usage?.total?.totalTokens != null
                      ? `累计 ${Number(usage.total.totalTokens).toLocaleString()} tokens`
                      : "Token 用量未上报"}
                    {usage?.modelContextWindow > 0 &&
                    usage?.last?.totalTokens != null
                      ? ` · 上下文 ${Math.min(100, Math.round((usage.last.totalTokens / usage.modelContextWindow) * 100))}%`
                      : ""}
                  </span>
                </div>
                {queue
                  .filter((q) => q.threadId === thread.id)
                  .map((q) => (
                    <div className="queue" key={q.id}>
                      <span>
                        {q.status === "queued" ? "等待当前任务完成" : q.status}{" "}
                        ·{" "}
                        {q.input
                          ?.find((x: Obj) => x.type === "text")
                          ?.text?.slice(0, 70)}
                      </span>
                      <Button
                        size="small"
                        disabled={!canWrite || q.status !== "queued"}
                        onClick={() =>
                          action(async () => {
                            await rpc(device, "bridge/queue/remove", {
                              id: q.id,
                              threadId: thread.id,
                            });
                            await syncPending();
                          })
                        }
                      >
                        撤销
                      </Button>
                    </div>
                  ))}
              </div>
            </>
          ) : (
            <div className="welcome">
              <LeafIcon />
              <h1>工作仍在电脑上，进度随时看。</h1>
              <p>选择一个设备和会话，继续上一次的思路。</p>
              <p className="muted">
                首次使用，请在设置中配对电脑。电脑需保持开机、联网。
              </p>
              <Button onClick={() => setSetup(true)}>连接我的电脑</Button>
            </div>
          )}
        </section>
      </div>
      <Modal
        typewriter={false}
        open={!!operation}
        title={
          operation === "rename"
            ? "重命名会话"
            : archived
              ? "恢复归档会话"
              : "归档会话"
        }
        onClose={() => setOperation(null)}
        footer={
          <>
            <Button onClick={() => setOperation(null)}>取消</Button>
            <Button
              type="primary"
              disabled={
                !canWrite || (operation === "rename" && !newName.trim())
              }
              onClick={() =>
                action(async () => {
                  if (!thread) return;
                  if (operation === "rename") {
                    await rpc(device, "thread/name/set", {
                      threadId: thread.id,
                      name: newName.trim(),
                    });
                    const updated = { ...thread, name: newName.trim() };
                    threadRef.current = updated;
                    setThread(updated);
                  } else {
                    await rpc(
                      device,
                      archived ? "thread/unarchive" : "thread/archive",
                      { threadId: thread.id },
                    );
                    threadRef.current = null;
                    setThread(null);
                  }
                  setOperation(null);
                  await loadThreads();
                })
              }
            >
              确认
              {operation === "rename" ? "重命名" : archived ? "恢复" : "归档"}
            </Button>
          </>
        }
      >
        {operation === "rename" ? (
          <Input
            aria-label="会话名称"
            value={newName}
            onChange={(e) => setNewName(e.target.value)}
            maxLength={200}
          />
        ) : (
          <p>
            {archived
              ? "恢复后会话将重新出现在未归档列表。"
              : "归档后会话会收起到已归档列表，可以恢复。"}
          </p>
        )}
      </Modal>
      <details className="notifications">
        <summary>通知中心 · {notice.length}</summary>
        <Button
          size="small"
          onClick={() =>
            action(async () => {
              if (
                !pushKey ||
                !("serviceWorker" in navigator) ||
                !("PushManager" in window)
              )
                throw new Error(
                  "此浏览器不支持后台推送；iPhone 请先添加到主屏幕",
                );
              const registration = await navigator.serviceWorker.register(
                "/codex/service-worker.js",
                { scope: "/codex/" },
              );
              await navigator.serviceWorker.ready;
              const bytes = Uint8Array.from(
                atob(pushKey.replace(/-/g, "+").replace(/_/g, "/")),
                (c) => c.charCodeAt(0),
              );
              const sub =
                (await registration.pushManager.getSubscription()) ||
                (await registration.pushManager.subscribe({
                  userVisibleOnly: true,
                  applicationServerKey: bytes,
                }));
              const raw = sub.toJSON();
              await api("push", { endpoint: raw.endpoint, keys: raw.keys });
              notify("已启用后台通知");
            })
          }
        >
          启用浏览器通知
        </Button>
        {notice.map((n, i) => (
          <p key={i}>{n}</p>
        ))}
      </details>
      <Modal
        typewriter={false}
        open={settings}
        title="设备与远程控制"
        footer={
          <Button onClick={() => setSettings(false)}>
            {setup ? "返回连接向导" : "关闭"}
          </Button>
        }
        onClose={() => setSettings(false)}
      >
        <div className="stack">
          <p>
            栖站登录允许查看；手机验证器中的 6 位动态码用于解锁控制。解锁后 7
            天内保持有效，可随时手动锁定；退出栖站后控制权限立即失效。
          </p>
          {control && controlExpiresAt > 0 && (
            <p className="control-expiry">
              自动锁定时间：{new Date(controlExpiresAt * 1000).toLocaleString()}
            </p>
          )}
          <AuthenticatorHelp />
          {controlError && (
            <p className="error" role="alert">
              {controlError}
            </p>
          )}
          {control ? (
            <Button
              onClick={() =>
                action(async () => {
                  await api("lock", {});
                  setControl(false);
                })
              }
            >
              立即锁定控制
            </Button>
          ) : (
            <>
              <Input
                aria-label="动态验证码"
                placeholder="手机验证器中的 6 位数字"
                maxLength={6}
                inputMode="numeric"
                autoComplete="one-time-code"
                value={code}
                onChange={(e) =>
                  setCode(e.target.value.replace(/\D/g, "").slice(0, 6))
                }
              />
              <Button
                type="primary"
                loading={busy}
                disabled={!/^\d{6}$/.test(code) || busy}
                onClick={async () => {
                  setBusy(true);
                  setControlError("");
                  try {
                    await api("unlock", { code });
                    setCode("");
                    await session();
                  } catch (e: any) {
                    setControlError(e.message);
                  } finally {
                    setBusy(false);
                  }
                }}
              >
                解锁远程控制
              </Button>
            </>
          )}
          {control && setup && (
            <Button type="primary" onClick={() => setSettings(false)}>
              已解锁，继续下载安装包
            </Button>
          )}
          <h3>连接与设备</h3>
          <p>
            在新电脑打开网页，下载安装包即可绑定，不需要手动填写服务器或密钥。
          </p>
          <Button
            onClick={() => {
              setSettings(false);
              setSetup(true);
            }}
          >
            前往连接向导
          </Button>
          {devices.map((x) => (
            <div className="row" key={x.device.id}>
              <span>
                {x.device.name} · {x.online ? "在线" : "离线"}
              </span>
              <Button
                danger
                disabled={!control}
                onClick={() => {
                  if (confirm(`撤销 ${x.device.name} 的配对并断开连接？`))
                    action(async () => {
                      await api("revoke", { device: x.device.id });
                      await refreshDevices();
                    });
                }}
              >
                撤销配对
              </Button>
            </div>
          ))}
        </div>
      </Modal>
      <Modal
        typewriter={false}
        open={newChat}
        title="在电脑上新建会话"
        footer={<Button onClick={() => setNewChat(false)}>取消</Button>}
        onClose={() => setNewChat(false)}
      >
        <div className="stack">
          <label>项目目录</label>
          <Select
            aria-label="项目目录"
            value={project}
            onChange={setProject}
            options={(d?.device.info.projects || []).map((p: string) => ({
              key: p,
              label: p,
            }))}
          />
          <label>模型</label>
          <Select
            aria-label="新会话模型"
            value={model}
            onChange={setModel}
            options={[
              { key: "", label: "沿用本机配置" },
              ...models.map((m) => ({
                key: m.id,
                label: m.displayName || m.id,
              })),
            ]}
          />
          <p>权限和工具沿用本机配置；网页不能扩大本机授权范围。</p>
          <Button
            type="primary"
            disabled={!canWrite || !project}
            onClick={() => action(createThread)}
          >
            创建会话
          </Button>
        </div>
      </Modal>
    </main>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
