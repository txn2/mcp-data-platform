import { afterEach, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { basedOn, changedSince, refusedField, sayBulk, toastWithUndo } from "./changes";

afterEach(hushToast);

const NOUNS = ["automation", "automations"] as const;
const skip = (n: number, reason: string) => Array.from({ length: n }, (_, i) => ({ id: `${reason}${i}`, reason }));

it("sends the version a change began from", () => {
  expect(basedOn(7)).toEqual({ "If-Match": '"7"' });
  expect(basedOn(undefined)).toEqual({});
});

it("knows a refusal because somebody else saved first from any other", () => {
  expect(changedSince({ body: { type: "urn:mcp-data-platform:problem:changed-since", changed_by: "a@example.com" } })).toEqual({ by: "a@example.com", at: undefined });
  expect(changedSince({ body: { type: "about:blank" } })).toBeNull();
  expect(changedSince(new Error("x"))).toBeNull();
});

it("finds the field that was refused, however the server names it", () => {
  expect(refusedField({ body: { type: "urn:mcp-data-platform:problem:url" } })).toBe("url");
  expect(refusedField({ body: { type: "about:blank", field: "name" } })).toBe("name");
  expect(refusedField({ body: { type: "about:blank" } })).toBe("");
  expect(refusedField(null)).toBe("");
});

it("says what became of many items", () => {
  expect(sayBulk({ action: "pause", requested: 2, applied: ["a", "b"], skipped: [] }, NOUNS, "paused")).toBe("2 automations paused.");
  expect(sayBulk({ action: "pause", requested: 3, applied: ["a"], skipped: skip(2, "it is running.") }, NOUNS, "paused")).toBe("1 automation paused. 2 were not: it is running.");
  expect(sayBulk({ action: "pause", requested: 2, applied: [], skipped: [...skip(1, "x"), ...skip(1, "y")] }, NOUNS, "paused")).toBe("None paused, for 2 different reasons.");
});

it("offers Undo only where there is one, and says what became of it", async () => {
  const shown = () => useToastState.getState().shown;
  const after = vi.fn();
  toastWithUndo("Saved", undefined, after);
  expect(shown()).toMatchObject({ text: "Saved", undo: undefined });
  toastWithUndo("Saved", () => Promise.reject(new Error("somebody else saved")), after);
  shown()!.undo!();
  await vi.waitFor(() => expect(shown()?.text).toBe("The change could not be undone: somebody else saved"));
  await vi.waitFor(() => expect(after).toHaveBeenCalledTimes(1));
  expect(shown()?.undo).toBeUndefined();
});

it("says how many Undo left as they are, and keeps Undo for those and for somebody who may not do it now", async () => {
  const shown = () => useToastState.getState().shown;
  const answers = [
    () => Promise.reject(Object.assign(new Error("Only an administrator can do this."), { status: 403 })),
    () => Promise.resolve({ status: "ok", not_restored: 2, again: true }),
    () => Promise.resolve({ status: "ok", not_restored: 1 }),
  ];
  toastWithUndo("Saved", () => answers.shift()!(), vi.fn());
  shown()!.undo!();
  await vi.waitFor(() => expect(shown()?.text).toBe("The change could not be undone: Only an administrator can do this."));
  shown()!.undo!();
  await vi.waitFor(() => expect(shown()?.text).toBe("Undone, but 2 were not restored"));
  shown()!.undo!();
  await vi.waitFor(() => expect(shown()?.text).toBe("Undone, but 1 was not restored"));
  expect(shown()?.undo).toBeUndefined();
});
