import React, { useState } from "react";
import { Button, Input } from "animal-island-ui";
import type { InputProps } from "animal-island-ui";
import { EyeIcon, EyeOffIcon, LockIcon } from "naive-icons";

export interface PasswordInputProps extends Omit<
  InputProps,
  "type" | "prefix" | "suffix"
> {
  showLabel?: string;
  hideLabel?: string;
}

export function PasswordInput({
  showLabel = "显示密码",
  hideLabel = "隐藏密码",
  disabled,
  className,
  ...rest
}: PasswordInputProps) {
  const [visible, setVisible] = useState(false);

  return (
    <Input
      {...rest}
      type={visible ? "text" : "password"}
      disabled={disabled}
      className={["share-input", className].filter(Boolean).join(" ")}
      prefix={<LockIcon size={16} color="currentColor" aria-hidden="true" />}
      suffix={
        <Button
          type="text"
          htmlType="button"
          className="share-password-toggle"
          aria-label={visible ? hideLabel : showLabel}
          aria-pressed={visible}
          disabled={disabled}
          onClick={() => setVisible((v) => !v)}
        >
          {visible ? (
            <EyeOffIcon size={16} color="currentColor" aria-hidden="true" />
          ) : (
            <EyeIcon size={16} color="currentColor" aria-hidden="true" />
          )}
        </Button>
      }
    />
  );
}
