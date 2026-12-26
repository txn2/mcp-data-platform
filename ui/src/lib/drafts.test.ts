import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { useAuthStore } from "@/stores/auth";
import { dropDraft, keepDraft, readDraft } from "./drafts";
import { forgetDrafts } from "./forgetDrafts";

const as = (email: string) => useAuthStore.setState({ user: { user_id: email, email } as never });

beforeEach(() => {
  localStorage.clear();
  as("sarah.chen@example.com");
});
afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

it("keeps a text until it is saved", () => {
  keepDraft("page:1", { text: "a" });
  expect(readDraft("page:1")?.value).toEqual({ text: "a" });
  dropDraft("page:1");
  expect(readDraft("page:1")).toBeNull();
});

it("shows it to nobody else in the same browser, and forgets all of it on signing out", () => {
  keepDraft("page:1", "a");
  localStorage.setItem("mcp-portal-theme", "dark");
  as("lisa.chang@example.com");
  expect(readDraft("page:1")).toBeNull();
  forgetDrafts();
  as("sarah.chen@example.com");
  expect(readDraft("page:1")).toBeNull();
  expect(localStorage.getItem("mcp-portal-theme")).toBe("dark");
});

it("lets go of a text after a month, and of one that cannot be read", () => {
  keepDraft("page:1", "a");
  vi.useFakeTimers({ now: Date.now() + 31 * 86_400_000 });
  expect(readDraft("page:1")).toBeNull();
  keepDraft("page:1", "a");
  localStorage.setItem(localStorage.key(0)!, "{");
  expect(readDraft("page:1")).toBeNull();
});

it("keeps nothing for nobody", () => {
  useAuthStore.setState({ user: null });
  keepDraft("page:1", "a");
  expect(localStorage).toHaveLength(0);
});

it("goes on where the browser keeps nothing", () => {
  const no = () => {
    throw new Error("blocked");
  };
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(no);
  vi.spyOn(Storage.prototype, "removeItem").mockImplementation(no);
  expect(() => keepDraft("page:1", "a")).not.toThrow();
  expect(() => dropDraft("page:1")).not.toThrow();
});
