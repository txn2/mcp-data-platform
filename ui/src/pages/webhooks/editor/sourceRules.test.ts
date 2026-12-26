import { describe, expect, it } from "vitest";

import { ApiError } from "@/api/admin/client";
import type { TriedRequest } from "@/api/admin/hooks/webhookEditor";
import { changedLabels, theirChanges } from "./changes";
import { tidyHost, tidySourceName, wrongAllowed, wrongHeader, wrongMailHost, wrongPattern, wrongSecret, wrongSigned, wrongSourceName, wrongUser } from "./checks";
import { bodyOf, newDraft, serverMoved, waitsForPerson, type Draft, type DraftAuth } from "./draft";
import { guessSignature, readExample, withFit } from "./example";
import { beforeJudging, judge } from "./judge";
import { chooseService, lookInput, portFor, sameSignIn, whyNoLook } from "./mailbox";
import { pathsIn, readPath, sayPath, sayValue, valueAt } from "./paths";
import { sayRefusal } from "./refusal";
import { addressWith, chooseMode, chooseSender, makeSecret, makesSecret, secretName } from "./sender";

const HEX = "9f0c2b7a41d84e6fa3b1509d7c62e8f4b0a7135ce9d2468f71b3c5a08e4d6f92";
const http = (auth: DraftAuth = { mode: "hmac" }, more: Partial<Draft> = {}): Draft => ({ ...newDraft("http", "shop-orders", "warehouse"), auth, ...more });
const mailbox = (more: Partial<Draft> = {}): Draft => {
  const draft = newDraft("imap", "invoices", "warehouse");
  return { ...draft, auth: { mode: "imap", username: "invoices@example.com" }, config: { ...draft.config, imap: { ...draft.config.imap, host: "imap.example.com" } }, secret: null, ...more };
};
const example = (text: string) => readExample(text)!;

describe("where something is in the body", () => {
  it.each([
    ["order.id", "$.order.id"], ["$.order.id", "$.order.id"], ["items[0].id", "$.items[0].id"], ["[0].id", "$[0].id"], ["['order id'].no", "$['order id'].no"], ["$", "$"], ["", ""],
    ["order id", ""], ["order..id", ""], ["items[x]", ""], ["items[*].id", ""],
  ])("reads %s as %s", (typed, path) => expect(readPath(typed)).toBe(path));

  it("takes every entry of a list only where that is possible", () => expect(readPath("items[*].id", true)).toBe("$.items[*].id"));

  it("finds the fields and the lists, and what is there", () => {
    const body = { order: { id: 7, "due date": null }, items: [{ id: "a" }] };
    expect(pathsIn(body).map((p) => p.path)).toEqual(["$.order.id", "$.order['due date']", "$.items"]);
    expect(valueAt(body, "$.items[*].id")).toBe("a");
    expect(valueAt(body, "$.items[0].id")).toBe("a");
    expect(valueAt(body, "$.order.nothing.deeper")).toBeUndefined();
    expect(valueAt(body, "$.constructor")).toBeUndefined();
  });

  it("says a path and a value in words", () => {
    expect([sayPath("$"), sayPath("$.order.id"), sayPath("$[0]")]).toEqual(["Entire body", "order.id", "[0]"]);
    expect([sayValue([1]), sayValue([1, 2]), sayValue(null), sayValue(12), sayValue("x".repeat(200)).length]).toEqual(["A list with 1 entry", "A list with 2 entries", "Empty", "12", 80]);
  });

  it("does not follow a body without an end", () => {
    let deep: object = { end: 1 };
    for (let i = 0; i < 50; i++) deep = { deep };
    expect(pathsIn(deep)).toEqual([]);
    expect(pathsIn(Object.fromEntries(Array.from({ length: 2000 }, (_, i) => [`f${i}`, i]))).length).toBe(400);
  });
});

describe("an example request", () => {
  it("takes the headers and the body apart, or the body alone", () => {
    expect(readExample("  ")).toBeNull();
    expect(example('X-One: 1\r\nX-Two:2\r\n\r\n{"a":1}')).toEqual({ headers: [["X-One", "1"], ["X-Two", "2"]], body: { a: 1 } });
    expect(example('[{"a":1}]')).toEqual({ headers: [], body: [{ a: 1 }] });
    expect(example("X-One: 1").trouble).toBe("none");
    expect(example("X-One: 1\n\nnot json").trouble).toBe("json");
    expect(example('X-One: 1\n\n"text"').trouble).toBe("json");
  });

  it.each([
    [`X-Signature: sha256=${HEX}`, { signature_header: "X-Signature", algorithm: "sha256", encoding: "hex", prefix: "sha256=", signed: "body" }],
    [`X-Signature: ${HEX}\nX-Time: 1797977100`, { signature_header: "X-Signature", algorithm: "sha256", encoding: "hex", prefix: "", signed: "timestamp.body", timestamp_header: "X-Time" }],
    [`X-Signature: t=1797977100;s=${HEX}`, { signature_header: "X-Signature", algorithm: "sha256", encoding: "hex", header_pattern: "t={timestamp};s={signature}", signed: "timestamp.body" }],
    [`Sig: t=1797977100,v1=${HEX}`, { signature_header: "Sig", header_format: "stripe", algorithm: "sha256", encoding: "hex" }],
    [`X-Old: ${HEX.slice(0, 40)}\nX-New: ${HEX}`, { signature_header: "X-New", algorithm: "sha256", encoding: "hex", prefix: "", signed: "body" }],
    ["X-Hmac: nwwreHpB2E5vo7FQnXxi6PSwpxNc6dJGj3GzxaCOTW8=", { signature_header: "X-Hmac", algorithm: "sha256", encoding: "base64", prefix: "", signed: "body" }],
  ])("reads the settings of a signature off %s", (headers, found) => expect(guessSignature(example(`${headers}\n\n{}`))).toEqual(found));

  it("finds a time in the body, and no signature where there is none", () => {
    expect(guessSignature(example(`X-Signature: ${HEX}\n\n{"sent":{"timestamp":1797977100}}`))).toMatchObject({ timestamp_path: "$.sent.timestamp", signed: "body" });
    // Something in Base64 that is not called a signature.
    expect(guessSignature(example("X-Request-Id: nwwreHpB2E5vo7FQnXxi6PSwpxNc6dJGj3GzxaCOTW8=\n\n{}"))).toBeNull();
  });

  it("takes the settings that the server found in the place of the others", () => {
    expect(withFit({ mode: "hmac", tolerance_seconds: 60, prefix: "x" }, { signature_header: "X-S", signed: "body" })).toEqual({ mode: "hmac", tolerance_seconds: 60, signature_header: "X-S", signed: "body" });
    expect(withFit({ mode: "hmac" }, { preset: "github" })).toEqual({ mode: "hmac", preset: "github" });
  });
});

describe("what an example is judged as", () => {
  const signed = example(`X-Hub-Signature-256: sha256=${HEX}\n\n{"action":"opened"}`);
  const answer = (more: Partial<TriedRequest>): TriedRequest => ({ state: "accepted", events: [], total: 0, age_checked: false, ...more });

  it("knows a sender by its header, and offers it", () => {
    expect(beforeJudging(http({ mode: "" }), signed)).toMatchObject({ title: "This request looks like GitHub.", fix: { preset: "github" } });
    expect(beforeJudging(http({ mode: "hmac", preset: "github" }), signed)).toBeNull();
  });

  it("says what stops it from telling", () => {
    const body = example("{}");
    expect(beforeJudging(http({ mode: "" }), body)?.text).toMatch(/Choose the sender above/);
    expect(beforeJudging(http({ mode: "path_token" }), body)?.text).toMatch(/in the URL/);
    expect(beforeJudging(http({ mode: "hmac", preset: "github" }), body)?.text).toMatch(/The headers are needed/);
    expect(beforeJudging(http(), example("X-Other: 1\n\n{}"))?.title).toMatch(/No signature was found/);
  });

  it("names the header or the field that is not there, and offers the settings of the request", () => {
    const other = example(`X-Shop-Signature: ${HEX}\n\n{"id":1}`);
    expect(beforeJudging(http({ mode: "hmac", signature_header: "X-Signature" }), other)).toMatchObject({ title: "This request has no header X-Signature.", fix: { guess: { signature_header: "X-Shop-Signature" } } });
    expect(beforeJudging(http({ mode: "header_token", header: "X-Token" }), other)).toEqual({ tone: "warn", title: "This request has no header X-Token.", text: "The request would be rejected." });
    expect(beforeJudging(http({ mode: "body_token", token_path: "$.token" }), other)?.title).toBe("This request has no field token.");
    expect(beforeJudging(http({ mode: "basic" }), other)?.title).toBe("This request has no header Authorization.");
  });

  it("says what the server found, and which part to look at", () => {
    const github = http({ mode: "hmac", preset: "github" });
    expect(judge(github, answer({}))).toEqual({ tone: "ok", title: "The request would be accepted.", text: "The secret is correct." });
    expect(judge(http({ mode: "hmac", timestamp_header: "X-Time" }), answer({})).text).toMatch(/age of the request is not checked/);
    expect(judge(github, answer({ state: "setup_check" })).title).toMatch(/verification request/);
    expect(judge(github, answer({ state: "no_secret" })).text).toMatch(/^Enter the webhook secret/);
    expect(judge(github, answer({ state: "refused", reason: "x" })).text).toMatch(/from GitHub again/);
    expect(judge(http(), answer({ state: "refused", reason: "x" })).text).toMatch(/signs different content/);
    expect(judge(http({ mode: "header_token" }), answer({ state: "refused" })).title).toMatch(/wrong secret/);
    expect(judge(http(), answer({ state: "refused", fits: { preset: "github" } })).fix).toEqual({ label: "Choose GitHub as the sender", preset: "github" });
    expect(judge(http(), answer({ state: "refused", fits: { signed: "body" } })).fix?.fit).toEqual({ signed: "body" });
    expect(judge(http(), answer({ state: "refused", reason: "no list", events_error: "no list" })).title).toMatch(/no event could be created/);
  });
});

describe("choosing the sender", () => {
  const start = http({ mode: "hmac", preset: "github" }, { secret: null });

  it("asks for a new secret with another sender, and takes the stored one back with the old", () => {
    const other = chooseSender(start, start, "stripe");
    expect(other).toMatchObject({ auth: { mode: "hmac", preset: "stripe" }, secret: "" });
    expect(chooseSender(start, other, "github")).toMatchObject({ auth: start.auth, secret: null });
    expect(chooseSender(start, start, "github")).toBe(start);
  });

  it("knows where Microsoft Graph has its list, and lets go of it again", () => {
    const graph = chooseSender(start, start, "microsoft_graph");
    expect(graph.config.split).toBe("$.value");
    expect(chooseSender(start, graph, "github").config.split).toBeUndefined();
  });

  it("does not take a secret for a public key", () => {
    const byHand = http({ mode: "hmac" }, { secret: null });
    expect(chooseMode(byHand, byHand, "ed25519").secret).toBe("");
    expect(chooseMode(byHand, byHand, "header_token").secret).toBeNull();
    expect(chooseMode(byHand, byHand, "jwt").auth.header).toBe("Authorization");
  });

  it("calls the secret what the sender calls it, and says who makes it", () => {
    expect([secretName(start), secretName(http({ mode: "basic" })), secretName(http({ mode: "ed25519" })), secretName(http())]).toEqual(["Webhook secret", "Password", "Public key", "Secret"]);
    expect([makesSecret(start), makesSecret(http({ mode: "ed25519" })), makesSecret(http())]).toEqual([true, false, true]);
    expect(makeSecret()).toMatch(/^[a-z2-9]{24}$/);
    expect(makeSecret()).not.toBe(makeSecret());
  });

  it("puts a secret into the address only where that is the way", () => {
    expect(addressWith("https://example.com/hooks/a", http({ mode: "path_token" }, { secret: "a b" }))).toBe("https://example.com/hooks/a/a%20b");
    expect(addressWith("https://example.com/hooks/a", http({ mode: "hmac" }, { secret: "a" }))).toBe("https://example.com/hooks/a");
  });
});

describe("what is saved", () => {
  it("sends only the settings of the chosen way", () => {
    const draft = http({ mode: "header_token", header: "X-Token", signature_header: "X-Old", algorithm: "sha1" }, { secret: "s", config: { input: "http", split: null, key_path: "" } });
    expect(bodyOf(draft, true)).toEqual({ name: "shop-orders", connection: "warehouse", enabled: true, auth: { mode: "header_token", header: "X-Token", secret: "s" }, config: { input: "http" } });
  });

  it("keeps the stored secret, and says for how long a replaced one is taken", () => {
    expect(bodyOf(http({ mode: "hmac" }, { secret: null }), false)).toEqual({ enabled: true, auth: { mode: "hmac" }, config: { input: "http" } });
    expect(bodyOf(http({ mode: "hmac" }, { secret: "new", overlap: 0 }), false)).toMatchObject({ auth: { secret: "new" }, rotation_overlap_seconds: 0 });
  });

  it.each(["postgres", "form"] as const)("sends no way to prove itself for a %s", (input) => {
    expect(bodyOf({ ...http({ mode: "hmac", prefix: "x" }), secret: null, config: { input } }, false).auth).toEqual({ mode: "" });
  });

  it("names what was changed, and what somebody else saved, without a secret", () => {
    const was = mailbox();
    const now = { ...mailbox({ secret: "example-password", enabled: false }) };
    expect(changedLabels(was, now)).toEqual(["Password", "Receive events"]);
    expect(theirChanges(was, now)).toEqual([{ label: "Password", theirs: "New value, not shown" }, { label: "Receive events", theirs: "Off" }]);
    expect(changedLabels(http(), http(undefined, { secret: "x" }), "Webhook secret")).toEqual(["Webhook secret"]);
    expect(changedLabels(was, was)).toEqual([]);
  });

  it.each([
    [new Error("offline"), /Check your network connection/],
    [new ApiError(409, "a source of that name already exists"), /already exists/],
    [new ApiError(400, "the mail server changed, so enter the password again"), /Enter the password again/],
    [new ApiError(400, "secrets need ENCRYPTION_KEY"), /server administrator/],
    [new ApiError(400, "something new"), /still on this page/],
  ])("says what to do when it is refused: %s", (error, text) => expect(sayRefusal(error, http()).text).toMatch(text));

  it("shows what the other system said where that helps", () => {
    expect(sayRefusal(new ApiError(400, "the connection cannot hold a table: denied"), http())).toMatchObject({ text: expect.stringMatching(/^The connection warehouse/), said: expect.stringMatching(/denied/) });
  });
});

describe("a mailbox", () => {
  const start = mailbox();
  const moved = { ...start, config: { ...start.config, imap: { ...start.config.imap, host: "mail.example.org" } } };
  const person = { mode: "imap" as const, username: "invoices@example.com", secret_setter: "lisa@example.com" };

  it("asks for the password again for another server, port or user", () => {
    expect(serverMoved(start, start)).toBe(false);
    expect(serverMoved(start, moved)).toBe(true);
    expect(serverMoved(start, { ...start, auth: { ...start.auth, username: "other" } })).toBe(true);
    expect(serverMoved(start, { ...start, config: { ...start.config, imap: { ...start.config.imap, port: 993 } } })).toBe(false);
  });

  it("says what a sign-in still needs", () => {
    expect(whyNoLook(start, start, "")).toBe("");
    expect(whyNoLook(start, moved, "")).toBe("Still needed: password.");
    expect(whyNoLook(start, { ...start, secret: "", auth: { mode: "imap" }, config: { input: "imap", imap: { host: "" } } }, "")).toBe("Still needed: mail server, username, password.");
    expect(waitsForPerson(start, { ...start, auth: person })).toBe(false);
    expect(whyNoLook(start, { ...moved, auth: person }, "Lisa")).toBe("Available after Lisa enters the password.");
  });

  it("sends the stored password's source or the typed password, and nothing else", () => {
    expect(lookInput("invoices", start)).toMatchObject({ source: "invoices", username: "invoices@example.com" });
    const typed = lookInput("invoices", { ...start, secret: "example-password" });
    expect(typed).toMatchObject({ password: "example-password" });
    expect(typed).not.toHaveProperty("source");
    expect(sameSignIn(typed, lookInput("invoices", { ...start, secret: "other" }))).toBe(false);
    expect(sameSignIn(null, typed)).toBe(false);
  });

  it("knows the port of an encryption and the server of a service", () => {
    expect([portFor("starttls", undefined), portFor("tls", 143), portFor("tls", 1993)]).toEqual([143, 993, 1993]);
    expect(chooseService(start, "gmail")).toMatchObject({ host: "imap.gmail.com", trusted_authserv_id: "mx.google.com" });
    expect(chooseService(start, "other")).toMatchObject({ host: "imap.example.com" });
    expect(chooseService(newDraft("imap", "", ""), "other")).toMatchObject({ host: "", trusted_authserv_id: "" });
  });
});

describe("what is wrong with a value", () => {
  it.each([["shop-orders", ""], ["1shop", "start with"], ["shop.orders", "lowercase letters"], ["new", "cannot be used"], ["a".repeat(64), "up to 63"]])("a name %s", (name, why) => expect(wrongSourceName(name)).toContain(why));
  it("makes a name of what is typed", () => expect(tidySourceName(" Shop Orders_2")).toBe("shop-orders-2"));

  it.each([
    [wrongHeader("X-Sign"), ""], [wrongHeader("X Sign"), "only letters"], [wrongUser("a:b"), "cannot contain a colon"], [wrongUser("a"), ""],
    [wrongPattern("{timestamp}|{signature}"), ""], [wrongPattern("{timestamp}{signature}"), "between the two"], [wrongPattern("{timestamp}"), "{signature} is required"], [wrongPattern("{signature}{x}"), "{x} is not supported"],
    [wrongSigned("{body}{body}"), "only once"], [wrongSigned("v0:{timestamp}:{body}"), ""],
    [wrongMailHost("imap.example.com"), ""], [wrongMailHost("imap example"), "valid server name"],
    [wrongAllowed("@example.com"), ""], [wrongAllowed("a@example.com"), ""], [wrongAllowed("example.com"), "an address"],
  ])("%j", (said, why) => (why ? expect(said).toContain(why) : expect(said).toBe("")));

  it("a secret, without repeating it", () => {
    const hmac = { mode: "hmac", sender: "", base64: true };
    expect(wrongSecret("no base64!", hmac)).toMatch(/not valid Base64/);
    expect(wrongSecret("YWJj", hmac)).toBe("");
    expect(wrongSecret("a/b", { mode: "path_token", sender: "", base64: false })).toMatch(/slash/);
    expect(wrongSecret("abc", { mode: "ed25519", sender: "", base64: false })).toMatch(/64 characters/);
    expect(wrongSecret(HEX, { mode: "hmac", sender: "discord", base64: false })).toBe("");
  });

  it("takes the host out of a pasted address", () => expect(tidyHost(" https://Mail.Example.com:993/x ")).toBe("mail.example.com"));
});
