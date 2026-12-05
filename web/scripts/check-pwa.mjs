import { readFile, access } from "node:fs/promises";
import { join } from "node:path";

const dist = join(process.cwd(), "dist");
const required = ["manifest.webmanifest", "sw.js", "offline.html", "pwa-192.png", "pwa-512.png", "index.html"];
for (const file of required) {
  await access(join(dist, file));
}
const manifest = JSON.parse(await readFile(join(dist, "manifest.webmanifest"), "utf8"));
if (!manifest.icons?.some((icon) => icon.sizes === "192x192") ||
    !manifest.icons?.some((icon) => icon.sizes === "512x512")) {
  throw new Error("manifest icons missing 192/512");
}
if (manifest.display !== "standalone" || manifest.start_url !== "/") {
  throw new Error("manifest is not installable");
}
const html = await readFile(join(dist, "index.html"), "utf8");
if (!html.includes("manifest.webmanifest")) throw new Error("index does not link the manifest");
const sw = await readFile(join(dist, "sw.js"), "utf8");
if (!sw.includes("/api/") || !sw.includes("offline.html")) throw new Error("service worker missing offline/API handling");
console.log("PWA assets OK: manifest, service worker, offline page and icons are present.");
