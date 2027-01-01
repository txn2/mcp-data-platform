import { useAuthStore } from "@/stores/auth";
import { applyCsrfHeader } from "@/api/csrf";
import { withSession } from "@/lib/desktopApp";

/**
 * fetch carrying whatever this session authenticates with.
 *
 * A cookie session needs only `credentials: "include"`; an API-key session --
 * which is how the dev portal and every API-key deployment sign in -- needs the
 * `X-API-Key` header, and a request that omits it is answered 401. That is the
 * whole reason an `<img src>` pointed straight at an authenticated route does
 * not work (see AuthImg), and the same reason a bare `fetch` against one does
 * not either.
 *
 * It takes a whole path rather than a fragment because the surfaces that use it
 * live under different API roots, and a helper that prefixed one root would
 * send half its traffic to the wrong place -- which is how every resource
 * thumbnail capture came to PUT at /api/v1/portal/resources/... and 404 (#1554).
 *
 * In Plexara Desktop a request whose cookie had ended is sent again with a new
 * one (#3720).
 */
export function authedFetch(url: string, init?: RequestInit): Promise<Response> {
  const { apiKey, authMethod } = useAuthStore.getState();
  // Read through Headers so a caller's headers survive whichever form they
  // came in: spreading a Headers instance yields nothing, which dropped the
  // Range a byte-range reader sets (#1833).
  const headers: Record<string, string> = Object.fromEntries(new Headers(init?.headers).entries());
  if (authMethod === "apikey" && apiKey) {
    headers["X-API-Key"] = apiKey;
  }
  applyCsrfHeader(headers, init?.method);
  return withSession(() => fetch(url, { ...init, headers, credentials: "include" }));
}

/** The request with a body of JSON, unless the caller says what else it is. */
export function asJson(init?: RequestInit): RequestInit {
  const headers = new Headers(init?.headers);
  if (!headers.has("Content-Type")) headers.set("Content-Type", "application/json");
  return { ...init, headers };
}

type Member = "detail" | "error" | "message";

/**
 * What a refusal says and its whole body. The services write the sentence in
 * different members, and `order` is where this one is looked for first.
 *
 * res.statusText is always "" over HTTP/2, so it cannot be the last resort: a
 * proxy's HTML 502 would leave an error with no words in it.
 */
export async function readRefusal(res: Response, order: Member[] = ["detail", "error", "message"]): Promise<{ detail: string; body: unknown }> {
  const body = (await res.json().catch(() => ({}))) as Partial<Record<Member, unknown>> | null;
  const said = order.map((member) => body?.[member]).find((text): text is string => typeof text === "string" && text !== "");
  return { detail: said ?? (res.statusText || `Request failed with status ${res.status}`), body };
}
