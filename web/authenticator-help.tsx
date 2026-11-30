import React from "react";

export function AuthenticatorHelp() {
  return (
    <details className="authenticator-help">
      <summary>第一次使用？验证码从哪里来？</summary>
      <p>
        这是手机验证器生成的 6 位动态码，每 30
        秒更新一次。它不是站点密码，也不会通过短信或邮件发送。
      </p>
      <ol>
        <li>
          已有验证器：打开其中的 <strong>Qizhan / Codex</strong>{" "}
          记录，输入当前的 6 位数字。
        </li>
        <li>
          尚未设置：在最初配置栖站的电脑上打开私密的{" "}
          <code>authenticator-setup.html</code>，用手机验证器的“添加账号 /
          扫描二维码”导入。也可使用设置页提供的手动密钥。
        </li>
        <li>回到此处输入动态码。新电脑沿用这个验证器，无需重新设置。</li>
      </ol>
      <p>
        Windows 设置文件：在文件资源管理器地址栏粘贴{" "}
        <code>%USERPROFILE%\.qizhan-codex\authenticator-setup.html</code>
        。部署时也会保存 <code>totp-enrollment.txt</code> 导入文件。
      </p>
      <p className="muted">
        请在原配置电脑读取设置文件，不要转发二维码或密钥。没有该文件时，需要由站点所有者从私密部署备份恢复。验证码已使用时，请等待下一组数字；持续无效请检查手机时间是否自动同步。
      </p>
    </details>
  );
}
