import type { PathAnswer, PathCheck } from "@/api/portal/hooks/sitePaths";

// What the Check addresses dialog says about each answer (#3150).

/** How many paths that are not pages the dialog lists; the CSV has every path. */
export const LISTED = 50;

/** The counts the dialog shows, in order, with their words. */
const COUNT_WORDS: [string, string][] = [
  ["page", "served as a page"],
  ["file", "served as another file"],
  ["redirect", "redirected"],
  ["not_found", "not found"],
  ["endpoint", "application endpoints"],
  ["offline", "offline"],
  ["unreadable", "could not be read"],
  ["invalid", "not a path"],
];

/** The counts to show: page, redirect and not found always, the rest when any. */
export function countLines(
  check: PathCheck,
): { result: string; text: string }[] {
  const always = new Set(["page", "redirect", "not_found"]);
  return COUNT_WORDS.filter(
    ([r]) => always.has(r) || (check.counts[r] ?? 0) > 0,
  ).map(([r, words]) => ({
    result: r,
    text: `${(check.counts[r] ?? 0).toLocaleString()} ${words}`,
  }));
}

/** What a request for the path gets, in a few words, and a second line when there is more to say. */
export function answerWords(a: PathAnswer): { head: string; detail?: string } {
  switch (a.result) {
    case "redirect":
      return {
        head: [`Redirect`, a.status, "→", a.target]
          .filter((v) => v !== undefined && v !== "")
          .join(" "),
      };
    case "not_found":
      return {
        head: "Not found",
        detail: a.from
          ? "Served the site's not-found page (404)."
          : "A plain not found (404).",
      };
    case "file":
      return { head: "Another file", detail: a.content_type };
    case "endpoint":
      return { head: "An application endpoint" };
    case "offline":
      return { head: "Offline (503)" };
    case "unreadable":
      return {
        head: "Could not be read",
        detail: "A mounted folder did not answer; check again later.",
      };
    case "invalid":
      return { head: "Not a path" };
    default:
      return { head: "Page" };
  }
}

function csvCell(v: string | number | undefined): string {
  const s = v === undefined ? "" : String(v);
  return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
}

/** Every path checked, in the order given, with what it gets: the not-pages from the answer, the rest pages. */
export function checkCSV(paths: string[], check: PathCheck): string {
  const byPath = new Map(check.not_pages.map((a) => [a.path, a]));
  const rows = paths.map((p) => {
    const a = byPath.get(p) ?? { path: p, result: "page", status: 200 };
    return [a.path, a.result, a.status, a.target].map(csvCell).join(",");
  });
  return ["path,result,status,target", ...rows].join("\n") + "\n";
}
