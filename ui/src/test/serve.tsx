import type { ReactElement } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render } from "@testing-library/react";
import { getResponse, type HttpHandler } from "msw";
import { vi } from "vitest";

import { useAddress } from "@/components/layout/address";

// A page's test answers every request from the handlers of the mock portal, so
// it is tested against the routes and shapes that are held to the API's own
// description.

export interface SentRequest {
  method: string;
  path: string;
  body: unknown;
}

/** A body is JSON, but for a text that is sent as it is, such as a schema. */
function readBody(body: unknown): unknown {
  if (typeof body !== "string") return undefined;
  try {
    return JSON.parse(body);
  } catch {
    return body;
  }
}

/** Request takes no file of the test page: one alone is sent as its bytes, and a form is what the handler reads. */
async function requestOf(url: URL, init?: RequestInit): Promise<Request> {
  const body = init?.body;
  if (body instanceof Blob) return new Request(url, { ...init, body: new Uint8Array(await body.arrayBuffer()) });
  if (!(body instanceof FormData)) return new Request(url, init);
  return Object.assign(new Request(url, { ...init, body: "" }), { formData: async () => body });
}

/** Answers fetch from the handlers, the first that fits, and records each request. */
export function serve(...handlers: HttpHandler[]): SentRequest[] {
  const sent: SentRequest[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      sent.push({ method: init?.method ?? "GET", path: url.pathname + url.search, body: readBody(init?.body) });
      const res = await getResponse(handlers, await requestOf(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}

/** `staleTime` as the portal has it (10 seconds, App.tsx) shows what a change forgets to read again. */
export function renderWithQuery(ui: ReactElement, staleTime = 0) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime } } });
  // As a wrapper, so a rerender keeps the client.
  return render(ui, { wrapper: ({ children }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider> });
}

interface At {
  currentPath: string;
  onNavigate: (path: string, opts?: { replace?: boolean }) => void;
}

/** Shows a page at an address of the portal, such as "/admin/changelog?q=email", and follows it as the portal does. */
export function renderAt(address: string, page: (at: At) => ReactElement, staleTime?: number) {
  window.history.replaceState({}, "", `/portal${address}`);
  function Shown() {
    const { currentPath, navigate } = useAddress();
    // The tests run without the portal's base path, which is then part of the first address.
    return page({ currentPath: currentPath.replace(/^\/portal(?=\/)/, ""), onNavigate: navigate });
  }
  return renderWithQuery(<Shown />, staleTime);
}
