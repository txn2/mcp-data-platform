import { useAuthStore } from "@/stores/auth";
import { applyCsrfHeader } from "@/api/csrf";

const BASE_URL = "/api/v1/resources";

class ResourceApiError extends Error {
  constructor(
    public status: number,
    public detail: string,
    /** The whole refusal: a folder move answers its plan beside the reason (#3570). */
    public body: unknown = undefined,
  ) {
    super(detail);
    this.name = "ResourceApiError";
  }
}

async function resourceFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const { apiKey, authMethod } = useAuthStore.getState();
  const headers: Record<string, string> = {
    ...(init?.headers as Record<string, string>),
  };

  if (authMethod === "apikey" && apiKey) {
    headers["X-API-Key"] = apiKey;
  }

  if (init?.method && init.method !== "GET") {
    headers["Content-Type"] = headers["Content-Type"] ?? "application/json";
  }
  applyCsrfHeader(headers, init?.method);

  const res = await fetch(`${BASE_URL}${path}`, {
    ...init,
    headers,
    credentials: "include",
  });

  if (!res.ok) {
    if (res.status === 401) {
      useAuthStore.getState().expireSession();
    }
    const body = await res.json().catch(() => ({ error: res.statusText }));
    // The resources API answers {error}; the share routes beside it answer
    // Problem Details (#2258).
    throw new ResourceApiError(res.status, body.error || body.detail || res.statusText, body);
  }

  return res.json() as Promise<T>;
}

async function resourceFetchRaw(path: string, init?: RequestInit): Promise<Response> {
  const { apiKey, authMethod } = useAuthStore.getState();
  const headers: Record<string, string> = {
    ...(init?.headers as Record<string, string>),
  };
  if (authMethod === "apikey" && apiKey) {
    headers["X-API-Key"] = apiKey;
  }
  applyCsrfHeader(headers, init?.method);
  const res = await fetch(`${BASE_URL}${path}`, { ...init, headers, credentials: "include" });
  if (res.status === 401) {
    useAuthStore.getState().expireSession();
  }
  return res;
}

export { resourceFetch, resourceFetchRaw, ResourceApiError, BASE_URL };
