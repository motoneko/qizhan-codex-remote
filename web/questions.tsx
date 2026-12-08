import React, { createContext, useContext, useState } from "react";
import { Button } from "animal-island-ui";
import type { Obj } from "./api";
import { questionId } from "./interactions";

export function QuestionForm({
  questions,
  disabled,
  onSubmit,
}: {
  questions: Obj[];
  disabled: boolean;
  onSubmit: (answers: Record<string, string>) => Promise<void>;
}) {
  const [answers, setAnswers] = useState<Record<string, string>>({});
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");
  return (
    <form
      className="question-form"
      onSubmit={async (event) => {
        event.preventDefault();
        if (
          disabled ||
          submitting ||
          !questions.length ||
          questions.some((q) => !answers[q.id]?.trim())
        )
          return;
        setSubmitting(true);
        setError("");
        try {
          await onSubmit(answers);
        } catch (e: any) {
          setError(e.message);
        } finally {
          setSubmitting(false);
        }
      }}
    >
      {questions.map((q) => (
        <fieldset key={q.id} disabled={disabled || submitting}>
          <legend>{q.question}</legend>
          {q.header && <small>{q.header}</small>}
          <div className="question-options">
            {q.options?.map((option: Obj) => (
              <Button
                key={option.label}
                size="small"
                type={answers[q.id] === option.label ? "primary" : "default"}
                aria-pressed={answers[q.id] === option.label}
                disabled={disabled || submitting}
                onClick={() =>
                  setAnswers((old) => ({ ...old, [q.id]: option.label }))
                }
              >
                <span>
                  {option.label}
                  {option.description && <small>{option.description}</small>}
                </span>
              </Button>
            ))}
          </div>
          <label>
            <span className="sr-only">{q.question} 自定义回答</span>
            {q.isSecret ? (
              <input
                type="password"
                autoComplete="off"
                value={answers[q.id] || ""}
                onChange={(e) =>
                  setAnswers((old) => ({ ...old, [q.id]: e.target.value }))
                }
              />
            ) : (
              <textarea
                rows={2}
                maxLength={16000}
                placeholder="选择选项，或输入自己的回答"
                value={answers[q.id] || ""}
                onChange={(e) =>
                  setAnswers((old) => ({ ...old, [q.id]: e.target.value }))
                }
              />
            )}
          </label>
        </fieldset>
      ))}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <Button
        type="primary"
        htmlType="submit"
        loading={submitting}
        disabled={
          disabled ||
          submitting ||
          !questions.length ||
          questions.some((q) => !answers[q.id]?.trim())
        }
      >
        提交回答
      </Button>
    </form>
  );
}

export const QuestionActions = createContext<{
  disabled: boolean;
  checking?: boolean;
  answered: Set<string>;
  respond: (item: Obj, answers: Record<string, string>) => Promise<void>;
}>({ disabled: true, answered: new Set(), respond: async () => {} });

export function AsyncQuestions({ item }: { item: Obj }) {
  const actions = useContext(QuestionActions);
  if (!Array.isArray(item.questions) || !item.questions.length) return null;
  const done =
    actions.answered.has(item.id) ||
    item.questions.every((_: Obj, i: number) =>
      actions.answered.has(questionId(item.id, i)),
    );
  return (
    <section className="async-questions" aria-label="Codex 提问">
      <strong>{done ? "已回答 Codex 的提问" : "Codex 想听听你的意见"}</strong>
      {done ? null : actions.checking ? (
        <p role="status">正在核对其他客户端的回答状态…</p>
      ) : (
        <QuestionForm
          questions={item.questions.map((q: Obj, i: number) => ({
            id: String(i),
            question: q.title,
            options: q.options?.map((label: string) => ({ label })),
          }))}
          disabled={actions.disabled}
          onSubmit={(answers) => actions.respond(item, answers)}
        />
      )}
    </section>
  );
}
