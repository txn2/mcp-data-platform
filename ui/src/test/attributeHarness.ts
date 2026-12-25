import { vi } from "vitest";
import { getResponse, type HttpHandler } from "msw";
import { attributeHandlers } from "@/mocks/handlers/attributes";
import { attributeWorkHandlers } from "@/mocks/handlers/attributeWork";
import { peopleHandlers } from "@/mocks/handlers/people";
import { projectHandlers } from "@/mocks/handlers/projects";
import { projectSecretHandlers } from "@/mocks/handlers/projectSecrets";
import { userHandlers } from "@/mocks/handlers/users";
import type { SentRequest } from "./applicationHarness";

/**
 * serveAttributes answers every request from the attribute and project mocks
 * the dev server uses, first from any of before, and records each one (#3156).
 */
export function serveAttributes(...before: HttpHandler[]): SentRequest[] {
  const handlers = [...before, ...attributeHandlers, ...attributeWorkHandlers, ...projectSecretHandlers, ...projectHandlers, ...peopleHandlers, ...userHandlers];
  const sent: SentRequest[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(async (input: string, init?: RequestInit) => {
      const url = new URL(input, window.location.origin);
      const body = typeof init?.body === "string" ? (JSON.parse(init.body) as unknown) : undefined;
      sent.push({ method: init?.method ?? "GET", path: url.pathname + url.search, body });
      const res = await getResponse(handlers, new Request(url, init));
      return res ?? new Response(JSON.stringify({ detail: "no handler" }), { status: 404 });
    }),
  );
  return sent;
}

/** lastSent is the most recent request sent with method to a path holding part. */
export function lastSent(sent: SentRequest[], method: string, part = ""): SentRequest | undefined {
  return [...sent].reverse().find((r) => r.method === method && r.path.includes(part));
}
