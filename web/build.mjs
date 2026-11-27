import { build } from "esbuild";
import { mkdir, rm, copyFile } from "node:fs/promises";
await rm("web/dist", { recursive: true, force: true });
await mkdir("web/dist/assets", { recursive: true });
await build({
  entryPoints: ["web/app.tsx"],
  bundle: true,
  minify: true,
  sourcemap: false,
  outdir: "web/dist/assets",
  entryNames: "app",
  assetNames: "[name]-[hash]",
  publicPath: "/codex/assets",
  loader: { ".woff2": "file", ".woff": "file", ".ttf": "file", ".svg": "file" },
  target: "es2022",
});
await copyFile("web/index.html", "web/dist/index.html");

await copyFile("web/service-worker.js", "web/dist/service-worker.js");

await import("../deploy/licenses.mjs");
