import {isAgy, backendName} from "./backend";
import {AgySetup} from "./agy-setup";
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
import { QuestionForm, QuestionActions } from "./questions";
import {
  ConversationSync,
  commandHelp,
  parseCommand,
  modelCommand,
  modelName,
  findModel,
  speedTiers,
  fastTier,
  validateSettings,
  answeredQuestions,
  questionReply,
  questionId,
} from "./interactions";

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
  disabled: controlDisabled,
  onRespond,
}: {
  request: Obj;
  disabled: boolean;
  onRespond: (id: any, result: Obj) => Promise<void>;
}) {
  const p = request.params || {};
  const [responding, setResponding] = useState(false);
  const disabled = controlDisabled || responding;
  async function submit(result: Obj) {
    if (disabled) return;
    setResponding(true);
    try {
      await onRespond(request.id, result);
    } finally {
      setResponding(false);
    }
  }
  const respond = (result: Obj) => {
    void submit(result).catch(() => {});
  };
  const [content, setContent] = useState("{}");
  return (
    <Card>
      <div className="approval">
        <Tag color="app-orange">需要你处理</Tag>
        <p>{p.reason || p.message || "Codex 正在等待确认"}</p>
        {p.command && <pre>{p.command}</pre>}
        {p.cwd && <p className="path">工作目录：{p.cwd}</p>}
        {request.method === "item/tool/requestUserInput" ? (
          <QuestionForm
            questions={p.questions || []}
            disabled={disabled}
            onSubmit={async (answers) =>
              submit({
                answers: Object.fromEntries(
                  (p.questions || []).map((q: Obj) => [
                    q.id,
                    { answers: [answers[q.id]] },
                  ]),
                ),
              })
            }
          />
        ) : request.method === "item/permissions/requestApproval" ? (
          <>
            <pre>{JSON.stringify(p.permissions, null, 2)}</pre>
            <Button
              disabled={disabled}
              onClick={() => respond({ allow: true })}
            >
              本次允许
            </Button>
            <Button
              disabled={disabled}
              onClick={() => respond({ allow: false })}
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
                  respond({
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
              onClick={() => respond({ action: "decline" })}
            >
              拒绝
            </Button>
          </>
        ) : (
          <div className="row">
            <Button
              type="primary"
              disabled={disabled}
              onClick={() => respond({ decision: "accept" })}
            >
              仅批准本次
            </Button>
            <Button
              disabled={disabled}
              onClick={() => respond({ decision: "decline" })}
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
 useEffect(()=>{document.title=`${backendName} 遥控台 · 栖站`;},[]);
  const view = useWorkspaceView();
  const [questionPages, setQuestionPages] = useState<Record<string, Obj>>({});
  const conversation = useRef(new ConversationSync());
  const [conversationReady, setConversationReady] = useState(false);
  const conversationTurns = useRef<Obj[]>([]);
  const questionInFlight = useRef(new Set<string>());
  const [modelDialog, setModelDialog] = useState(false);
  const [showCommands, setShowCommands] = useState(false);
  const [answeredLocally, setAnsweredLocally] = useState<
    Record<string, string[]>
  >({});
  const questionAttempts = useRef(
    new Map<string, { key: string; command: string }>(),
  );
  const settingsControl = useRef<HTMLSelectElement>(null);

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
    [showLoaded, setShowLoaded] = useState(true),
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
  const interactiveSettings = !!d?.device.info.capabilities?.includes(
    "interactive-settings",
  );
  const conversationSync = !!d?.device.info.capabilities?.includes("conversation-sync");
  const currentModel = findModel(models, thread?.model);
  const tiers = speedTiers(currentModel);
  const fast = fastTier(currentModel);
  const fastOn =
    !!fast && [fast.id, "fast", "priority"].includes(thread?.serviceTier);
  const displayedSpeed =
    thread?.serviceTier === undefined
      ? "unknown"
      : fastOn
        ? fast!.id
        : thread.serviceTier || "";
  const pendingVersion = useRef(0);
  const answered = answeredQuestions(turns);
  for (const id of conversation.current.answered) answered.add(id);
  for (const id of answeredLocally[device + ":" + thread?.id] || [])
    answered.add(id);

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
    const ds = (await api("devices")).filter((x: Obj) => (x.device.info.provider === "agy") === isAgy);
    ds.sort((a: Obj, b: Obj) => {
      const rank = (x: Obj) => (x.online ? (x.device.info.ready ? 2 : 1) : 0);
      return rank(b) - rank(a) || a.device.name.localeCompare(b.device.name);
    });
    setDevices(ds);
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
    dsReady.current = !!ds.find(
      (x: Obj) =>
        x.device.id === selected.current && x.online && x.device.info.ready,
    );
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
                    ? mergeItems(t.items, items, false, true)
                    : mergeItems(t.items, items),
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
  async function syncConversation(tid: string, loaded: Obj[]) {
    const sync = conversation.current, epoch = selectionEpoch.current;
    const current = () => selected.current === device &&
      threadRef.current?.id === tid && selectionEpoch.current === epoch &&
      conversation.current === sync;
    const byID = new Map(conversationTurns.current.map(t => [t.id, t]));
    for (const t of loaded) byID.set(t.id, t);
    // Keep every loaded turn in the recovery set, including older pages.
    conversationTurns.current = [...byID.values()];
    if (loaded.some(t => !sync.pages.has(t.id))) setConversationReady(false);
    try {
      await sync.sync(conversationTurns.current,
        params => rpc(device, "bridge/messages", { threadId: tid, ...params }),
        current,
        (turnId, items) => setTurns(old => old.map(t => t.id === turnId
          ? { ...t, items: mergeItems(t.items, items) } : t)));
    } finally {
      if (current()) setConversationReady(sync.ready);
    }
  }
  async function loadQuestions(
    tid: string,
    turnId: string,
    cursor: string | null = null,
  ) {
    if (!interactiveSettings) return;
    const scope = device + ":" + tid + ":" + turnId,
      epoch = selectionEpoch.current;
    if (questionInFlight.current.has(scope)) return;
    questionInFlight.current.add(scope);
    const current = () =>
      selected.current === device &&
      threadRef.current?.id === tid &&
      selectionEpoch.current === epoch;
    setQuestionPages((old) => ({
      ...old,
      [turnId]: { ...old[turnId], loading: true, error: "" },
    }));
    try {
      const result = await rpc(device, "bridge/questions", {
        threadId: tid,
        turnId,
        cursor,
      });
      if (!current()) return;
      setTurns((old) =>
        old.map((t) =>
          t.id === turnId
            ? {
                ...t,
                items: mergeItems(
                  t.items,
                  (result.items || []).reverse(),
                  !!cursor,
                ),
              }
            : t,
        ),
      );
      setQuestionPages((old) => ({
        ...old,
        [turnId]: {
          loaded: true,
          loading: false,
          cursor: result.nextCursor || null,
        },
      }));
    } catch (e: any) {
      if (current())
        setQuestionPages((old) => ({
          ...old,
          [turnId]: { ...old[turnId], loading: false, error: e.message },
        }));
    } finally {
      questionInFlight.current.delete(scope);
    }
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
        mergeHistory(old, loaded, more, eventVersion.current !== version),
      );
      setCursor(res.nextCursor || null);
      const latestTurn = loaded.at(-1);
      if (conversationSync) await syncConversation(tid, loaded);
      else if (latestTurn && (!live || latestTurn.status === "inProgress"))
        await loadQuestions(tid, latestTurn.id);
      if (threadRef.current?.id !== tid || selected.current !== device || seq !== historyRequest.current)
        return;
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
    setQuestionPages({});
    conversation.current = new ConversationSync();
    conversationTurns.current = [];
    setConversationReady(false);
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
    const version = ++pendingVersion.current;
    const s = await rpc(device, "bridge/state");
    if (selected.current === device && version === pendingVersion.current) {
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
      setQuestionPages({});
      conversation.current = new ConversationSync();
      conversationTurns.current = [];
      setConversationReady(false);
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
            if (m.method === "serverRequest/resolved" && selected.current === device) {
              pendingVersion.current++;
              setPending(old => old.filter(request => request.id !== p.requestId));
              await syncPending();
            }
            if (m.method === "thread/status/changed")
              setPages((old) =>
                Object.fromEntries(
                  Object.entries(old).map(([path, page]) => [
                    path,
                    {
                      ...page,
                      data: page.data?.map((t: Obj) =>
                        t.id === p.threadId ? { ...t, status: p.status,
                          ...(typeof p.opened === "boolean" ? {opened: p.opened, openSource: p.openSource} : {}) } : t,
                      ),
                    },
                  ]),
                ),
              );
            if (p.threadId !== threadRef.current?.id) continue;
            eventVersion.current++;
            if (m.method === "thread/status/changed")
              setThread((old) => (old ? { ...old, status: p.status,
                ...(typeof p.opened === "boolean" ? {opened: p.opened, openSource: p.openSource} : {}) } : old));
            if (m.method === "thread/name/updated")
              setThread((old) =>
                old ? { ...old, name: p.threadName ?? p.name } : old,
              );
            if (m.method === "thread/settings/updated") {
              const updated = {
                ...threadRef.current,
                model: p.threadSettings?.model,
                reasoningEffort: p.threadSettings?.effort,
                serviceTier: p.threadSettings?.serviceTier,
              };
              threadRef.current = updated;
              setThread(updated);
            }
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
            await syncPending();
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
          setQuestionPages({});
          conversation.current = new ConversationSync();
          conversationTurns.current = [];
          setConversationReady(false);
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
  function updateSelectedSettings(id: string, patch: Obj) {
    if (selected.current !== device || threadRef.current?.id !== id) return;
    const next = { ...threadRef.current, ...patch };
    threadRef.current = next;
    setThread(next);
  }
  async function connectThread(id: string) {
    const result = await rpc(device, "thread/resume", { threadId: id });
    const patch: Obj = { ...result.thread };
    for (const key of ["model", "reasoningEffort", "serviceTier"])
      if (Object.hasOwn(result, key)) patch[key] = result[key];
    updateSelectedSettings(id, patch);
    return { ...threadRef.current, ...patch };
  }
  async function changeSettings(patch: Obj) {
    if (!thread || !canWrite) throw new Error("请先连接设备并解锁远程控制。");
    if (!interactiveSettings)
      throw new Error(
        "此设备的连接程序需要更新：下载最新安装包，用包内 qizhan-agent 替换原程序，保留 agent.json，再运行连接程序；无需重新配对。",
      );
    const id = thread.id;
    const clean = validateSettings(models, thread.model, patch);
    if ((thread.status?.type || thread.status) === "notLoaded")
      await connectThread(id);
    await rpc(device, "thread/settings/update", { threadId: id, ...clean });
    updateSelectedSettings(id, {
      ...clean,
      ...(clean.effort ? { reasoningEffort: clean.effort } : {}),
    });
    let message = "已保存本会话设置，后续轮次会沿用。";
    if (active) {
      try {
        const result = await rpc(device, "turn/settings/update", {
          threadId: id,
          turnId: active.id,
          ...clean,
        });
        message +=
          result.status === "applied"
            ? "当前轮次的后续步骤也已更新；已发出的请求保持原设置。"
            : "当前执行已结束，设置将在下一轮使用。";
      } catch (e: any) {
        message += "当前轮次未更新：" + e.message;
      }
    }
    if (selected.current === device && threadRef.current?.id === id)
      setSendNotice(message);
  }
  async function toggleFast(mode?: string) {
    if (mode && mode !== "on" && mode !== "off")
      throw new Error("用法：/fast、/fast on 或 /fast off");
    if (!fast) throw new Error("当前模型未提供 Fast 档位。");
    let current = thread;
    if (!mode && thread?.serviceTier === undefined)
      current = await connectThread(thread!.id);
    const enabled =
      current?.serviceTier === fast.id ||
      ["fast", "priority"].includes(current?.serviceTier);
    await changeSettings({
      serviceTier: mode === "off" || (!mode && enabled) ? null : fast.id,
    });
  }
  async function runCommand(command: { name: string; args: string[] }) {
    const { name, args } = command;
    const noArgs = () => {
      if (args.length) throw new Error(`/${name} 不接受额外参数。`);
    };
    if (name === "fast") {
      if (args.length > 1) throw new Error("用法：/fast [on|off]");
      await toggleFast(args[0]);
    } else if (name === "model" || name === "reasoning") {
      if (!args.length) {
        if (innerWidth <= 850) setModelDialog(true);
        else settingsControl.current?.focus();
        setSendNotice("请在输入框上方选择模型、推理强度和速度。");
      } else if (name === "model") await changeSettings(modelCommand(args));
      else {
        if (args.length !== 1) throw new Error("用法：/reasoning high");
        await changeSettings({ effort: args[0] });
      }
    } else if (name === "help") {
      noArgs();
      setShowCommands(true);
    } else if (name === "status") {
      noArgs();
      setSendNotice(
        `模型：${thread?.model || "未上报"} · 推理：${thread?.reasoningEffort || "未上报"} · 速度：${thread?.serviceTier === undefined ? "未同步（点击连接此会话）" : thread.serviceTier || "标准"}`,
      );
    } else if (name === "new") {
      noArgs();
      setProject(thread?.cwd || "");
      setNewChat(true);
    } else if (name === "rename") {
      setNewName(args.join(" ") || thread?.name || "");
      setOperation("rename");
    } else if (name === "fork") {
      noArgs();
      if (active) throw new Error("请等待当前任务结束后再分叉。");
      const result = await rpc(device, "thread/fork", { threadId: thread!.id });
      await loadThreads();
      await selectThread(result.thread);
    } else if (name === "compact") {
      noArgs();
      if (active) throw new Error("请等待当前任务结束后再压缩上下文。");
      if (!interactiveSettings) throw new Error("请先更新此设备的连接程序。");
      if ((thread?.status?.type || thread?.status) === "notLoaded")
        await connectThread(thread!.id);
      await rpc(device, "thread/compact/start", { threadId: thread!.id });
      setSendNotice("已请求压缩上下文，可在执行记录中查看进度。");
    }
  }
  async function answerQuestion(item: Obj, answers: Record<string, string>) {
    if (!thread || !canWrite || sending.current)
      throw new Error("请先解锁控制，或等待当前操作完成。");
    const id = thread.id,
      scope = device + ":" + id;
    if (conversationSync) {
      conversation.current.ready = false;
      await history(id);
      if (selected.current !== device || threadRef.current?.id !== id)
        throw new Error("会话已切换，请在当前会话重新操作。");
      if (!conversation.current.ready)
        throw new Error("回答状态尚未同步，请重试同步后再提交。");
      if (item.questions.every((_: Obj, i: number) => conversation.current.answered.has(questionId(item.id, i))))
        throw new Error("这条提问已在其他客户端回答，无需重复提交。");
    }
    const text = questionReply(item, answers);
    const method = active ? "turn/steer" : "turn/start";
    const params = {
      threadId: id,
      input: [{ type: "text", text }],
      ...(active ? { expectedTurnId: active.id } : {}),
    };
    const key = JSON.stringify({ device, method, params });
    let attempt = questionAttempts.current.get(scope + item.id);
    if (attempt?.key !== key) {
      attempt = { key, command: crypto.randomUUID() };
      questionAttempts.current.set(scope + item.id, attempt);
    }
    sending.current = true;
    try {
      if ((thread.status?.type || thread.status) === "notLoaded")
        await connectThread(id);
      await rpc(device, method, params, attempt!.command);
      setAnsweredLocally((old) => ({
        ...old,
        [scope]: [
          ...(old[scope] || []),
          ...item.questions.map((_: Obj, i: number) => questionId(item.id, i)),
        ],
      }));
      if (selected.current === device && threadRef.current?.id === id) {
        setSendNotice(
          active ? "回答已补充给当前任务。" : "回答已发送，Codex 将继续处理。",
        );
        await history(id);
      }
    } finally {
      sending.current = false;
    }
  }
  async function send() {
    if (!thread || !canWrite || sending.current || (!draft.trim() && !image))
      return;
    const command = isAgy ? null : parseCommand(draft);
    if (command) {
      if (image) throw new Error("交互命令不能附带图片，请先移除图片。");
      sending.current = true;
      try {
        await runCommand(command);
        if (selected.current === device && draftRef.current === draft) {
          draftRef.current = "";
          setDraft("");
          drafts.current[device + thread.id] = "";
        }
      } finally {
        sending.current = false;
      }
      return;
    }
    sending.current = true;
    setSendNotice("");
    const input: Obj[] = [];
    if (draft.trim()) input.push({ type: "text", text: draft });
    if (image) input.push({ type: "image", url: image });
    const id = thread.id,
      originalDraft = draft,
      originalImage = image;
    const queued = !!active && (isAgy || sendMode === "queue");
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
          : {}),
    };
    const key = JSON.stringify({ device, method, params });
    if (sendAttempt.current?.key !== key)
      sendAttempt.current = { key, command: crypto.randomUUID() };
    try {
      if ((thread.status?.type || thread.status) === "notLoaded")
        await connectThread(id);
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
      ...(!isAgy && model ? { model } : {}),
    });
    setNewChat(false);
    await loadThreads();
    await selectThread(r.thread, false);
  }
  function renderModelControls() {
    if (!thread) return null;
    if(isAgy) return <p className="muted">agy 保留本机模型和权限设置。可输入原生斜杠命令；执行中发送的指令会排队。Fast 是 Codex 功能，不适用于 agy。</p>;
    return (
      <>
        <div className="model-controls" aria-label="会话模型设置">
          <label>
            模型
            <select
              ref={settingsControl}
              aria-label="会话模型"
              value={thread.model || ""}
              disabled={!canWrite || !interactiveSettings || !models.length}
              onChange={(e) => {
                const next = findModel(models, e.target.value)!;
                action(() =>
                  changeSettings({
                    model: modelName(next),
                    effort: next.defaultReasoningEffort,
                    serviceTier: next.defaultServiceTier || null,
                  }),
                );
              }}
            >
              {!currentModel && (
                <option value={thread.model || ""}>
                  {thread.model || "未上报"}
                </option>
              )}
              {models.map((m) => (
                <option key={m.id} value={modelName(m)}>
                  {m.displayName || modelName(m)}
                </option>
              ))}
            </select>
          </label>
          <label>
            推理强度
            <select
              aria-label="推理强度"
              value={thread.reasoningEffort || ""}
              disabled={
                !canWrite ||
                !interactiveSettings ||
                !currentModel?.supportedReasoningEfforts?.length
              }
              onChange={(e) =>
                action(() => changeSettings({ effort: e.target.value }))
              }
            >
              {!currentModel?.supportedReasoningEfforts?.some(
                (e: Obj) => e.reasoningEffort === thread.reasoningEffort,
              ) && (
                <option value={thread.reasoningEffort || ""}>
                  {thread.reasoningEffort || "未上报"}
                </option>
              )}
              {currentModel?.supportedReasoningEfforts?.map((e: Obj) => (
                <option
                  key={e.reasoningEffort}
                  value={e.reasoningEffort}
                  title={e.description}
                >
                  {e.reasoningEffort}
                </option>
              ))}
            </select>
          </label>
          <label>
            速度
            <select
              aria-label="速度档位"
              value={displayedSpeed}
              disabled={!canWrite || !interactiveSettings || !currentModel}
              onChange={(e) =>
                action(() =>
                  changeSettings({
                    serviceTier: e.target.value || null,
                  }),
                )
              }
            >
              {thread.serviceTier === undefined && (
                <option value="unknown" disabled>
                  未同步
                </option>
              )}
              <option value="">标准</option>
              {displayedSpeed !== "unknown" &&
                displayedSpeed &&
                !tiers.some((t) => t.id === displayedSpeed) && (
                  <option value={displayedSpeed}>
                    {displayedSpeed}（当前）
                  </option>
                )}
              {tiers.map((t) => (
                <option key={t.id} value={t.id}>
                  {t.name || t.id}
                </option>
              ))}
            </select>
          </label>
          {fast && (
            <Button
              size="small"
              aria-pressed={fastOn}
              disabled={!canWrite || !interactiveSettings}
              title={fast.description}
              onClick={() => action(() => toggleFast())}
            >
              {thread.serviceTier === undefined
                ? "切换 Fast（未同步）"
                : fastOn
                  ? "Fast 已开启"
                  : "开启 Fast"}
            </Button>
          )}
          <Button
            size="small"
            aria-expanded={showCommands}
            onClick={() => {
              setShowCommands(!showCommands);
              setModelDialog(false);
            }}
          >
            命令
          </Button>
        </div>
        {!interactiveSettings && (
          <p className="muted">
            此设备需更新连接程序才能切换模型设置。
            <button className="inline-link" onClick={() => setSetup(true)}>
              下载最新安装包
            </button>
          </p>
        )}
      </>
    );
  }
  return (
    <main className={"island-shell" + (view.focus ? " workspace-focused" : "")}>
      <header className="top">
        <a className="brand" href="/">
          <LeafIcon />
          栖站
        </a>
        <div>
          <Title size="small">{backendName} 遥控台</Title>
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
      {setup && (isAgy ? <AgySetup control={control} onUnlock={()=>setSettings(true)} onClose={()=>setSetup(false)} /> :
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
                  ? `${backendName} 已连接`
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
                  ...(!isAgy ? [{ key: "archived", label: "已归档" }] : []),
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
                  {isAgy
                    ? "包含本机 agy 终端打开的会话和连接程序已加载的会话。终端的已打开状态由本机占用标记判断；未上报运行状态时不会推断为空闲。"
                    : "当前已打开指本连接程序可控制的会话；其他后台、其他 WSL 发行版及 Windows 桌面需分别连接。"}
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
                                {showLoaded || t.opened ? " · 已打开" : ""}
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
                        await connectThread(thread.id);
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
              {!isAgy && <details className="session-options">
                <summary>模型、分支与会话操作</summary>
                <p>
                  Provider：{thread.modelProvider} · 模型：
                  {thread.model || "沿用本机配置"} · 分支：
                  {thread.gitInfo?.branch || "无"}
                </p>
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
              </details>}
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
                <QuestionActions.Provider
                  value={{
                    disabled: !canWrite,
                    checking: conversationSync && !conversationReady,
                    answered,
                    respond: answerQuestion,
                  }}
                >
                  {turns.map((t) => (
                    <TurnCard
                      key={t.id}
                      turn={t}
                      page={itemPages[t.id]}
                      questions={questionPages[t.id]}
                      onQuestions={() =>
                        void loadQuestions(
                          thread.id,
                          t.id,
                          questionPages[t.id]?.cursor || null,
                        )
                      }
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
                </QuestionActions.Provider>
                {pending
                  .filter((p) => p.params?.threadId === thread.id)
                  .map((p) => (
                    <Approval
                      key={p.id}
                      request={p}
                      disabled={!canWrite}
                      onRespond={async (id, result) => {
                        try {
                          await rpc(device, "bridge/respond", {
                            requestId: id,
                            result,
                          });
                          if (selected.current === device) {
                            pendingVersion.current++;
                            setPending((old) =>
                              old.filter((request) => request.id !== id),
                            );
                          }
                        } catch (e: any) {
                          if (selected.current === device) setError(e.message);
                          throw e;
                        }
                      }}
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
                <div className="model-controls-desktop">
                  {renderModelControls()}
                </div>
                <Button
                  size="small"
                  className="model-controls-mobile"
                  onClick={() => setModelDialog(true)}
                >
                  模型与推理 · {thread.reasoningEffort || "设置"}
                  {fastOn ? " · Fast" : ""}
                </Button>
                {(showCommands ||
                  (draft.startsWith("/") && !/\s/.test(draft))) && (
                  <div className="command-menu" aria-label="交互命令">
                    {commandHelp
                      .filter(
                        ([name]) =>
                          showCommands || name.startsWith(draft.toLowerCase()),
                      )
                      .map(([name, description]) => (
                        <Button
                          key={name}
                          type="text"
                          size="small"
                          onClick={() => {
                            const text = name + " ";
                            draftRef.current = text;
                            setDraft(text);
                            setShowCommands(false);
                            document.getElementById("message")?.focus();
                          }}
                        >
                          <code>{name}</code>
                          <span>{description}</span>
                        </Button>
                      ))}
                  </div>
                )}
                <label className="sr-only" htmlFor="message">
                  给 {backendName} 的指令
                </label>
                <textarea
                  id="message"
                  placeholder={
                    control
                      ? "输入任务、补充要求，或 / 查看命令…"
                      : "解锁远程控制后发送指令"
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
                      disabled={!canWrite || isAgy}
                    >
                      <span className="upload-label">添加图片</span>
                    </Button>
                  </Upload>
                  {active && !isAgy && (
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
                      ? (isAgy || sendMode === "queue")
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
            disabled={isAgy}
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
          <p>{d?.device.info.capabilities?.includes("new-session-full-access")
            ? `新会话默认免审批（${isAgy ? "--dangerously-skip-permissions" : "--yolo"}）。模型提出的问题仍可在对话中回答。`
            : "此设备仍沿用本机权限配置；升级连接程序后，新会话默认免审批。"}</p>
          <Button
            type="primary"
            disabled={!canWrite || !project}
            onClick={() => action(createThread)}
          >
            创建会话
          </Button>
        </div>
      </Modal>
      <Modal
        typewriter={false}
        open={modelDialog}
        title="模型、推理与速度"
        onClose={() => setModelDialog(false)}
        footer={<Button onClick={() => setModelDialog(false)}>完成</Button>}
      >
        {renderModelControls()}
      </Modal>
    </main>
  );
}
createRoot(document.getElementById("root")!).render(<App />);
