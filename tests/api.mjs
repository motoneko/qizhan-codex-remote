import test from "node:test";
import assert from "node:assert/strict";

test("concurrent expired-session responses hide private content and navigate once", async (t) => {
  const navigations = [];
  globalThis.document = {
    documentElement: { style: { visibility: "visible" } },
    title: "Codex 遥控台",
  };
  globalThis.location = {
    replace(url) {
      assert.equal(document.documentElement.style.visibility, "hidden");
      assert.equal(document.title, "栖站");
      navigations.push(url);
    },
  };
  t.after(() => {
    delete globalThis.document;
    delete globalThis.location;
  });
  t.mock.method(globalThis, "fetch", async () =>
    Response.json({ error: "请先登录" }, { status: 401 }),
  );
  const { api, lockPortal } = await import("../web/api.ts");
  const results = await Promise.allSettled([api("session"), api("devices")]);
  for (const result of results) {
    assert.equal(result.status, "rejected");
    assert.match(result.reason.message, /请先登录/);
  }
  // A separate navigation request can discover expiration after API polling.
  lockPortal();
  assert.deepEqual(navigations, ["/"]);
});
