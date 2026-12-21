import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import type { CallRecord, FileSent } from "@/api/admin/types";
import { mockAuditEvents } from "@/mocks/data/audit";
import { mockCallRecords } from "@/mocks/data/calls";

// The files a reader of the call can open, by id.
vi.mock("@/api/resources/hooks", () => ({
  useResource: (id: string) => ({ data: id === "8c1f0b7e" ? { id, filename: "contract-2026.pdf" } : undefined }),
}));
vi.mock("@/api/portal/hooks", () => ({
  useAsset: (id: string) => ({ data: id === "ast-9" ? { id, name: "Totals by region" } : undefined }),
}));

import { CallDetailView } from "./CallDetailView";
import { requestText, shortRef } from "./requestText";

afterEach(cleanup);

const digest = "9f2c41d07b6e4a1f8c3d5e2b7a9046f1c8d2e5b3a7f60914d8c2b1a5e3f7e07b";

function sent(over: Partial<FileSent> = {}): FileSent {
  return { part: "document", reference: "mcp:resource:8c1f0b7e", version: 3, size_bytes: 6396314, sha256: digest, ...over };
}

function call(files: FileSent[], over: Partial<CallRecord> = {}): CallRecord {
  return {
    ...mockCallRecords[0]!,
    kind: "api", tool_name: "api_invoke_endpoint", method: "POST", path: "/envelopes", files_sent: files, ...over,
  };
}

const table = () => within(within(screen.getByTestId("files-sent")).getByRole("table"));

describe("the files a call sent", () => {
  it("names each part's file, version, size and digest, and opens the file", () => {
    const onNavigate = vi.fn();
    render(<CallDetailView record={call([sent(), sent({ part: "totals", reference: "mcp:asset:ast-9", version: 1, size_bytes: 512 })])} onNavigate={onNavigate} />);
    const rows = table().getAllByRole("row").map((r) => [...r.children].map((c) => c.textContent));
    expect(rows).toEqual([
      ["Part", "File", "Version", "Size", "SHA-256"],
      ["document", "contract-2026.pdf", "v3", "6.1 MB", "9f2c41…e07b"],
      ["totals", "Totals by region", "v1", "512 B", "9f2c41…e07b"],
    ]);
    fireEvent.click(table().getByRole("button", { name: "contract-2026.pdf" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/resources/8c1f0b7e");
    fireEvent.click(table().getByRole("button", { name: "Totals by region" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/assets/ast-9");
  });

  it("gives a reader who cannot open the file its reference", () => {
    render(<CallDetailView record={call([sent({ part: undefined, reference: "mcp:resource:4d7a9e10-aaaa" })])} />);
    expect(table().queryByRole("button")).toBeNull();
    expect(table().getByText("mcp:resource:4d7a…")).toHaveAttribute("title", "mcp:resource:4d7a9e10-aaaa");
    expect(table().getByText("whole body")).toBeTruthy();
  });

  it("stacks a file's facts on a phone", () => {
    render(<CallDetailView record={call([sent()])} />);
    const list = within(screen.getByTestId("files-sent")).getByRole("list");
    expect(list).toHaveTextContent("contract-2026.pdf v3");
    expect(list).toHaveTextContent("document · 6.1 MB · SHA-256 9f2c41…e07b");
  });

  it("is not on a call that sent none", () => {
    render(<CallDetailView record={call([], { files_sent: undefined })} />);
    expect(screen.queryByTestId("files-sent")).toBeNull();
  });
});

describe("the request of a call that sent files", () => {
  const body = { subject: "Contract for 2026", signer: "lee@example.com", document: { content_ref: "mcp:resource:8c1f0b7e-2f4a" } };
  const form = call([sent({ reference: "mcp:resource:8c1f0b7e-2f4a" })]);
  const lines = ["POST /envelopes", "multipart/form-data", "subject: Contract for 2026", "signer: lee@example.com", "document: mcp:resource:8c1f… version 3"];

  it.each([["an object", body], ["a string of JSON", JSON.stringify(body)]])("shows a form sent as %s", (_, sentBody) => {
    expect(requestText(form, { body: sentBody })).toBe(lines.join("\n"));
  });

  it("names the file alone once the call's arguments are no longer kept", () => {
    expect(requestText(form)).toBe([lines[0], lines[1], lines[4]].join("\n"));
    expect(requestText(form, { body: "[REDACTED]" })).toBe([lines[0], lines[1], lines[4]].join("\n"));
  });

  it("shows typed parts, lists and nested values as what they are", () => {
    const text = requestText(form, { body: { tag: ["a", "b"], notes: { filename: "n.txt", content: "secret notes" }, meta: { kind: 1 }, count: 2 } });
    expect(text.split("\n").slice(2, -1)).toEqual(["tag: a", "tag: b", "notes: n.txt", 'meta: {"kind":1}', "count: 2"]);
  });

  it("shows a file that was the whole body", () => {
    const whole = call([sent({ part: undefined, reference: "mcp:resource:8c1f0b7e-2f4a" })], { method: "PUT", path: "/files/contract-2026.pdf" });
    expect(requestText(whole)).toBe("PUT /files/contract-2026.pdf\nbody_ref: mcp:resource:8c1f… version 3");
  });

  it("is the request line of any other call", () => {
    expect(requestText(call([], { files_sent: undefined }))).toBe("POST /envelopes");
    expect(shortRef("mcp:asset:ast-9")).toBe("mcp:asset:ast-9");
  });
});

it("has a mock call of each kind", () => {
  const files = mockCallRecords.filter((r) => r.files_sent);
  expect(files.map((r) => r.files_sent![0]!.part)).toEqual(expect.arrayContaining(["document", undefined]));
  expect(files.every((r) => mockAuditEvents.some((e) => e.id === r.event_id))).toBe(true);
});
