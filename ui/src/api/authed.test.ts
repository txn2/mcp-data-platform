import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { asJson, authedFetch, readRefusal } from "./authed";
import { useAuthStore } from "@/stores/auth";

// authedFetch carries the session's credential. The Parquet viewer hands it a
// Headers instance holding a Range (#1833), which spreading into a plain object
// silently emptied.
describe("authedFetch", () => {
  const fetchMock = vi.fn((_url: string, _init?: RequestInit) => Promise.resolve(new Response("", { status: 206 })));

  beforeEach(() => {
    vi.stubGlobal("fetch", fetchMock);
    fetchMock.mockClear();
  });
  afterEach(() => vi.unstubAllGlobals());

  function sentHeaders(): Record<string, string> {
    const init = fetchMock.mock.calls[0]?.[1];
    return (init?.headers ?? {}) as Record<string, string>;
  }

  it("keeps the headers of a Headers instance and adds the API key", async () => {
    useAuthStore.setState({ authMethod: "apikey", apiKey: "k-1", csrfToken: "" });
    await authedFetch("/c", { headers: new Headers({ Range: "bytes=0-3" }) });
    expect(sentHeaders()).toEqual({ range: "bytes=0-3", "X-API-Key": "k-1" });
  });

  it("keeps the headers of a plain object, and sends no key for a cookie session", async () => {
    useAuthStore.setState({ authMethod: "cookie", apiKey: "", csrfToken: "t" });
    await authedFetch("/c", { headers: { Accept: "text/plain" } });
    expect(sentHeaders()).toEqual({ accept: "text/plain" });
    expect(fetchMock.mock.calls[0]?.[1]?.credentials).toBe("include");
  });
});

describe("a refusal", () => {
  const answer = (body: string, statusText = "") => new Response(body, { status: 502, statusText });

  it("says what the service wrote, where it writes it first", async () => {
    const body = JSON.stringify({ detail: "the long one", error: "the short one" });
    expect((await readRefusal(answer(body))).detail).toBe("the long one");
    expect(await readRefusal(answer(body), ["error", "detail"])).toEqual({ detail: "the short one", body: { detail: "the long one", error: "the short one" } });
  });

  it.each([["<html>502</html>", "", "Request failed with status 502"], ["null", "Bad Gateway", "Bad Gateway"], ['{"detail":{"a":1}}', "", "Request failed with status 502"]])("always says something for %s", async (body, statusText, says) => {
    expect((await readRefusal(answer(body, statusText))).detail).toBe(says);
  });
});

describe("a request with a body", () => {
  it("is JSON unless the caller names another type", () => {
    expect(new Headers(asJson({ method: "POST" }).headers).get("content-type")).toBe("application/json");
    expect(new Headers(asJson({ headers: { "content-type": "text/csv" } }).headers).get("content-type")).toBe("text/csv");
  });
});
