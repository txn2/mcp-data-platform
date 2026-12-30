import { afterEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw";

import { serve } from "@/test/serve";
import { nameOfPath, portalPath } from "./addressName";

afterEach(() => vi.unstubAllGlobals());

const HERE = `${window.location.origin}${import.meta.env.BASE_URL.replace(/\/+$/, "")}`;

describe("portalPath", () => {
  it("is the path of an address of the portal, and nothing for any other text", () => {
    expect(portalPath(` ${HERE}/assets/a1 `)).toBe("/assets/a1");
    for (const other of ["", "assets/a1", "https://elsewhere.example.com/portal/assets/a1", `see ${HERE}/assets/a1`]) expect(portalPath(other)).toBe("");
  });
});

describe("nameOfPath", () => {
  const refs = (label: string, more: object = {}) => http.post("*/api/v1/portal/knowledge-pages/refs/resolve", async ({ request }) => {
    const { urns } = (await request.json()) as { urns: string[] };
    return HttpResponse.json({ refs: [{ urn: urns[0], exists: true, accessible: true, label: `${label} ${urns[0]}`, ...more }] });
  });

  it.each([
    ["/assets/a1", "asset:a1"], ["/collections/c1", "collection:c1"], ["/prompts/p1", "prompt:p1"], ["/resources/r1", "resource:r1"],
    ["/knowledge/pages/k1", "knowledge_page:k1"], ["/projects/x/knowledge/k%201", "knowledge_page:k 1"], ["/automations/s1", "script:s1"],
  ])("asks for the name of %s", async (path, ref) => {
    serve(refs("Named"));
    expect(await nameOfPath(path)).toContain(ref);
  });

  it("gives no name of what the reader cannot open", async () => {
    serve(refs("Secret", { accessible: false }));
    expect(await nameOfPath("/assets/a1")).toBe("");
  });

  it("names a project, a work item and an epic", async () => {
    serve(
      http.get("*/api/v1/portal/projects/web/work/WEB-1", () => HttpResponse.json({ work_item: { title: "Hang the sign" } })),
      http.get("*/api/v1/portal/projects/web/work/WEB-2", () => HttpResponse.json({ epic: { title: "Launch" } })),
      http.get("*/api/v1/portal/projects/web/work/WEB-3", () => HttpResponse.json({})),
      http.get("*/api/v1/portal/projects/web", () => HttpResponse.json({ name: "Website" })),
    );
    expect(await nameOfPath("/projects/web")).toBe("Website");
    expect(await nameOfPath("/projects/web/work/WEB-1")).toBe("WEB-1 Hang the sign");
    expect(await nameOfPath("/projects/web/work/WEB-2")).toBe("WEB-2 Launch");
    expect(await nameOfPath("/projects/web/work/WEB-3")).toBe("");
  });

  it("asks nothing for a page that has no name of its own", async () => {
    const sent = serve();
    expect(await nameOfPath("/inbox")).toBe("");
    expect(sent).toEqual([]);
  });
});
