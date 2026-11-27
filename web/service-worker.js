// Notification-only worker. Never caches private pages, transcripts, or API data.
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) =>
  event.waitUntil(self.clients.claim()),
);
self.addEventListener("push", (event) => {
  let data = { title: "栖站 Codex", body: "有新的任务状态" };
  try {
    data = event.data.json();
  } catch {}
  event.waitUntil(
    self.registration.showNotification(data.title, {
      body: data.body,
      tag: "qizhan-codex",
      data: { url: "/codex/" },
    }),
  );
});
self.addEventListener("notificationclick", (event) => {
  event.notification.close();
  event.waitUntil(
    self.clients
      .matchAll({ type: "window", includeUncontrolled: true })
      .then((clients) => {
        const page = clients.find((c) =>
          new URL(c.url).pathname.startsWith("/codex/"),
        );
        return page ? page.focus() : self.clients.openWindow("/codex/");
      }),
  );
});
