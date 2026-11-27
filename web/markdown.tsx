import React from "react";
import DOMPurify from "dompurify";
import { Marked } from "marked";
import markedKatex from "marked-katex-extension";
import hljs from "highlight.js/lib/common";
import "katex/dist/katex.min.css";
const md = new Marked();
md.use(markedKatex({ throwOnError: false }));
md.use({
  renderer: {
    html() {
      return "";
    },
    code({ text, lang }) {
      const code =
        lang && hljs.getLanguage(lang)
          ? hljs.highlight(text, { language: lang }).value
          : hljs.highlightAuto(text).value;
      return `<pre><code>${code}</code></pre>`;
    },
  },
});
export function Markdown({ text }: { text: string }) {
  const html = DOMPurify.sanitize(md.parse(text, { async: false }) as string, {
    ADD_TAGS: [
      "annotation",
      "semantics",
      "math",
      "mi",
      "mo",
      "mn",
      "msup",
      "msub",
      "mrow",
    ],
    FORBID_TAGS: ["form", "input", "button", "iframe", "style"],
  });
  return (
    <div className="markdown" dangerouslySetInnerHTML={{ __html: html }} />
  );
}
