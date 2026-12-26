const RENAMED: Record<string, string> = { epic: "f.epic", assignee: "f.person", outcome: "f.outcome" };
const SPANS = ["closed", "archived"] as const;

function spanOf(q: URLSearchParams, span: string) {
  const ends = [`${span}_from`, `${span}_to`].map((key) => {
    const day = q.get(key) ?? "";
    q.delete(key);
    return day;
  });
  if (ends.some(Boolean)) q.append(`f.${span}`, ends.join(".."));
}

function sortOf(q: URLSearchParams) {
  const [sort, order] = [q.get("sort"), q.get("order")];
  if (sort && order) q.set("sort", `${order === "asc" ? "" : "-"}${sort.replace(/^-/, "")}`);
  q.delete("order");
}

/** An archive link from before, in the words of today: `?epic=` is `?f.epic=`, `?closed_from=` and `?closed_to=` are one span. */
export function archiveAddress(location: string): string {
  const [path = "", search = ""] = location.split("#")[0]!.split("?");
  const q = new URLSearchParams(search);
  for (const [old, now] of Object.entries(RENAMED)) {
    for (const v of q.getAll(old)) q.append(now, v === "none" ? "" : v);
    q.delete(old);
  }
  SPANS.forEach((span) => spanOf(q, span));
  sortOf(q);
  q.delete("offset");
  return `${path}?${q}`;
}
