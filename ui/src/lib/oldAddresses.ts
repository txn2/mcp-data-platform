// Addresses that APIs, prompts, tables and the API reference had before, each
// with the page that shows the same thing now. A bookmark and a link in a mail
// keep working.

/** The catalog that an address of the list named (`?catalog=shop-3`) has a page of its own. */
export function catalogRedirect(path: string): string | null {
  const { pathname, searchParams: q } = new URL(path, "http://portal");
  const id = q.get("catalog");
  return pathname === "/admin/api-catalogs" && id ? `${pathname}/${encodeURIComponent(id)}` : null;
}

const REFERENCE = "/admin/api-reference/";
/** The parts of the introduction, which stand under "How to start" now. */
const INTRODUCTION = /^(section|introduction|getting-started|authentication|calling-a-connection|conventions|the-mcp-surface)/;

/** `gateway/paths/~1gateway~1{connection}~1invoke/post`, as the reader before wrote an operation. */
function operationNamed(rest: string): string | null {
  const [, path = "", method] = /^[^/]*\/paths\/([^/]+)\/(\w+)$/.exec(rest) ?? [];
  return method ? `${method}${path.split("~1").join(".").split("~0").join("~").replace(/\{([^}]+)\}/g, "_$1")}` : null;
}

/** A topic, an operation or a part of the introduction in the API reference as it was. */
export function referenceRedirect(path: string): string | null {
  const [, route = ""] = /^([^?#]*)/.exec(path) ?? [];
  if (!route.startsWith(REFERENCE)) return null;
  const rest = decodeURIComponent(route.slice(REFERENCE.length));
  if (rest === "" || /^(get|put|post|patch|delete|head|options)\./.test(rest)) return null;
  if (INTRODUCTION.test(rest)) return "/admin/api-reference?start=";
  const name = operationNamed(rest);
  if (name) return `${REFERENCE}${encodeURIComponent(name)}`;
  const topic = (rest.split("/")[0] ?? "").split("-").join(" ");
  return `/admin/api-reference?q=${encodeURIComponent(topic)}`;
}

/** The prompts of a project, as pages of projects linked to them. */
export function promptRedirect(path: string): string | null {
  const { pathname, searchParams: q, hash } = new URL(path, "http://portal");
  const project = q.get("project");
  if (pathname !== "/prompts" || !project) return null;
  q.delete("project");
  q.set("f.project", project);
  return `${pathname}?${q}${hash}`;
}

/**
 * My work was a page of its own, and then a tab of the Inbox (#3261, #3639).
 * What a link to it was narrowed to goes along in the words of the page Work
 * (#3709), where "late" meant due today too.
 */
export function myWorkRedirect(path: string): string | null {
  const { pathname, searchParams, hash } = new URL(path, "http://portal");
  const was = /^\/my-work\/*$/.test(pathname) || (pathname === "/feedback" && hash === "#work");
  if (!was) return null;
  const now = myWorkQuery(searchParams);
  return `/work${now.size ? `?${now}` : ""}#my-work`;
}

function myWorkQuery(q: URLSearchParams): URLSearchParams {
  const now = new URLSearchParams();
  if (q.get("q")) now.set("q", q.get("q")!);
  if (q.has("late")) for (const due of ["late", "today"]) now.append("f.due", due);
  if (q.has("blocked")) now.set("f.state", "blocked");
  for (const project of q.getAll("project").filter(Boolean)) now.append("f.project", project);
  if (["state", "project"].includes(q.get("group") ?? "")) now.set("group", q.get("group")!);
  return now;
}
