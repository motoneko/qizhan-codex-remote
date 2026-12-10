import React, { useEffect, useRef, useState } from "react";
import { Button, Select } from "animal-island-ui";
import { rpc, Obj } from "./api";

export const approvalOptions = (agy: boolean) =>
  agy
    ? [
        { key: "default", label: "默认 · 按本机规则审批" },
        { key: "accept-edits", label: "接受编辑 · 命令仍审批" },
        { key: "auto", label: "Auto · 自动批准安全操作" },
        { key: "plan", label: "Plan · 规划模式" },
        { key: "dangerous", label: "Dangerous · 免审批" },
      ]
    : [
        { key: "readonly", label: "只读 · 写入需审批" },
        { key: "default", label: "标准 · 工作区内编辑" },
        { key: "yolo", label: "YOLO · 完全访问、免审批" },
      ];
export function SessionControls({
  device,
  thread,
  agy,
  enabled,
  online,
  canWrite,
  active,
}: {
  device: string;
  thread: string;
  agy: boolean;
  enabled: boolean;
  online: boolean;
  canWrite: boolean;
  active: boolean;
}) {
  const [state, setState] = useState<Obj>({ approvalMode: "unknown" });
  const [busy, setBusy] = useState(false),
    [error, setError] = useState(""),
    [notice, setNotice] = useState("");
  const mounted = useRef(true),
    generation = useRef(0),
    mutating = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      generation.current++;
    };
  }, []);
  async function refresh() {
    if (!enabled || !online || mutating.current) return;
    const seq = ++generation.current;
    try {
      const data = await rpc(device, "bridge/session/settings/read", {
        threadId: thread,
      });
      if (mounted.current && seq === generation.current) {
        setState(data);
        setError("");
      }
    } catch (e: any) {
      if (mounted.current && seq === generation.current) setError(e.message);
    }
  }
  useEffect(() => {
    void refresh();
    const timer = setInterval(() => {
      if (document.visibilityState === "visible") void refresh();
    }, 7000);
    return () => clearInterval(timer);
  }, [device, thread, enabled, online]);
  async function update(patch: Obj) {
    if (mutating.current || !canWrite || active) return;
    mutating.current = true;
    generation.current++;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const data = await rpc(device, "bridge/session/settings/update", {
        threadId: thread,
        ...patch,
      });
      if (mounted.current) {
        setState(data);
        setNotice("已由本机确认，后续指令使用此设置。");
      }
    } catch (e: any) {
      if (mounted.current) setError(e.message);
    } finally {
      mutating.current = false;
      if (mounted.current) setBusy(false);
    }
  }
  const options: Obj[] = state.configOptions || [];
  const nativeMode = options.find((o) => o.category === "mode");
  const modes = approvalOptions(agy).filter(
    (o) =>
      !agy ||
      !nativeMode ||
      o.key === "dangerous" ||
      nativeMode.options.some((v: Obj) => v.value === o.key),
  );
  const disabled = !enabled || !canWrite || busy || active;
  return (
    <section
      className="session-controls"
      aria-label="会话审批与模型设置"
      aria-busy={busy}
    >
      <div className="session-controls-fields">
        <label>
          <span>审批模式</span>
          <Select
            aria-label="会话审批模式"
            value={state.approvalMode || "unknown"}
            disabled={disabled}
            options={[
              ...(!modes.some((o) => o.key === state.approvalMode)
                ? [
                    {
                      key: state.approvalMode || "unknown",
                      label:
                        state.approvalMode === "custom"
                          ? "本机自定义策略"
                          : "尚未确认 · 连接后同步",
                    },
                  ]
                : []),
              ...modes,
            ]}
            onChange={(v) => void update({ approvalMode: v })}
          />
        </label>
        {agy &&
          ["model", "thought_level"].map((cat) => {
            const o = options.find((o) => o.category === cat);
            return (
              <label key={cat}>
                <span>{cat === "model" ? "agy 模型" : "agy 推理强度"}</span>
                <Select
                  aria-label={cat === "model" ? "agy 模型" : "agy 推理强度"}
                  value={o?.currentValue || ""}
                  disabled={disabled || !o}
                  options={
                    o?.options?.map((v: Obj) => ({
                      key: v.value,
                      label: v.name || v.value,
                    })) || [{ key: "", label: "连接会话后读取可选项" }]
                  }
                  onChange={(v) =>
                    void update({ [cat === "model" ? "model" : "effort"]: v })
                  }
                />
              </label>
            );
          })}
        <Button
          size="small"
          disabled={!enabled || !online || busy}
          onClick={() => {
            void (async () => {
              try {
                if (!agy && canWrite)
                  await rpc(device, "thread/resume", { threadId: thread });
                await refresh();
              } catch (e: any) {
                setError(e.message);
              }
            })();
          }}
        >
          同步设置
        </Button>
      </div>
      {!enabled ? (
        <p className="muted">
          升级这台设备的连接程序后可设置审批模式{agy ? "、模型与推理强度" : ""}
          。
        </p>
      ) : (
        <p className="muted">
          {active
            ? "任务执行中，结束后可修改。"
            : "设置仅作用于当前会话；YOLO / Dangerous 允许直接执行命令和修改文件。"}
          {agy
            ? "模型与推理选项来自本机 agy；Dangerous 仅作用于网页执行器，不改变另一个终端的启动参数。"
            : "原生端未报告的策略不会被猜测为已开启。"}
        </p>
      )}
      {notice && (
        <p role="status" className="send-notice">
          {notice}
        </p>
      )}
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
    </section>
  );
}
