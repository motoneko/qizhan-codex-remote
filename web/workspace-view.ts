import { useEffect, useRef, useState } from "react";
export function useWorkspaceView() {
  const [focus, setFocus] = useState(false),
    [fullscreen, setFullscreen] = useState(false),
    [notice, setNotice] = useState("");
  const native = useRef(false);
  useEffect(() => {
    const changed = () => {
      const active = !!document.fullscreenElement;
      setFullscreen(active);
      if (native.current && !active) {
        setFocus(false);
        native.current = false;
      }
    };
    const escape = (event: KeyboardEvent) => {
      if (
        event.key === "Escape" &&
        !document.fullscreenElement &&
        !document.querySelector("[role=dialog]")
      )
        setFocus(false);
    };
    const resize = () =>
      document.documentElement.style.setProperty(
        "--workspace-height",
        `${window.visualViewport?.height || innerHeight}px`,
      );
    document.addEventListener("fullscreenchange", changed);
    window.addEventListener("keydown", escape);
    window.visualViewport?.addEventListener("resize", resize);
    window.addEventListener("resize", resize);
    resize();
    return () => {
      document.removeEventListener("fullscreenchange", changed);
      window.removeEventListener("keydown", escape);
      window.visualViewport?.removeEventListener("resize", resize);
      window.removeEventListener("resize", resize);
    };
  }, []);
  useEffect(() => {
    if (!focus) return;
    const previous = document.body.style.overflow;
    document.body.style.overflow = "hidden";
    return () => {
      document.body.style.overflow = previous;
    };
  }, [focus]);
  async function toggleFullscreen() {
    if (document.fullscreenElement) {
      try {
        await document.exitFullscreen();
        native.current = false;
        setFullscreen(false);
        setFocus(false);
      } catch {
        setNotice("请使用浏览器的退出全屏按钮或 Esc 键返回。");
      }
      return;
    }
    setFocus(true);
    setNotice("");
    try {
      if (
        !document.documentElement.requestFullscreen ||
        !document.fullscreenEnabled
      )
        throw new Error();
      await document.documentElement.requestFullscreen();
      native.current = true;
      setFullscreen(true);
    } catch {
      setNotice(
        "已铺满当前页面。此浏览器不支持系统全屏，可点击“退出专注”返回。",
      );
    }
  }
  async function toggleFocus() {
    if (document.fullscreenElement) {
      try {
        await document.exitFullscreen();
        native.current = false;
        setFullscreen(false);
      } catch {
        setNotice("请先退出浏览器全屏。");
        return;
      }
    }
    setFocus(!focus);
    setNotice("");
  }
  return { focus, fullscreen, notice, toggleFullscreen, toggleFocus };
}
