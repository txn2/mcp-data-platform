import fs from "fs";
import path from "path";
import { fileURLToPath } from "url";

// Pages that were there before the new look and are not rebuilt yet (#3268):
// what each is still allowed to have. `make ratchet-check` refuses a longer
// list, so a page that is rebuilt leaves it and a new one is never on it.
//
//   E2E_PORT=<port> npm run test:phone && node e2e/screenshots/prune-exceptions.mjs

const FILE = path.join(path.dirname(fileURLToPath(import.meta.url)), "..", "page-exceptions.json");

export type Exceptions = Record<string, string[]>;

const listed: Exceptions = fs.existsSync(FILE) ? (JSON.parse(fs.readFileSync(FILE, "utf-8")) as Exceptions) : {};

/** What a page has and is not allowed to, each with what was found. */
export function notAllowed(page: string, found: Record<string, string[]>): string[] {
  return Object.entries(found)
    .filter(([look, what]) => what.length > 0 && !listed[page]?.includes(look))
    .map(([look, what]) => `${look}: ${what.join("; ")}`);
}
