import { describe, expect, it } from "vitest";

import { readKeyFile } from "./GoogleFields";
import { headersOf, likelyPlaces, linesOf, statusesOf, withMark, wrongBody, wrongHeaderLines, wrongPlace, wrongSignIn, wrongStatuses, wrongTokenHeader } from "./session";
import { changeWay, hasEntries, wayOf, waysOf } from "./ways";

describe("the way to sign in", () => {
  it.each([
    [{}, "none"], [{ auth_mode: "bearer" }, "bearer"], [{ auth_mode: "none", path_secret: "x" }, "path"], [{ auth_mode: "oauth", oauth_grant: "authorization_code" }, "person"],
    [{ auth_mode: "oauth", oauth_grant: "client_credentials" }, "machine"], [{ google_service_account_json: "x" }, "google"], [{ auth_mode: "mtls" }, "cert"], [{ auth_mode: "session_login" }, "session"], [{ auth_mode: "aws_sigv4" }, "aws"],
  ])("is read from %j", (config, way) => expect(wayOf(config)).toBe(way));

  it("takes out what belonged to the old one, and nothing else", () => {
    const now = changeWay({ base_url: "u", auth_mode: "basic", username: "a", password: "b", tls_ca_bundle_pem: "c" }, "basic", "bearer", "api");
    expect(now).toEqual({ base_url: "u", auth_mode: "bearer", tls_ca_bundle_pem: "c" });
    expect(hasEntries(now, "bearer", "api")).toBe(false);
    expect(hasEntries({ ...now, credential: "x" }, "bearer", "api")).toBe(true);
  });

  it("lets an MCP server take the portal by itself first, and has only the ways it knows", () => {
    expect(changeWay({}, null, "person", "mcp").oauth_registration).toBe("automatic");
    expect(waysOf("mcp").map((w) => w.id)).toEqual(["none", "bearer", "apikey", "person", "machine"]);
    expect(waysOf("api")).toHaveLength(13);
  });
});

describe("a Google key file", () => {
  it.each([["no", /not a JSON key file/], ['{"type":"authorized_user"}', /not for a service account/], ['{"type":"service_account","private_key":"k"}', /has no client_email/]])("%s", (text, says) => expect(readKeyFile(text)).toMatch(says));
  it("says whose it is", () => expect(readKeyFile('{"type":"service_account","private_key":"k","client_email":"a@example.com","token_uri":"u"}')).toMatchObject({ client_email: "a@example.com" }));
});

describe("signing in for a session", () => {
  it("needs the place of the secret in the text", () => {
    expect(wrongBody('{"a":1}', "")).toMatch(/\{\{secret\}\} is missing/);
    expect(wrongBody('{"a":{{secret}}}', "")).toMatch(/quotation marks/);
    expect(wrongBody("user=a&password={{secret}}", "application/x-www-form-urlencoded")).toBe("");
  });

  it("puts it where it belongs", () => {
    expect(withMark("", 0, "")).toBe('{"password": "{{secret}}"}');
    expect(withMark('{"password": ""}', 3, "")).toBe('{"password": "{{secret}}"}');
    expect(withMark("password=", 9, "form")).toBe("password={{secret}}");
    expect(withMark("{{secret}}", 0, "")).toBe("{{secret}}");
  });

  it("reads its small texts", () => {
    expect(wrongPlace("token")).toMatch(/starts with body/);
    expect(wrongPlace("header:X-Session")).toBe("");
    expect(wrongSignIn("ftp://a")).not.toBe("");
    expect(wrongSignIn("/auth/signin")).toBe("");
    expect(statusesOf("401, 403")).toEqual([401, 403]);
    expect(wrongStatuses("200")).toMatch(/between 400 and 599/);
    expect(headersOf("Accept: application/json\n\n")).toEqual({ Accept: "application/json" });
    expect(headersOf("")).toBeUndefined();
    expect(linesOf({ Accept: "a" })).toBe("Accept: a");
    // A stored value is not shown, and stays stored while its line is not changed.
    expect(linesOf({ "X-Key": "[REDACTED]" })).toBe("X-Key: (stored, hidden)");
    expect(headersOf("X-Key: (stored, hidden)")).toEqual({ "X-Key": "[REDACTED]" });
    expect(wrongHeaderLines("Accept")).not.toBe("");
    expect(wrongTokenHeader("Host")).not.toBe("");
    expect(wrongTokenHeader("X-Session")).toBe("");
  });

  it("offers the likely token first and leaves numbers out", () => {
    const places = [{ source: "body:id", kind: "text", length: 4 }, { source: "body:expires_in", kind: "number" }, { source: "body:credentials.token", kind: "text", length: 212 }];
    expect(likelyPlaces(places).map((p) => p.source)).toEqual(["body:credentials.token", "body:id"]);
  });
});
