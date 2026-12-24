// Writes page-exceptions.json from the last full `npm run test:phone`: what
// each page still has. Without --all it only removes, so a page that got
// worse still fails; --all is for the list's first version.
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const here = path.dirname(fileURLToPath(import.meta.url));
const FILE = path.join(here, "page-exceptions.json");
const RUN = path.resolve(here, "../../../build/phone-width");

const now = {};
for (const file of fs.readdirSync(RUN, { recursive: true }).filter((f) => f.endsWith(".json"))) {
  const { name, found } = JSON.parse(fs.readFileSync(path.join(RUN, file), "utf-8"));
  for (const [look, what] of Object.entries(found ?? {})) if (what.length > 0) (now[name] ??= new Set()).add(look);
}
const was = process.argv.includes("--all") ? null : JSON.parse(fs.readFileSync(FILE, "utf-8"));
const kept = Object.keys(now)
  .sort()
  .map((page) => [page, [...now[page]].filter((look) => !was || was[page]?.includes(look)).sort()])
  .filter(([, looks]) => looks.length > 0);
fs.writeFileSync(FILE, `${JSON.stringify(Object.fromEntries(kept), null, 2)}\n`);
console.log(`${kept.length} pages, ${kept.reduce((n, [, l]) => n + l.length, 0)} exceptions`);
