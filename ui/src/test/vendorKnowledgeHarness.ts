import { vi } from "vitest";
import { getResponse } from "msw";
import { apiKnowledgeHandlers } from "@/mocks/handlers/apiKnowledge";
import type { SentRequest } from "./applicationHarness";

// The vendor knowledge tests (#2880) answer every request from the MSW
// handlers the dev mock server and the screenshots use, so a component is
// tested against the routes and shapes the mocks hold to the API's swagger.

/** serveVendorKnowledge routes fetch to the vendor knowledge handlers and records each request. */
export function serveVendorKnowledge(): SentRequest[] {
  const sent: SentRequest[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const body = typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined;
      sent.push({ method: init?.method ?? "GET", path: url.pathname, body });
      const res = await getResponse(apiKnowledgeHandlers, new Request(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}
