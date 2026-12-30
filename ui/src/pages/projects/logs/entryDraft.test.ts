import { describe, expect, it } from "vitest";

import type { AttributeDefinition } from "@/api/portal/hooks/attributes";
import type { EntryValue, LogEntry } from "@/api/portal/hooks/logs";
import { backTo, draftOf, isUnseen, patchOf, valuesOf } from "./entryDraft";

// The values are written as the server answers them.
const value = (field: string, type: EntryValue["type"], v: EntryValue["value"], text = String(v)): EntryValue => ({ field, label: field, type, value: v, text });
const entry = (...values: EntryValue[]) => ({ values }) as LogEntry;
const field = (key: string, type: AttributeDefinition["type"]): AttributeDefinition => ({ id: key, key, label: key, type, visibility: "readers", ...(type === "choice" && { options: [{ key: "a", label: "First", aliases: [] }] }) });

const HELD = entry(
  value("hours", "duration", "1h 30m"), value("miles", "number", 35.5, "35.5 miles"), value("cost", "money", { amount: 185, currency: "USD" } as unknown as EntryValue["value"], "185.00 USD"),
  value("billed", "yes_no", false, "No"), value("kind", "choice", "a", "First"), value("photos", "link", "https://photos.example.com/a"), value("met", "person", "lee@example.com", "Lee Park"),
  value("mail", "email", "store@example.com"), value("call", "phone", "+1 555 0100"),
);
const FIELDS = HELD.values.map((v) => field(v.field, v.type));

describe("the values of an entry in its form", () => {
  it("are not sent again when nothing was typed, whatever their type", () => {
    expect(patchOf(FIELDS, draftOf(HELD), HELD)).toEqual({});
  });

  it("are sent in the form the server reads", () => {
    expect(valuesOf(FIELDS, draftOf(HELD))).toMatchObject({ hours: "1h 30m", cost: { amount: "185", currency: "USD" }, billed: false, kind: "a", photos: "https://photos.example.com/a", met: "lee@example.com", mail: "store@example.com", call: "+1 555 0100" });
  });

  it("are cleared where a field was emptied, and put back", () => {
    const { hours: _, ...rest } = draftOf(HELD);
    expect(patchOf(FIELDS, rest, HELD)).toEqual({ hours: null });
    const now = entry(...HELD.values.slice(1), value("extra", "text", "new"));
    expect(backTo(HELD, now)).toEqual({ hours: "1h 30m", extra: null });
  });

  it("leave a connection the reader does not see as it is", () => {
    const one = entry(value("source", "connection", null, "A connection"));
    expect(isUnseen(one, "source")).toBe(true);
    expect(isUnseen(HELD, "hours")).toBe(false);
    expect(patchOf([], draftOf(one), one)).toEqual({});
    expect(backTo(one, one)).toEqual({});
  });
});
