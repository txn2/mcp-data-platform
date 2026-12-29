/**
 * Forms embedded in an HTML or JSX asset (#2177, #2331).
 *
 * An asset embeds a form by declaring mcp:form:<endpoint>, which the platform
 * serves rewritten to the form's page, /forms/<endpoint>, carrying the embed
 * marker (form_embed) that lets the asset frame it, framed where the asset
 * puts it. Only an address carrying the marker is the platform's: a link to
 * another site's /forms/ path is left as written. The page fetches the form's
 * spec from its endpoint and hands it the query string it was opened with, so
 * a shared link carrying a token or an id (?t=...) reaches form_spec(req) as
 * req["query"]. The asset's own frame is opened from srcdoc and has no query
 * string of its own, so the viewer copies the query of the page the asset is
 * opened at onto each form page's address before framing the document, along
 * with the portal's theme, and points the address at the origin the reader
 * browses.
 *
 * The parameters the form page keeps for itself (the viewer token and embed
 * marker the platform signs, the theme) are never taken from the page's query.
 */

/** The query parameters a form's page reads for itself, never the form's. */
export const FORM_OWN_PARAMS = ["form_viewer", "form_theme", "form_embed"] as const;

/** The path a form's page is served under (epform.PagePrefix). */
const FORM_PAGES = "/forms/";

/** A form page's path and its query. */
const FORM_PAGE = /\/forms\/[a-z0-9][a-z0-9_-]*(\?[^\s"'`<>()]*)?/g;

/** What no address holds as it is written in a document. */
const ENDS_ADDRESS = /[\s"'`<>()]/;

/**
 * Where the address that has its path at `path` starts: at its scheme, or at the
 * path when it has none. It is looked for backwards from the path. A pattern
 * that starts at every scheme reads to the end of the text for each, which in
 * megabytes of data full of addresses takes minutes (#3704).
 */
function addressStart(content: string, path: number, from: number): number {
  let start = path;
  while (start > from && !ENDS_ADDRESS.test(content[start - 1]!)) start -= 1;
  const scheme = [...content.slice(start, path).matchAll(/https?:\/\/(?=[^/])/g)].pop();
  return scheme ? start + scheme.index : path;
}

/** Whether a page address's query carries the platform's embed marker. */
function marked(query: string | undefined): boolean {
  return query !== undefined && /[?&](?:amp;)?form_embed=/.test(query);
}

/**
 * The query to pass on: the page's, without the parameters a form page keeps
 * for itself, and the portal's theme.
 */
export function formQuery(search: string, theme: "light" | "dark" | null): string {
  const params = new URLSearchParams(search);
  for (const own of FORM_OWN_PARAMS) params.delete(own);
  if (theme) params.set("form_theme", theme);
  return params.toString();
}

/**
 * content with every form page address it names pointed at origin and given
 * query. The platform writes the address against portal.public_base_url,
 * which is not always the origin the reader browses (a proxy, a relocated
 * port), and both asset frames frame only the reader's own origin: the
 * srcdoc frame through the viewer's frame-src 'self', the JSX frame through
 * formSource. In markup the separator is written &amp;, which an attribute
 * reads as &; in JSX source it is written as itself.
 */
export function passQueryToForms(content: string, query: string, markup: boolean, origin = ""): string {
  if (!content.includes(FORM_PAGES)) return content;
  const sep = markup ? "&amp;" : "&";
  const added = markup ? query.replace(/&/g, "&amp;") : query;
  const parts: string[] = [];
  let done = 0;
  for (const found of content.matchAll(FORM_PAGE)) {
    const existing = found[1];
    if (!marked(existing)) continue;
    const path = found[0].slice(0, found[0].length - existing!.length);
    const start = addressStart(content, found.index, done);
    const page = (origin || content.slice(start, found.index)) + path;
    parts.push(content.slice(done, start), page, existing!, added && sep + added);
    done = found.index + found[0].length;
  }
  return parts.join("") + content.slice(done);
}

/** The portal's current theme, read off the document root. */
export function portalTheme(): "light" | "dark" | null {
  if (typeof document === "undefined") return null;
  return document.documentElement.classList.contains("dark") ? "dark" : "light";
}

/**
 * content as an asset frame is handed it: each embedded form page on the
 * reader's own origin, given the query of the page the asset is opened at.
 */
export function withFormQuery(content: string, markup: boolean): string {
  if (typeof window === "undefined") return content;
  return passQueryToForms(content, formQuery(window.location.search, portalTheme()), markup, window.location.origin);
}
