import { afterEach, expect, it, vi } from "vitest";

import type { OperationDetail } from "@/api/apis/operations";
import { callHere } from "@/api/apis/callHere";
import { mockPortalOps } from "@/mocks/data/portalOperations";
import { portalUse, withoutKeys } from "./portalUse";

const opNamed = (name: string) => ({ ...mockPortalOps.find((o) => o.name === name)!, id: name, spec: "", topics: [], shapes: {}, responses: [] }) as unknown as OperationDetail;

afterEach(() => vi.unstubAllGlobals());

it("writes the request for a key and for a token, without a value of either", () => {
  const [key, token] = portalUse.forms(opNamed("delete.portal.api-keys._name"), { path_params: { name: "it's" } });
  expect(key!.text).toContain("curl -sS -X DELETE");
  expect(key!.text).toContain("/api/v1/portal/api-keys/it");
  expect(key!.text).toContain('-H "X-API-Key: $MCP_API_KEY"');
  expect(token!.text).toContain('-H "Authorization: Bearer $TOKEN"');
});

it("needs no key for an address that a link opens", () => {
  const forms = portalUse.forms(opNamed("get.resources.downloads._token._filename"));
  expect(forms).toHaveLength(1);
  expect(forms[0]!.text).not.toMatch(/API-Key|Bearer/);
  expect(portalUse.forms(opNamed("get.portal.oauth.callback"))[0]!.note).toMatch(/Your program does not call this/);
});

it("sends a file with a form", () => {
  expect(portalUse.forms(opNamed("post.resources"))[0]!.text).toContain("-F 'file=@<file>'");
});

it("does not try an operation that takes only a link or a connection", () => {
  expect(portalUse.tryIt!(opNamed("get.portal.oauth.callback"))).toBeUndefined();
  expect(portalUse.tryIt!(opNamed("post.gateway._connection.invoke"))).toBeUndefined();
});

it("leaves a new key out of an answer that is shown", () => {
  const shown = withoutKeys({ outcome: "answered", status: 201, took_ms: 3, body: { name: "ci", key: "mdp_0123456789abcdefghijkl", more: [{ client_secret: "s3" }] } });
  expect(shown.body).toEqual({ name: "ci", key: "<key>", more: [{ client_secret: "<client_secret>" }] });
  expect(shown.hidden).toBe(true);
  expect(withoutKeys({ outcome: "answered", status: 200, took_ms: 3, body: { key: "color" } }).hidden).toBe(false);
});

it("sends the call from the page, and reads an error as an answer", async () => {
  const fetched = vi.fn().mockResolvedValue(new Response('{"detail":"no"}', { status: 404, headers: { "Content-Type": "application/problem+json" } }));
  vi.stubGlobal("fetch", fetched);
  const answer = await callHere(opNamed("get.portal.assets._id"), { path: "/portal/assets/7", query: { a: ["1", "2"] } });
  expect(fetched).toHaveBeenCalledWith("/api/v1/portal/assets/7?a=1&a=2", expect.objectContaining({ method: "GET", credentials: "include" }));
  expect(answer).toMatchObject({ outcome: "answered", status: 404, body: { detail: "no" } });
});

it("says what file came back, and does not read it", async () => {
  vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("%PDF", { headers: { "Content-Type": "application/pdf", "Content-Length": "4" } })));
  expect(await callHere(opNamed("get.portal.assets._id"), { path: "/x" })).toMatchObject({ file: "application/pdf", bytes: 4 });
});
