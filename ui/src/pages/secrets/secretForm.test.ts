import { describe, expect, it } from "vitest";
import {
  choices,
  EMPTY_FORM,
  fromSecret,
  placeholder,
  problems,
  toggled,
  missingValue,
  toInput,
} from "./secretForm";

const secret = {
  name: "portal_password",
  description: "Vendor portal",
  kind: "value" as const,
  waiting: false,
  allow_connections: ["grid"],
  allow_personas: [],
  created_by: "a@example.com",
  updated_by: "a@example.com",
  created_at: "2026-10-07T00:00:00Z",
  updated_at: "2026-10-07T00:00:00Z",
};

describe("secretForm", () => {
  it("refuses personas on a secret bot checks use (#2388)", () => {
    const form = { ...EMPTY_FORM, name: "ok", value: "hunter22", connections: ["bot_check"], personas: ["finance"] };
    expect(problems(form, true)).toEqual([expect.stringContaining("names no personas")]);
    expect(problems({ ...form, personas: [] }, true)).toEqual([]);
    expect(problems({ ...form, connections: ["script_token"] }, true)).toEqual([]);
  });

  it("refuses what the server refuses", () => {
    expect(problems(EMPTY_FORM, true)).toHaveLength(3);
    expect(
      problems(
        { ...EMPTY_FORM, name: "Bad", value: "abc", connections: ["g"] },
        true,
      ),
    ).toEqual([
      expect.stringContaining("lower case"),
      expect.stringContaining("at least 6"),
    ]);
    expect(
      problems(
        { ...EMPTY_FORM, name: "ok", value: "hunter22", connections: ["g"] },
        true,
      ),
    ).toEqual([]);
  });

  it("keeps the stored value on an edit with no value", () => {
    const form = fromSecret(secret);
    expect(form.value).toBe("");
    expect(problems(form, false)).toEqual([]);
    expect(toInput(form)).toEqual({
      description: "Vendor portal",
      kind: "value",
      allow_connections: ["grid"],
      allow_personas: [],
    });
    expect(toInput({ ...form, value: "rotated!" }).value).toBe("rotated!");
  });

  // #3199: created with no value, and given one later.
  it("creates a secret whose value is entered later, and asks for it on its page", () => {
    const later = { ...EMPTY_FORM, name: "ok", value: "typed before", later: true, connections: ["g"] };
    expect(problems(later, true)).toEqual([]);
    expect(problems({ ...later, connections: [] }, true)).toEqual([expect.stringContaining("at least one connection")]);
    expect(toInput(later)).toEqual({ description: "", kind: "value", waiting: true, allow_connections: ["g"], allow_personas: [] });

    const waiting = fromSecret({ ...secret, waiting: true });
    expect(toInput(waiting)).not.toHaveProperty("waiting");
    expect(missingValue(waiting)).toEqual(["Enter the value."]);
    expect(missingValue({ ...waiting, kind: "totp" })).toEqual(["Enter the seed."]);
    expect(missingValue({ ...waiting, value: "hunter22" })).toEqual([]);
    // With no value to replace, its kind changes on its own.
    expect(problems({ ...waiting, kind: "totp" }, false, undefined)).toEqual([]);
  });

  it("toggles and offers every name", () => {
    expect(toggled(["b"], "a")).toEqual(["a", "b"]);
    expect(toggled(["a", "b"], "a")).toEqual(["b"]);
    expect(choices(["grid"], ["gone", "grid"])).toEqual(["gone", "grid"]);
    expect(placeholder("pw")).toBe("{{secret:pw}}");
    expect(placeholder("mfa", "totp")).toBe("{{totp:mfa}}");
  });

  // #2389: the checklist reads in name order, not code-unit order.
  it("offers names case-insensitively with numbers in value order", () => {
    expect(choices(["crm-10", "Billing", "crm-2"], ["archive"])).toEqual(["archive", "Billing", "crm-2", "crm-10"]);
    expect(toggled(["crm-10", "Billing"], "crm-2")).toEqual(["Billing", "crm-2", "crm-10"]);
    expect(choices([], [])).toEqual([]);
  });

  // An authenticator seed (#2065) needs its seed to be created and is not
  // held to a value's length; changing kind needs the new kind's value.
  it("holds an authenticator seed to its own rules", () => {
    const seed = { ...EMPTY_FORM, name: "mfa", kind: "totp" as const, connections: ["g"] };
    expect(problems(seed, true)).toEqual(["A new authenticator seed needs its seed."]);
    expect(problems({ ...seed, value: "abc" }, true)).toEqual([]);
    expect(problems({ ...seed, value: "" }, false, "value")).toEqual(["Changing to an authenticator seed needs the seed."]);
    expect(problems({ ...seed, kind: "value" }, false, "totp")).toEqual(["Changing to a value needs the value."]);
    expect(problems({ ...seed }, false, "totp")).toEqual([]);
    expect(toInput({ ...seed, value: "otpauth://totp/x?secret=ABC" }).kind).toBe("totp");
  });
});
