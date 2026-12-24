import type { PageChange, PageDiff, PagesComparison } from "@/api/portal/hooks/siteComparePages";

// What release 12 of the marketing site changed in the pages it serves: a
// footer that lost a word, a stylesheet, a logo, and a layout that was indented.

const PAGE = 25;

const footer = (path: string, line: number): PageChange => ({
  path,
  change: "different",
  excerpt: { from: [{ line, text: "<footer>Open daily, 9 to 5</footer>" }], to: [{ line, text: "    <footer>Open weekdays, 9 to 5</footer>" }] },
});

const ALL: PageChange[] = [
  footer("pricing/index.html", 88),
  { path: "css/site.css", change: "different", excerpt: { from: [], to: [{ line: 41, text: ".footer { padding: 2rem 0; }" }] } },
  { path: "images/hero.webp", change: "different", note: "Not a text file: compared by its content's digest." },
  { path: "images/logo-2026.svg", change: "added" },
  { path: "images/logo.svg", change: "removed" },
  ...Array.from({ length: 41 }, (_, i): PageChange => ({ path: `guides/guide-${String(i + 1).padStart(2, "0")}/index.html`, change: "whitespace" })),
];

/** comparedPages is one page of the groups asked for. */
export function comparedPages(changes: string[], offset: number): PagesComparison {
  const count = (change: string) => ALL.filter((p) => p.change === change).length;
  const matched = ALL.filter((p) => changes.length === 0 || changes.includes(p.change));
  const end = offset + PAGE;
  return {
    counts: { different: count("different"), added: count("added"), removed: count("removed"), whitespace: count("whitespace"), identical: 15 },
    pages: matched.slice(offset, end),
    total: matched.length,
    ...(end < matched.length ? { next_offset: end } : {}),
    redirects_added: [{ from: "/a", to: "/b", status: 301 }],
    redirects_removed: [],
  };
}

/** comparedPage is one path's whole change. */
export function comparedPage(path: string): PageDiff {
  const page = ALL.find((p) => p.path === path);
  if (page?.change === "whitespace") {
    return { path, change: "whitespace", truncated: false, diff: "--- marketing release 11\n+++ marketing release 12\n@@ -3 +3 @@\n-<main>\n+    <main>\n" };
  }
  return {
    path,
    change: page?.change ?? "identical",
    truncated: false,
    diff: "--- marketing release 11\n+++ marketing release 12\n@@ -86,4 +86,4 @@\n </main>\n---accent: #0a5;\n-<footer>Open daily, 9 to 5</footer>\n+    <footer>Open weekdays, 9 to 5</footer>\n </body>\n",
  };
}
