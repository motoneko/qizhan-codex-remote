import React, { useEffect, useState } from "react";
import { Button, Modal } from "animal-island-ui";
import { api, Obj } from "./api";
export function SessionSharing({
  device,
  thread,
  control,
  online,
}: {
  device: string;
  thread: string;
  control: boolean;
  online: boolean;
}) {
  const [open, setOpen] = useState(false),
    [hours, setHours] = useState(168),
    [password, setPassword] = useState(""),
    [list, setList] = useState<Obj[]>([]),
    [url, setURL] = useState(""),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [copied, setCopied] = useState(false);
  async function refresh() {
    setList(
      await api(
        `shares?device=${encodeURIComponent(device)}&thread=${encodeURIComponent(thread)}`,
      ),
    );
  }
  useEffect(() => {
    if (open) void refresh().catch((e) => setError(e.message));
  }, [open]);
  async function action(fn: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await fn();
    } catch (e: any) {
      setError(e.message);
    } finally {
      setBusy(false);
    }
  }
  return (
    <>
      <Button onClick={() => setOpen(true)}>分享会话</Button>
      <Modal
        typewriter={false}
        open={open}
        onClose={() => setOpen(false)}
        title="分享 agy 会话"
        footer={null}
      >
        <p>
          持有链接和分享密码的人无需栖站密码，即可查看此会话的历史、发送指令、回答提问和批准执行。操作会同步到原会话，并使用这台设备的项目和凭证。
        </p>
        <label>
          独立分享密码
          <input
            type="password"
            autoComplete="new-password"
            minLength={8}
            maxLength={128}
            placeholder="至少 8 个字符"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
          />
        </label>
        <label>
          链接有效期{" "}
          <select
            value={hours}
            onChange={(e) => setHours(Number(e.target.value))}
          >
            <option value={1}>1 小时</option>
            <option value={24}>1 天</option>
            <option value={168}>7 天</option>
            <option value={720}>30 天</option>
          </select>
        </label>
        {!control && <p>请先解锁远程控制，再创建或撤销链接。</p>}
        <Button
          type="primary"
          disabled={!control || !online || busy || [...password].length < 8}
          onClick={() =>
            void action(async () => {
              const out = await api("shares", {
                device,
                thread,
                hours,
                password,
              });
              setURL(out.url);
              setPassword("");
              setCopied(false);
              await refresh();
            })
          }
        >
          生成分享链接
        </Button>
        {url && (
          <div className="share-created">
            <label>
              分享链接（仅本次显示，请另行告知访客密码）
              <input
                readOnly
                value={url}
                onFocus={(e) => e.currentTarget.select()}
              />
            </label>
            <Button
              onClick={() =>
                void action(async () => {
                  await navigator.clipboard.writeText(url);
                  setCopied(true);
                })
              }
            >
              {copied ? "已复制" : "复制链接"}
            </Button>
          </div>
        )}
        {error && (
          <p role="alert" className="error">
            {error}
          </p>
        )}
        <h3>有效分享 · {list.length}</h3>
        {list.map((s) => (
          <div key={s.id} className="share-link-row">
            <span>
              {new Date(s.created * 1000).toLocaleString()} 创建
              <br />
              <small>{new Date(s.expires * 1000).toLocaleString()} 到期</small>
            </span>
            <Button
              disabled={!control || busy}
              onClick={() =>
                void action(async () => {
                  const res = await fetch("/codex/api/shares", {
                    method: "DELETE",
                    headers: { "Content-Type": "application/json" },
                    body: JSON.stringify({ id: s.id }),
                  });
                  const data = await res.json();
                  if (!res.ok) throw new Error(data.error);
                  if (url.includes(s.id)) setURL("");
                  await refresh();
                })
              }
            >
              撤销
            </Button>
          </div>
        ))}
        {!list.length && <p className="muted">此会话暂无有效分享。</p>}
      </Modal>
    </>
  );
}
