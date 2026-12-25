import { useAuthStore } from "@/stores/auth";
import { buildLoginURL } from "@/lib/loginUrl";
import { asJson, authedFetch, readRefusal } from "@/api/authed";

const BASE_URL = "/api/v1/admin";

class ApiError extends Error {
  constructor(
    public status: number,
    public detail: string,
    // body is the parsed error response, for a caller that shows more of a
    // refusal than its sentence (a failed migration, #3180).
    public body?: unknown,
  ) {
    super(detail);
    this.name = "ApiError";
  }
}

// handleUnauthorized centralizes session-expiry recovery for admin API
// calls. The cookie-backed session is what gates /api/v1/admin/*, so a
// 401 from any admin endpoint means the browser session is gone (or
// never existed). Cookie-mode users are sent back through OIDC with a
// return_to that brings them right back to the page they were on so
// the action they were trying to take (e.g. starting a connection's
// upstream OAuth flow) doesn't get lost. API-key-mode users get the
// store flag flipped — their key is server-side invalid, the login
// form re-renders with "your session has expired" and they re-enter.
//
// A 401 that arrives within SIGN_IN_LOOP_WINDOW_MS of the last redirect
// came right after a sign-in that just completed, so the session is not
// what failed: the server refused the fresh session itself. Sending the
// browser back would sign it in again at once and repeat forever (#2337),
// so the call fails where it was made instead.
function handleUnauthorized(): void {
  const { authMethod } = useAuthStore.getState();
  if (authMethod === "cookie" && redirectedForSignInRecently()) {
    return;
  }
  useAuthStore.getState().expireSession();

  if (authMethod !== "cookie") {
    return;
  }

  markSignInRedirect();
  window.location.replace(buildLoginURL());
}

// SIGN_IN_REDIRECT_KEY holds when the last 401 sent the browser to sign in.
const SIGN_IN_REDIRECT_KEY = "mcp-portal-sign-in-redirect-at";
const SIGN_IN_LOOP_WINDOW_MS = 60_000;

function markSignInRedirect(): void {
  try {
    sessionStorage.setItem(SIGN_IN_REDIRECT_KEY, String(Date.now()));
  } catch {
    // Without storage the guard is off and a 401 redirects as before.
  }
}

function redirectedForSignInRecently(): boolean {
  try {
    const at = Number(sessionStorage.getItem(SIGN_IN_REDIRECT_KEY));
    return at > 0 && Date.now() - at < SIGN_IN_LOOP_WINDOW_MS;
  } catch {
    return false;
  }
}

// apiFetchAt is the shared authenticated JSON fetch: the session's credential,
// the recovery of a session that ended, and a refusal as an ApiError. The base
// is a parameter so that the other surfaces an administrator reads (such as the
// observability proxy under /api/v1/observability) go through it too.
async function apiFetchAt<T>(base: string, path: string, init?: RequestInit): Promise<T> {
  const res = await authedFetch(`${base}${path}`, asJson(init));
  if (!res.ok) {
    if (res.status === 401) handleUnauthorized();
    const { detail, body } = await readRefusal(res);
    throw new ApiError(res.status, detail, body);
  }
  // A deletion answers with nothing.
  if (res.status === 204) return undefined as T;
  return res.json() as Promise<T>;
}

function apiFetch<T>(path: string, init?: RequestInit): Promise<T> {
  return apiFetchAt<T>(BASE_URL, path, init);
}

async function apiFetchRaw(path: string, init?: RequestInit): Promise<Response> {
  const res = await authedFetch(`${BASE_URL}${path}`, init);
  if (res.status === 401) handleUnauthorized();
  return res;
}

export { apiFetch, apiFetchAt, apiFetchRaw, ApiError, BASE_URL };
