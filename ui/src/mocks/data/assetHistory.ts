import type { Asset, AssetVersion } from "@/api/portal/types";
import { ago, ownerOf, PEOPLE } from "./assetStore";
import { versionsForAsset } from "./assetVersions";
import { mockContent } from "./content";

// Every version of an asset, with its text. Saving, going back and correcting
// all add one, so the page shows what it did.

const DAY = 86_400_000;
const WHY = ["Uses the numbers of last week", "", "Leaves out the stores that are closed", "The change from last week is a percentage now, and the note under the table says which stores are left out"];

const versions = new Map<string, AssetVersion[]>();
const texts = new Map<string, string>();

function made(a: Asset): AssetVersion[] {
  const written = new Map(versionsForAsset(a.id).map((v) => [v.version, v]));
  return Array.from({ length: a.current_version }, (_, i) => {
    const version = a.current_version - i;
    return {
      id: `ver-${a.id}-${version}`,
      asset_id: a.id,
      s3_key: a.s3_key,
      content_type: a.content_type,
      created_by: version % 3 === 0 ? PEOPLE[1]! : ownerOf(a),
      change_summary: version === 1 ? "" : WHY[version % WHY.length]!,
      ...written.get(version),
      version,
      size_bytes: Math.max(12, a.size_bytes - i * 5),
      created_at: i === 0 ? a.updated_at : new Date(Date.parse(a.updated_at) - i * 6 * DAY).toISOString(),
    } as AssetVersion;
  });
}

export function versionsOfAsset(a: Asset): AssetVersion[] {
  const kept = versions.get(a.id) ?? made(a);
  versions.set(a.id, kept);
  return kept;
}

const ROWS = [["store", "region", "week", "sales"], ["Harbor Street", "North", "48", "48200.50"], ["Old Mill", "South", "48", "39950.00"], ["Lake View", "North", "48", "51000.00"]];

/** What an asset without a text of its own holds, by its kind. */
const SAMPLES: Record<string, (name: string) => string> = {
  "text/html": (name) => `<!doctype html><html><body style="font-family:sans-serif;padding:2rem"><h1>${name}</h1><p>48 stores reported, 2 did not.</p></body></html>`,
  "text/jsx": (name) => `export default function Page() {\n  return <main style={{ padding: 32 }}><h1>${name}</h1><p>48 stores reported.</p></main>;\n}\n`,
  "text/markdown": (name) => `# ${name}\n\n48 stores reported, 2 did not.\n\n- Harbor Street: 48,200\n- Old Mill: 39,950\n`,
  "text/csv": () => ROWS.map((r) => r.join(",")).join("\n"),
  "application/json": () => JSON.stringify({ stores: 48, missing: 2 }, null, 2),
  "application/x-ndjson": () => ROWS.slice(1).map(([store, region, week, sales]) => JSON.stringify({ store, region, week, sales })).join("\n"),
  "image/svg+xml": () => `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 180"><rect width="320" height="180" fill="#f4f6f8"/><rect x="40" y="90" width="48" height="60" fill="#0b7285"/><rect x="120" y="50" width="48" height="100" fill="#0b7285"/><rect x="200" y="70" width="48" height="80" fill="#0b7285"/></svg>`,
};

export const textOfAsset = (a: Asset): string => mockContent[a.id] ?? SAMPLES[a.content_type]?.(a.name) ?? `48 stores reported. ${a.name}.`;

/** A number that a reader sees: in a page, one between two tags. */
const NUMBER = /\b\d{2,}\b/;
const NUMBER_IN_PAGE = /(?<=>[^<>{}]*)\b\d{2,}\b(?=[^<>{}]*<\/)/;

/** The text of an earlier version: what was saved here, or the text of now with a word of difference. */
export function textOfVersion(a: Asset, version: number): string {
  if (version === a.current_version) return textOfAsset(a);
  return texts.get(`${a.id} ${version}`) ?? textOfAsset(a).replace(a.content_type === "text/html" ? NUMBER_IN_PAGE : NUMBER, (n) => String(Number(n) - (a.current_version - version)));
}

/** Adds a version with this text, and makes it the current one. */
export function addVersion(a: Asset, text: string, { by, why = "" }: { by: string; why?: string }) {
  const all = versionsOfAsset(a);
  texts.set(`${a.id} ${a.current_version}`, textOfAsset(a));
  mockContent[a.id] = text;
  Object.assign(a, { current_version: a.current_version + 1, size_bytes: new Blob([text]).size, updated_at: ago(0) });
  versions.set(a.id, [{ ...all[0]!, id: `ver-${a.id}-${a.current_version}`, version: a.current_version, size_bytes: a.size_bytes, created_by: by, created_at: a.updated_at, change_summary: why }, ...all]);
}
