import { useAuthStore } from "@/stores/auth";
import { asJson, authedFetch, readRefusal } from "@/api/authed";

const BASE_URL = "/api/v1/portal";

class ApiError extends Error {
  constructor(
    public status: number,
    public detail: string,
    // body is the parsed error response, so callers can read structured payloads
    // (e.g. the knowledge-page dedup 409's candidates list). Undefined when the
    // response had no JSON body.
    public body?: unknown,
  ) {
    super(detail);
    this.name = "ApiError";
  }
}

async function apiFetch<T>(path: string, init?: RequestInit): Promise<T> {
  // A GET has no body to name the type of.
  const res = await authedFetch(`${BASE_URL}${path}`, init?.method === "GET" ? init : asJson(init));
  if (!res.ok) {
    if (res.status === 401) useAuthStore.getState().expireSession();
    // The portal surface speaks RFC 9457 (detail); the prompt version and
    // collection routes (pkg/prompt/versionhttp) return {"error": msg} like
    // the admin API, so both are read.
    const { detail, body } = await readRefusal(res);
    throw new ApiError(res.status, detail, body);
  }
  // A deletion answers with nothing.
  if (res.status === 204) return undefined as T;
  return res.json() as Promise<T>;
}

/**
 * The headers a raw read of the portal's own routes carries: the API key, for
 * a reader signed in with one. A cookie session needs none.
 */
export function authHeaders(): Record<string, string> {
  const { apiKey, authMethod } = useAuthStore.getState();
  return authMethod === "apikey" && apiKey ? { "X-API-Key": apiKey } : {};
}

async function apiFetchRaw(path: string, init?: RequestInit): Promise<Response> {
  const res = await authedFetch(`${BASE_URL}${path}`, init);
  if (res.status === 401) useAuthStore.getState().expireSession();
  return res;
}

export { apiFetch, apiFetchRaw, ApiError, BASE_URL };
