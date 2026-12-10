import React, { useEffect, useId, useRef, useState } from "react";
import { Button, Divider, Input, Modal, NoData, Select, Tag } from "animal-island-ui";
import {
  AlertCircleIcon,
  CheckIcon,
  ClockIcon,
  CopyIcon,
  LinkIcon,
  ShareIcon,
  ShieldAlertIcon,
  TrashIcon,
  UnlinkIcon,
} from "naive-icons";
import { api, Obj } from "./api";
import { PasswordInput } from "./password-input";

const DURATION_OPTIONS = [
  { key: "1", label: "1 小时" },
  { key: "24", label: "1 天" },
  { key: "168", label: "7 天" },
  { key: "720", label: "30 天" },
];

const MIN_PASSWORD_LENGTH = 8;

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
  const passwordId = useId();
  const passwordHintId = useId();
  const durationLabelId = useId();
  const linkId = useId();

  const [open, setOpen] = useState(false);
  const [hours, setHours] = useState(168);
  const [password, setPassword] = useState("");
  const [list, setList] = useState<Obj[]>([]);
  const [url, setURL] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState(false);
  const [creating, setCreating] = useState(false);
  const [loadingList, setLoadingList] = useState(false);
  const [revokingId, setRevokingId] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);
  const copyTimer = useRef<ReturnType<typeof setTimeout> | null>(null);

  const passwordLen = [...password].length;
  const passwordTooShort = passwordLen > 0 && passwordLen < MIN_PASSWORD_LENGTH;
  const canCreate =
    control && online && !busy && passwordLen >= MIN_PASSWORD_LENGTH;

  async function refresh() {
    setLoadingList(true);
    try {
      setList(
        await api(
          `shares?device=${encodeURIComponent(device)}&thread=${encodeURIComponent(thread)}`,
        ),
      );
    } finally {
      setLoadingList(false);
    }
  }

  useEffect(() => {
    if (!open) return;
    setError("");
    setNotice("");
    void refresh().catch((e) => setError(e.message));
  }, [open]);

  useEffect(() => {
    return () => {
      if (copyTimer.current) clearTimeout(copyTimer.current);
    };
  }, []);

  async function action(fn: () => Promise<void>) {
    setBusy(true);
    setError("");
    try {
      await fn();
    } catch (e: any) {
      setError(e.message || "操作失败，请重试。");
    } finally {
      setBusy(false);
    }
  }

  function closeModal() {
    setOpen(false);
    setError("");
    setNotice("");
    setCopied(false);
  }

  async function handleCreate(e: React.FormEvent) {
    e.preventDefault();
    if (!canCreate) return;
    setCreating(true);
    setNotice("");
    try {
      await action(async () => {
        const out = await api("shares", {
          device,
          thread,
          hours,
          password,
        });
        setURL(out.url);
        setPassword("");
        setCopied(false);
        setNotice("分享链接已生成，请复制链接并另行告知访客密码。");
        await refresh();
      });
    } finally {
      setCreating(false);
    }
  }

  async function handleCopy() {
    if (!url) return;
    setError("");
    try {
      await navigator.clipboard.writeText(url);
      setCopied(true);
      setNotice("分享链接已复制到剪贴板，请通过其他渠道发送密码。");
      if (copyTimer.current) clearTimeout(copyTimer.current);
      copyTimer.current = setTimeout(() => setCopied(false), 3500);
    } catch {
      setCopied(false);
      setError("无法自动写入剪贴板，请点击上方链接输入框手动选中复制。");
    }
  }

  async function handleRevoke(id: string) {
    setRevokingId(id);
    setNotice("");
    try {
      await action(async () => {
        const res = await fetch("/codex/api/shares", {
          method: "DELETE",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ id }),
        });
        const data = await res.json();
        if (!res.ok) throw new Error(data.error);
        if (url.includes(id)) {
          setURL("");
          setCopied(false);
        }
        setNotice("已撤销该分享链接，访客访问将立即失效。");
        await refresh();
      });
    } finally {
      setRevokingId(null);
    }
  }

  return (
    <>
      <Button
        icon={<ShareIcon size={15} color="currentColor" aria-hidden="true" />}
        onClick={() => setOpen(true)}
      >
        分享会话
      </Button>
      <Modal
        typewriter={false}
        open={open}
        width={600}
        className="share-modal"
        onClose={closeModal}
        title="分享 agy 会话"
        footer={<Button onClick={closeModal}>关闭</Button>}
      >
        <div className="share-modal-content" aria-busy={busy}>
          <div className="share-warning-banner">
            <span className="share-banner-icon" aria-hidden="true">
              <ShieldAlertIcon size={18} color="currentColor" />
            </span>
            <p>
              访客凭链接和独立密码即可拥有此会话的<strong>完整操作权限</strong>
              （查看历史、发送指令、回答提问与批准执行），操作会直接同步到原会话并使用这台设备的项目凭证，无需栖站密码。
            </p>
          </div>

          <form
            className="share-create-section"
            onSubmit={handleCreate}
            aria-label="创建分享链接"
          >
            <div className="share-form-grid">
              <div className="share-field">
                <label className="share-field-label" htmlFor={passwordId}>
                  独立分享密码
                </label>
                <PasswordInput
                  id={passwordId}
                  autoComplete="new-password"
                  minLength={MIN_PASSWORD_LENGTH}
                  maxLength={128}
                  placeholder="至少 8 个字符"
                  value={password}
                  disabled={!control || busy}
                  status={passwordTooShort ? "warning" : undefined}
                  aria-describedby={passwordHintId}
                  onChange={(e) => setPassword(e.target.value)}
                />
                <small
                  id={passwordHintId}
                  className={
                    "share-field-hint" +
                    (passwordTooShort
                      ? " is-warning"
                      : passwordLen >= MIN_PASSWORD_LENGTH
                        ? " is-ready"
                        : "")
                  }
                >
                  {passwordTooShort
                    ? `还需 ${MIN_PASSWORD_LENGTH - passwordLen} 个字符（当前 ${passwordLen} / ${MIN_PASSWORD_LENGTH}）`
                    : passwordLen >= MIN_PASSWORD_LENGTH
                      ? `密码长度已符合要求（${passwordLen} 个字符），创建后无法找回`
                      : "独立于栖站密码，至少 8 个字符；创建后无法查看或找回"}
                </small>
              </div>

              <div className="share-field share-field-duration">
                <label className="share-field-label" id={durationLabelId}>
                  链接有效期
                </label>
                <Select
                  aria-labelledby={durationLabelId}
                  className="share-select"
                  disabled={!control || busy}
                  value={String(hours)}
                  onChange={(val) => setHours(Number(val))}
                  options={DURATION_OPTIONS}
                />
              </div>
            </div>

            {!control && (
              <p className="share-inline-note" role="status">
                请先解锁远程控制，再创建或撤销链接。
              </p>
            )}
            {control && !online && (
              <p className="share-inline-note" role="status">
                当前设备离线，恢复在线后即可生成新链接。
              </p>
            )}

            <div className="share-create-actions">
              <Button
                htmlType="submit"
                type="primary"
                loading={creating}
                disabled={!canCreate}
                icon={
                  <LinkIcon size={16} color="currentColor" aria-hidden="true" />
                }
              >
                生成分享链接
              </Button>
            </div>
          </form>

          {url && (
            <section className="share-created" aria-label="本次生成的分享链接">
              <div className="share-created-head">
                <label className="share-field-label" htmlFor={linkId}>
                  分享链接（仅本次显示，请另行告知访客密码）
                </label>
                <Tag color="app-teal" variant="soft" size="small">
                  仅显示一次
                </Tag>
              </div>
              <div className="share-created-row">
                <Input
                  id={linkId}
                  readOnly
                  className="share-input share-link-input"
                  value={url}
                  onFocus={(e) => e.currentTarget.select()}
                  onClick={(e) => e.currentTarget.select()}
                />
                <Button
                  type={copied ? "default" : "primary"}
                  icon={
                    copied ? (
                      <CheckIcon
                        size={16}
                        color="currentColor"
                        aria-hidden="true"
                      />
                    ) : (
                      <CopyIcon
                        size={16}
                        color="currentColor"
                        aria-hidden="true"
                      />
                    )
                  }
                  onClick={() => void handleCopy()}
                >
                  {copied ? "已复制" : "复制链接"}
                </Button>
              </div>
            </section>
          )}

          {notice && !error && (
            <p role="status" className="share-alert share-alert-success">
              <CheckIcon size={16} color="currentColor" aria-hidden="true" />
              <span>{notice}</span>
            </p>
          )}

          {error && (
            <p role="alert" className="error share-alert share-alert-error">
              <AlertCircleIcon
                size={16}
                color="currentColor"
                aria-hidden="true"
              />
              <span>{error}</span>
            </p>
          )}

          <Divider type="hairline" />

          <section className="share-list-section" aria-label="有效分享列表">
            <div className="share-list-head">
              <h3>有效分享 · {list.length}</h3>
              {loadingList && (
                <small role="status" className="muted">
                  正在刷新…
                </small>
              )}
            </div>

            {list.length > 0 ? (
              <div className="share-link-list">
                {list.map((s) => (
                  <div key={s.id} className="share-link-row">
                    <div className="share-link-meta">
                      <span className="share-link-created">
                        {new Date(s.created * 1000).toLocaleString()} 创建
                      </span>
                      <small className="share-link-expires">
                        <ClockIcon
                          size={13}
                          color="currentColor"
                          aria-hidden="true"
                        />
                        <span>
                          {new Date(s.expires * 1000).toLocaleString()} 到期
                        </span>
                      </small>
                    </div>
                    <Button
                      size="small"
                      danger
                      loading={revokingId === s.id}
                      disabled={!control || busy}
                      icon={
                        <TrashIcon
                          size={14}
                          color="currentColor"
                          aria-hidden="true"
                        />
                      }
                      onClick={() => void handleRevoke(s.id)}
                    >
                      撤销
                    </Button>
                  </div>
                ))}
              </div>
            ) : !loadingList ? (
              <NoData
                size="small"
                variant="simple"
                bordered
                icon={
                  <UnlinkIcon
                    size={28}
                    color="currentColor"
                    aria-hidden="true"
                  />
                }
                title="此会话暂无有效分享"
                description="设置独立密码并生成链接后，活跃链接会显示在这里。"
              />
            ) : null}
          </section>
        </div>
      </Modal>
    </>
  );
}
