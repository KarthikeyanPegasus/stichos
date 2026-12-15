import { readFile, readdir, stat } from "node:fs/promises";
import { join } from "node:path";

const dist = join(process.cwd(), "dist");
const index = await readFile(join(dist, "index.html"), "utf8");
const entryMatch = index.match(/assets\/(index-[^"']+\.js)/);
if (!entryMatch) throw new Error("entry JS bundle not found in dist/index.html");
const entryPath = join(dist, "assets", entryMatch[1]);
const entrySize = (await stat(entryPath)).size;
const maxEntryBytes = 500 * 1024;
if (entrySize > maxEntryBytes) {
  throw new Error(`entry bundle ${entryMatch[1]} is ${(entrySize / 1024).toFixed(1)} kB, budget is ${(maxEntryBytes / 1024).toFixed(0)} kB`);
}
const assets = (await readdir(join(dist, "assets"))).filter((name) => name.endsWith(".js"));
const chunks = [];
for (const name of assets) {
  const bytes = (await stat(join(dist, "assets", name))).size;
  chunks.push({ name, bytes });
}
chunks.sort((a, b) => b.bytes - a.bytes);
if (chunks.length < 5) throw new Error(`expected route-level code splitting (${chunks.length} JS chunks)`);
console.log(`Bundle checks OK: entry ${entryMatch[1]} is ${(entrySize / 1024).toFixed(1)} kB across ${chunks.length} JS chunks.`);
console.log("Largest chunks:", chunks.slice(0, 5).map((c) => `${c.name} ${(c.bytes / 1024).toFixed(1)} kB`).join(", "));
