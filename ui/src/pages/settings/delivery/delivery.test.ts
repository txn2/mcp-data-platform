import { describe, expect, it } from "vitest";

import { ApiError } from "@/api/admin/client";
import type { Channel } from "@/api/admin/hooks/channels";
import { formOf, inputOf, nameProblem, readGoTime, sayGoesTo, sayNotDelivered, standingOf, tidyName } from "./channel";
import { MAIL_PLAN, hostProblem, portProblem, readHost, sayMailFailure } from "./mail";

describe("the mail server", () => {
  const was = MAIL_PLAN.read({ enabled: true, host: "smtp.example.com", port: 587, tls_mode: "starttls", password_set: true });

  it("keeps the stored password unless a new one is typed, and never says it", () => {
    expect(was).toMatchObject({ password: null, stored: true });
    expect(MAIL_PLAN.write(was, was)).toMatchObject({ password: "" });
    expect(MAIL_PLAN.write({ ...was, password: "typed" }, was)).toMatchObject({ password: "typed" });
    expect(MAIL_PLAN.write(was, was)).not.toHaveProperty("stored");
    expect(MAIL_PLAN.fields.find((f) => f.id === "password")?.secret).toBe(true);
  });

  it("asks before email stops, and before the password goes unprotected", () => {
    const ask = (now: Partial<typeof was>) => MAIL_PLAN.risks!(was, { ...was, ...now }, undefined).map((r) => r.act);
    expect(ask({ enabled: false })).toEqual(["Turn it off"]);
    expect(ask({ tls_mode: "none" })).toEqual(["Save it anyway"]);
    expect(ask({ tls_mode: "implicit" })).toEqual([]);
  });

  it("reads a pasted address as a server and a port", () => {
    expect(readHost("smtp://Mail.example.com:465/")).toEqual({ host: "mail.example.com", port: 465 });
    expect(readHost("mail.example.com")).toEqual({ host: "mail.example.com" });
    expect(hostProblem("mail server")).not.toBe("");
    expect(portProblem(465, "starttls")).toContain("Protected from the start");
    expect(portProblem(465, "implicit")).toBe("");
  });

  it("says what to do about each way a message is not taken", () => {
    const err = (failure?: string) => new ApiError(502, "The mail server refused the sign-in name or the password.", { failure });
    expect(sayMailFailure(err("sign_in"))).toEqual({ why: "The mail server refused the sign-in name or the password.", act: "Check the sign-in name, and type the password again." });
    expect(sayMailFailure(err("something_new")).act).toContain("Ask whoever runs the mail server");
    expect(sayMailFailure(new Error("offline")).act).toBe("");
  });
});

describe("a channel", () => {
  const channel = { name: "ops", kind: "slack", connection: "chat", target: "ops", enabled: true, mode: "immediate", repeat_after: "1h30m0s", max_per_hour: 20 } as Channel;

  it("sends only what its kind has", () => {
    const form = { ...formOf(channel), recipients: ["a@example.com"], repeat_after: 5400 };
    expect(readGoTime("1h30m0s")).toBe(5400);
    expect(inputOf(form, true)).toEqual({ kind: "slack", description: "", enabled: true, mode: "immediate", repeat_after: "5400s", max_per_hour: 20, connection: "chat", target: "ops" });
    expect(inputOf({ ...form, kind: "email" }, false)).toMatchObject({ enabled: false, recipients: ["a@example.com"], delivery_list: false });
    expect(inputOf({ ...form, kind: "email" }, false)).not.toHaveProperty("connection");
  });

  it("has a name that automations can write", () => {
    expect(tidyName(" #Store Ops_2 ")).toBe("store-ops-2");
    expect(nameProblem("-x", [])).not.toBe("");
    expect(nameProblem("Store ops", ["store-ops"])).toContain("already");
  });

  it("does not show the identifier a chat service has for a channel", () => {
    expect(sayGoesTo(channel)).toBe("#ops, connection chat");
    expect(sayGoesTo({ ...channel, target: "C04ABCDEFGH" })).toBe("One channel there, connection chat");
    expect(sayGoesTo({ ...channel, target: "" })).toContain("People choose");
  });

  it("says why a post did not arrive, and what to do", () => {
    expect(sayNotDelivered("slack: not_in_channel")).toContain("Invite it there");
    expect(sayNotDelivered("x".repeat(200)).length).toBeLessThan(170);
    const state = { name: "ops", sent_last_hour: 0, waiting: 0, held_back: 0, used_by: [] };
    expect(standingOf(channel, state)).toBe("new");
    expect(standingOf(channel, { ...state, last_delivered_at: "2026-12-01T00:00:00Z" })).toBe("works");
    expect(standingOf(channel, { ...state, last_delivered_at: "2026-12-01T00:00:00Z", not_delivered: { at: "2026-12-02T00:00:00Z", reason: "x" } })).toBe("failed");
    expect(standingOf({ ...channel, warnings: ["gone"] }, state)).toBe("failed");
    expect(standingOf({ ...channel, enabled: false }, state)).toBe("off");
  });
});
