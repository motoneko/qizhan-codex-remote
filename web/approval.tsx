import React, { useState } from "react";
import { Button, Card, Tag } from "animal-island-ui";
import type { Obj } from "./api";
import { QuestionForm } from "./questions";
export function Approval({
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
        <p>{p.reason || p.message || "会话正在等待确认"}</p>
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
