import { useAuthStore } from "@/stores/auth";
import { asJson, authedFetch, readRefusal } from "@/api/authed";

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
  const sends = init?.method !== undefined && init.method !== "GET";
  const res = await authedFetch(`${BASE_URL}${path}`, sends ? asJson(init) : init);
  if (!res.ok) {
    if (res.status === 401) useAuthStore.getState().expireSession();
    // The resources API answers {error}; the share routes beside it answer
    // Problem Details (#2258).
    const { detail, body } = await readRefusal(res, ["error", "detail"]);
    throw new ResourceApiError(res.status, detail, body);
  }
  return res.json() as Promise<T>;
}

async function resourceFetchRaw(path: string, init?: RequestInit): Promise<Response> {
  const res = await authedFetch(`${BASE_URL}${path}`, init);
  if (res.status === 401) useAuthStore.getState().expireSession();
  return res;
}

export { resourceFetch, resourceFetchRaw, ResourceApiError, BASE_URL };
