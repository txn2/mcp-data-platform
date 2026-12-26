import { describe, expect, it } from "vitest";

import type { RecipientsView } from "@/api/admin/hooks/settingSections";
import { chosenItems, fromIds, isNobody, overMost, placesOf, recipientsOf, toIds } from "./recipients";

const view: RecipientsView = {
  told: [], channels: 1, persona_options: [{ name: "admin", display_name: "Administrator", people: 2 }],
  unknown_personas: ["old-team"], empty_personas: [], unknown_channels: ["gone"], disabled_channels: ["old-chat"], disconnected_channels: [],
  left: ["Left@example.com"], no_account: ["list@example.com"],
};
const chosen = { people: ["Left@example.com", "list@example.com", "ann@example.com"], personas: ["admin", "old-team"], channels: ["ops", "gone", "old-chat"] };

describe("who an alert tells", () => {
  it("is one list of choices, and the same three lists when saved", () => {
    const ids = toIds(chosen);
    expect(ids.slice(0, 3)).toEqual(["persona:admin", "persona:old-team", "left@example.com"]);
    expect(fromIds(ids)).toEqual({ ...chosen, people: ["left@example.com", "list@example.com", "ann@example.com"] });
    expect(isNobody(recipientsOf(null))).toBe(true);
    expect(isNobody(recipientsOf({ channels: ["ops"] }))).toBe(false);
  });

  it("says what is wrong with each one that nobody hears through", () => {
    const places = placesOf(view, [{ name: "ops", kind: "slack", enabled: true }, { name: "old-chat", kind: "slack", enabled: false }] as Parameters<typeof placesOf>[1]);
    const items = new Map(chosenItems(chosen, view, places, { "ann@example.com": "Ann Lee" }).map((i) => [i.id, i]));
    expect(items.get("persona:admin")).toMatchObject({ name: "Administrator" });
    expect(items.get("persona:admin")?.trouble).toBeUndefined();
    expect(items.get("persona:old-team")?.trouble).toContain("was deleted");
    expect(items.get("channel:gone")?.trouble).toContain("was deleted");
    expect(items.get("channel:old-chat")?.trouble).toContain("is turned off");
    expect(items.get("left@example.com")?.trouble).toContain("has no access any more");
    expect(items.get("ann@example.com")).toMatchObject({ name: "Ann Lee", detail: "ann@example.com" });
  });

  it("stops at the most the server takes", () => {
    const many = (n: number, start = "") => Array.from({ length: n }, (_, i) => ({ id: `${start}p${i}@example.com` }));
    expect(overMost(many(50))).toBe("");
    expect(overMost(many(51))).toContain("Up to 50 people");
    expect(overMost(many(21, "persona:"))).toContain("Up to 20 personas");
    expect(overMost(many(11, "channel:"))).toContain("Up to 10 channels");
  });
});
