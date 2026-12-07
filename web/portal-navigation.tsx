import {backendID} from "./backend";
import React, { useEffect, useState } from "react";
import { lockPortal } from "./api";
export function PortalNavigation() {
  const [links, setLinks] = useState<
    { id: string; title: string; href: string }[]
  >([]);
  useEffect(() => {
    const controller = new AbortController();
    fetch("/portal-api/navigation", {
      credentials: "same-origin",
      cache: "no-store",
      signal: controller.signal,
    })
      .then(async (response) => {
        if (response.status === 401) {
          lockPortal();
          return [];
        }
        if (!response.ok) throw new Error("navigation unavailable");
        return response.json();
      })
      .then(setLinks)
      .catch(() => {});
    return () => controller.abort();
  }, []);
  return (
    <nav className="module-nav" aria-label="全站导航">
      {links.map((link) => (
        <a
          key={link.id}
          href={link.href}
          className={link.id === backendID ? "active" : ""}
          aria-current={link.id === backendID ? "page" : undefined}
        >
          {link.title}
        </a>
      ))}
    </nav>
  );
}
