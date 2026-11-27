import React, { useEffect, useRef, useState } from "react";
import { Button, Card, Input, Select, Tag } from "animal-island-ui";
import { api, Obj } from "./api";

type Props = {
  control: boolean;
  onUnlock: () => void;
  onClose: () => void;
  onSelect: (id: string) => void;
};
export function DeviceSetup({ control, onUnlock, onClose, onSelect }: Props) {
  const [platforms, setPlatforms] = useState<Obj[]>([]),
    [platform, setPlatform] = useState(
      navigator.platform.startsWith("Win") ? "windows-amd64" : "linux-amd64",
    ),
    [name, setName] = useState("我的新电脑");
  const [install, setInstall] = useState<Obj | null>(null),
    [state, setState] = useState<Obj | null>(null),
    [error, setError] = useState(""),
    [busy, setBusy] = useState(false),
    [now, setNow] = useState(Date.now());
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    api("installers")
      .then(setPlatforms)
      .catch((e) => setError(e.message));
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => {
      mounted.current = false;
      clearInterval(timer);
    };
  }, []);
  useEffect(() => {
    if (!install) return;
    let active = true;
    const poll = async () => {
      try {
        const s = await api(
          "install/status?id=" + encodeURIComponent(install.id),
        );
        if (active) {
          setState(s);
          setError("");
        }
      } catch (e: any) {
        if (active) setError(e.message);
      }
    };
    void poll();
    const timer = setInterval(poll, 3000);
    return () => {
      active = false;
      clearInterval(timer);
    };
  }, [install?.id]);
  const chosen = platforms.find((p) => p.id === platform),
    windows = platform.startsWith("windows"),
    seconds = Math.max(
      0,
      Math.ceil(((install?.expires || 0) * 1000 - now) / 1000),
    );
  const paired = state?.status === "paired",
    expired =
      !!install && !paired && (seconds === 0 || state?.status === "expired");
  const status = paired
    ? state?.ready && state?.online
      ? "连接完成，可以使用"
      : state?.online
        ? "已绑定，等待 Codex"
        : "已绑定，等待连接程序上线"
    : expired
      ? "安装包已过期或取消"
      : install
        ? "等待这台电脑完成安装"
        : "下载后自动检查绑定状态";
  async function download() {
    setBusy(true);
    setError("");
    try {
      if (install && !paired) {
        await api("install/cancel", { id: install.id });
        setInstall(null);
        setState(null);
      }
      const response = await fetch("/codex/api/install/download", {
        method: "POST",
        credentials: "same-origin",
        cache: "no-store",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ name, platform }),
        signal: AbortSignal.timeout(90000),
      });
      if (!response.ok) {
        const data = await response.json();
        throw new Error(data.error || "安装包下载失败");
      }
      const bytes = await response.arrayBuffer(),
        checksum = response.headers.get("X-Qizhan-SHA256"),
        id = response.headers.get("X-Qizhan-Pairing-ID"),
        expires = Number(response.headers.get("X-Qizhan-Expires"));
      const hash = Array.from(
        new Uint8Array(await crypto.subtle.digest("SHA-256", bytes)),
        (b) => b.toString(16).padStart(2, "0"),
      ).join("");
      if (!id || !expires || hash !== checksum)
        throw new Error("下载完整性校验失败，请重试");
      if (!mounted.current) return;
      const url = URL.createObjectURL(
          new Blob([bytes], { type: "application/zip" }),
        ),
        a = document.createElement("a");
      a.href = url;
      a.download = `qizhan-${platform}-setup.zip`;
      document.body.append(a);
      a.click();
      a.remove();
      setTimeout(() => URL.revokeObjectURL(url), 30000);
      setInstall({ id, expires, checksum, platform, name });
      setState({ status: "waiting" });
    } catch (e: any) {
      if (mounted.current) setError(e.message);
    } finally {
      if (mounted.current) setBusy(false);
    }
  }
  return (
    <section className="device-setup" aria-label="连接新电脑">
      <div className="setup-heading">
        <div>
          <h1>让新电脑，加入你的小岛。</h1>
          <p className="muted">
            在要连接的电脑上打开此页，下载、安装，然后回到这里。
          </p>
        </div>
        <Button onClick={onClose}>返回会话</Button>
      </div>
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <div className="setup-grid">
        <Card>
          <div className="stack">
            <Tag color="app-teal">1 · 下载连接程序</Tag>
            <h2>这是一台什么电脑？</h2>
            <label>运行 Codex 的环境</label>
            <Select
              aria-label="安装系统"
              value={platform}
              onChange={setPlatform}
              options={platforms.map((p) => ({
                key: p.id,
                label: p.label + (p.available ? "" : " · 暂不可用"),
              }))}
            />
            <label>给设备起个名字</label>
            <Input
              aria-label="新设备名称"
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={40}
              placeholder="例如：书房电脑 / 工作 WSL"
            />
            <p className="muted">
              Windows 桌面和 WSL 是独立环境；两边都要使用时，请分别绑定。
            </p>
            {!control && (
              <>
                <p>
                  使用已有手机验证器解锁控制即可，新电脑不用重新绑定验证器。
                </p>
                <Button onClick={onUnlock}>输入验证码，开始绑定</Button>
              </>
            )}
            <Button
              type="primary"
              loading={busy}
              disabled={
                !control || !name.trim() || !chosen?.available || busy || paired
              }
              onClick={download}
            >
              {paired
                ? "这台电脑已绑定"
                : install
                  ? "重新下载安装包"
                  : "下载并绑定这台电脑"}
            </Button>
            {chosen?.available && (
              <small>
                约 {(chosen.size / 1024 / 1024).toFixed(1)} MB ·
                站点地址与配对信息已自动填写
              </small>
            )}
            <small>
              安装包含一次性绑定凭据，10
              分钟有效。请勿转发；重新下载会使旧包失效。
            </small>
          </div>
        </Card>
        <Card>
          <div className="stack">
            <Tag color="app-yellow">2 · 在电脑上安装</Tag>
            <h2>只需选择项目目录。</h2>
            {windows ? (
              <>
                <p>
                  解压整个 ZIP，双击 <code>install.cmd</code>
                  ，在向导中选择允许访问的项目目录。
                </p>
                <p>
                  向导自动查找已安装的 Codex
                  桌面应用，并设置连接程序随用户登录启动。
                </p>
                <p>
                  不会关闭正在运行的
                  Codex。等任务完成后，自行关闭旧桌面，通过新建的{" "}
                  <strong>Codex - Qizhan Remote</strong> 快捷方式打开。
                </p>
                <small>
                  Windows
                  程序未作商业代码签名，请确认下载来自自己的栖站；无需关闭系统安全防护。
                </small>
              </>
            ) : (
              <>
                <p>在 WSL / Linux 中解压 ZIP，进入解压目录，在终端运行：</p>
                <pre>
                  <code>bash ./install.sh</code>
                </pre>
                <p>
                  输入允许访问的项目根目录并确认。安装器会保存配对信息、启动连接程序，并配置可用的用户登录启动方式。
                </p>
                <p>
                  请使用运行 Codex 的普通用户；不需要 sudo。Codex
                  的共享后台需已启动。
                </p>
              </>
            )}
            <small>
              只共享你选中的目录及子目录。模型、密钥和权限沿用电脑上已有的 Codex
              配置。
            </small>
          </div>
        </Card>
        <Card>
          <div className="stack" aria-live="polite">
            <Tag color={paired ? "app-green" : "app-orange"}>3 · 等待连接</Tag>
            <h2>{status}</h2>
            {install && (
              <>
                <p>{install.name}</p>
                {!paired && !expired && (
                  <p>
                    安装包剩余有效时间：{Math.floor(seconds / 60)} 分{" "}
                    {seconds % 60} 秒
                  </p>
                )}
                {paired ? (
                  <>
                    <p>
                      {state?.online
                        ? state?.ready
                          ? "已接入这台电脑的 Codex，可以打开会话继续工作。"
                          : "连接程序已经在线，请按安装提示接入本机 Codex。"
                        : "配对已完成，正在等待连接程序上线。"}
                    </p>
                    <Button
                      type="primary"
                      onClick={() => onSelect(state.device)}
                    >
                      查看这台设备
                    </Button>
                    <Button
                      onClick={() => {
                        setInstall(null);
                        setState(null);
                      }}
                    >
                      继续绑定另一台
                    </Button>
                  </>
                ) : (
                  <>
                    <p>
                      {expired
                        ? "回到第一步重新下载，然后运行新包中的安装向导。"
                        : "完成安装后，这里会自动更新，无需刷新网页。"}
                    </p>
                    <Button
                      disabled={!control || busy || expired}
                      onClick={async () => {
                        try {
                          await api("install/cancel", { id: install.id });
                          setState({ status: "expired" });
                        } catch (e: any) {
                          setError(e.message);
                        }
                      }}
                    >
                      取消本次绑定
                    </Button>
                  </>
                )}
                <details>
                  <summary>安装包校验值</summary>
                  <code className="setup-checksum">
                    SHA-256: {install.checksum}
                  </code>
                </details>
              </>
            )}
            {!install && (
              <p>
                这里会区分“已绑定”“连接程序在线”和“Codex
                就绪”，方便确认还差哪一步。
              </p>
            )}
          </div>
        </Card>
      </div>
    </section>
  );
}
