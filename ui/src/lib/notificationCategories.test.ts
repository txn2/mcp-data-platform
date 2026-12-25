import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { describe, expect, it } from "vitest";
import { NOTIFICATION_CATEGORIES, categoryLabel } from "./notificationCategories";

// The Go constants every notification is queued under: a category added there
// with no label here would reach the Inbox as its raw key (#2876).
function goCategories(): string[] {
  const src = readFileSync(resolve(__dirname, "../../../pkg/notification/notification.go"), "utf8");
  return [...src.matchAll(/^\s*Category[A-Za-z]+\s*=\s*"([a-z_]+)"/gm)].map((m) => m[1] ?? "");
}

describe("notification categories", () => {
  it("labels every category the platform queues under, and nothing else", () => {
    const go = goCategories();
    expect(go.length).toBeGreaterThan(5);
    expect(NOTIFICATION_CATEGORIES.map((c) => c.value).sort()).toEqual([...go].sort());
  });

  it("names an approval as an approval, and an unknown key as itself", () => {
    expect(categoryLabel("approval")).toBe("Approvals");
    expect(categoryLabel("something_new")).toBe("something_new");
  });
});
