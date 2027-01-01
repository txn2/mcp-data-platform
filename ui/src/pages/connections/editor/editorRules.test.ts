import { describe, expect, it } from "vitest";

import { ApiError } from "@/api/admin/client";
import type { Config } from "@/api/admin/hooks/connectionEditor";
import { asText, isKept, lengthOf, secondsOf, secretAt, secretsNamed, textOf, withSecret, withValues } from "./config";
import { elsewhere } from "./elsewhere";
import { nameFrom, tidyName, wrongName } from "./names";
import { askedAgain, sayRefusal } from "./refusal";
import { wrongHeaderName } from "./kinds/HeaderFields";
import { troubleOf } from "./trouble";
import { probablyMeant } from "./unused";
import { changedNames, tidied } from "./useDraft";

describe("the settings", () => {
  it("leave out what is empty and keep what the editor does not know", () => {
    expect(withValues({ host: "a", odd: 1 }, { host: "", port: 443 })).toEqual({ odd: 1, port: 443 });
    expect(textOf({ port: 443, on: true }, "port")).toBe("443");
    expect(textOf({ on: true }, "on")).toBe("");
  });

  it("are the same in another order", () => expect(asText({ a: 1, b: { c: 2, d: 3 } })).toBe(asText({ b: { d: 3, c: 2 }, a: 1 })));

  it.each([["1h30m", 5400], ["30s", 30], ["500ms", 0.5], ["90", 90], [45, 45], ["", null], ["soon", null], [undefined, null]])("read the length %s", (text, seconds) => expect(secondsOf(text)).toBe(seconds));
  it("write a length in seconds", () => {
    expect(lengthOf(90)).toBe("90s");
    expect(lengthOf(null)).toBeUndefined();
  });

  it("hold a secret, or one of several", () => {
    const config = { password: "[REDACTED]", static_headers: { "X-Key": "[REDACTED]" } };
    expect(isKept(config, "password")).toBe(true);
    expect(isKept(config, "static_headers.X-Key")).toBe(true);
    expect(secretAt({}, "static_headers.X-Key")).toBe("");
    expect(withSecret(config, "password", undefined)).toEqual({ static_headers: { "X-Key": "[REDACTED]" } });
    expect(withSecret(config, "static_headers.X-Key", undefined)).toEqual({ ...config, static_headers: { "X-Key": "" } });
  });

  it("name the secrets they send, each once", () => {
    expect(secretsNamed({ password: "{{secret:lake}}", static_headers: { a: "Key {{secret:shop.key}}", b: "{{secret:lake}}" } })).toEqual(["lake", "shop.key"]);
    expect(secretsNamed({ google_service_account_secret: "sheets" })).toEqual(["sheets"]);
  });
});

// The cases are those of the server: internal/admin/connsave/places_test.go.
describe("another address", () => {
  const web = { base_url: "https://a.example.com/v1" };
  it.each<[Config, Config, string]>([
    [web, { base_url: "https://b.example.com/v1" }, "address"],
    [web, { base_url: "https://a.example.com:8443/v1" }, "address"],
    [web, { base_url: "http://a.example.com/v1" }, "protection"],
    [{ host: "a", port: 443 }, { host: "a", port: 8443 }, "address"],
    [{ host: "a", database: "shop" }, { host: "a", database: "shop", port: 5433 }, "address"],
    [{}, { endpoint: "https://store.example.com" }, "address"],
    [{ endpoint: "https://store.example.com" }, {}, "address"],
    [{ ...web, oauth_token_url: "https://a.example.com/token" }, { ...web, oauth_token_url: "https://b.example.com/token" }, "address"],
    [{ ...web, session_login_url: "/auth" }, { ...web, session_login_url: "https://b.example.com/auth" }, "address"],
    [web, { ...web, additional_hosts: ["b.example.com"] }, "host"],
    [{ ssl: true }, { ssl: true, ssl_verify: false }, "protection"],
    [{ ssl: true }, { ssl: false }, "protection"],
    [{}, { disable_ssl: true }, "protection"],
    [{}, { sslmode: "require" }, "protection"],
    [web, { ...web, tls_ca_bundle_pem: "another" }, "protection"],
  ])("asks for the secrets again: %j to %j", (was, now, why) => expect(elsewhere(was, now)).toBe(why));

  it.each<[Config, Config]>([
    [web, { base_url: "https://A.example.com:443/v2" }],
    [{ base_url: "http://a.example.com" }, { base_url: "https://a.example.com" }],
    [{ base_url: "http://a.example.com:8080" }, { base_url: "https://a.example.com:8080" }],
    [{ ...web, session_login_url: "/auth" }, { ...web, session_login_url: "https://a.example.com/signin" }],
    [{ ...web, additional_hosts: ["b.example.com", "c.example.com"] }, { ...web, additional_hosts: ["B.example.com"] }],
    [{ ...web, oauth_authorization_url: "https://a.example.com" }, { ...web, oauth_authorization_url: "https://b.example.com" }],
    [{ public_endpoint: "https://a.example.com" }, { public_endpoint: "https://b.example.com" }],
    [{ host: "a", database: "shop" }, { host: "a", database: "shop", port: 5432 }],
    [{ ssl: true, ssl_verify: false }, { ssl: true }],
    [{ sslmode: "require" }, { sslmode: "verify-full" }],
    [{ ...web, tls_ca_bundle_pem: "own" }, web],
    [{ user: "a", timeout: "30s" }, { user: "b", timeout: "60s" }],
  ])("is the same place: %j to %j", (was, now) => expect(elsewhere(was, now)).toBe(""));
});

describe("the name", () => {
  it("is written in lowercase letters with hyphens", () => expect(tidyName(" Shop  Orders ")).toBe("shop-orders"));
  it.each([["2nd", /start with a lowercase letter/], ["a".repeat(65), /up to 64/], ["shop!", /Use only lowercase letters/], ["shop-2_b", /^$/]])("%s", (name, says) => expect(wrongName(name)).toMatch(says));
  it.each([["https://api.shop.example.com/v2", "shop"], ["jdbc:trino://lake.example.com:443", "lake"], ["https://api.example.com", ""], ["10.0.0.7:5432", ""], ["", ""]])("is offered from %s", (address, name) => expect(nameFrom(address)).toBe(name));
});

describe("a check that failed", () => {
  const down = (error: string) => troubleOf("api", { state: "down", error }).title;
  it.each([
    ["tls: failed to verify certificate: x509: unknown authority", /certificate/], ["dial tcp: lookup x: no such host", /Server not found/], ["connect: connection refused", /refused on this port/],
    ["dial tcp: i/o timeout", /did not respond/], ["http: server gave HTTP response to HTTPS client", /does not support TLS/], ["404 Not Found", /404 Not Found/], ["odd", /connection failed/],
  ])("says what is wrong with: %s", (error, title) => expect(down(error)).toMatch(title));

  it("tells a wrong key from a missing right", () => {
    expect(troubleOf("api", { state: "refused", error: "401 Unauthorized" }).title).toMatch(/username, key or password was rejected/);
    expect(troubleOf("s3", { state: "refused", error: "403 AccessDenied" }).title).toMatch(/permission is missing/);
  });

  it.each([
    ["InvalidAccessKeyId: The AWS Access Key Id you provided does not exist in our records.", /access key ID/], ["UnrecognizedClientException: The security token included in the request is invalid.", /does not know this access key ID/],
    ["SignatureDoesNotMatch: The request signature we calculated does not match the signature you provided.", /secret access key does not match/],
    ["SignatureDoesNotMatch: Credential should be scoped to a valid region, not 'us-east-1'.", /region is wrong/], ["AuthorizationHeaderMalformed: The authorization header is malformed; the region 'us-east-1' is wrong", /region is wrong/],
    ["SignatureDoesNotMatch: Credential should be scoped to correct service: 'sqs'.", /service is wrong/], ["SignatureDoesNotMatch: Signature expired: 20260101T000000Z is now earlier than 20260101T001000Z", /clock/],
  ])("says which setting AWS refused: %s", (error, title) => {
    expect(troubleOf("api", { state: "refused", error }).title).toMatch(title);
    expect(troubleOf("api", { state: "down", error }).title).toMatch(title);
  });

  it("leaves the headers that name an AWS operation to a connection that signs in to AWS", () => {
    const wrong = (name: string) => wrongHeaderName(name, { way: "aws", config: {} });
    for (const name of ["X-Amz-Target", "x-amz-invocation-type", "X-Tenant"]) expect(wrong(name), name).toBe("");
    for (const name of ["X-Amz-Date", "x-amz-security-token", "Authorization"]) expect(wrong(name), name).toMatch(/set by the authentication method/);
    expect(wrongHeaderName("X-Amz-Date", { way: "bearer", config: {} })).toBe("");
  });

  it("names the choice that Trino has for a certificate of its own", () => expect(troubleOf("trino", { state: "down", error: "x509: certificate signed by unknown authority" }).todo).toMatch(/TLS, no verification/));
  it("names a database that is not there", () => expect(troubleOf("appdb", { state: "down", error: 'FATAL: database "shop" does not exist' }).title).toMatch(/database does not exist/));
});

describe("a save that was refused", () => {
  it("says what the platform said, and what to do about a server that registers nobody", () => {
    expect(sayRefusal("trino", new ApiError(400, "host is not allowed"))).toMatchObject({ said: "host is not allowed" });
    expect(sayRefusal("trino", new ApiError(400, "no", { type: "urn:mcp-data-platform:problem:registration-not-offered" })).text).toMatch(/Manual/);
    expect(sayRefusal("trino", new ApiError(409, "taken")).text).toMatch(/Choose another name/);
    expect(sayRefusal("trino", new ApiError(500, "odd")).said).toBe("odd");
  });
  it("names the fields that are to be entered again as they are called, and reads nothing else for that", () => {
    const type = "urn:mcp-data-platform:problem:enter-secret-again";
    const refused = new ApiError(400, "no", { type, fields: ["credential", "static_headers.X-Account", "persona_role_passwords.analyst"] });
    expect(askedAgain(refused)).toHaveLength(3);
    expect(sayRefusal("api", refused).text).toMatch(/^Missing: Key or token, Value of X-Account, Password of the role for analyst\./);
    expect(askedAgain(new ApiError(400, "no", { type }))).toEqual([]);
    expect(askedAgain(new ApiError(400, "no", { fields: ["credential"] }))).toEqual([]);
    expect(askedAgain(new TypeError("no"))).toEqual([]);
  });
  it("tells a lost network from a refusal", () => expect(sayRefusal("trino", new TypeError("Failed to fetch")).text).toMatch(/Check your network connection/));
});

it("guesses which setting was meant", () => {
  expect(probablyMeant("trino", "time_out")).toBe("timeout");
  expect(probablyMeant("api", "baseUrl")).toBe("base_url");
  expect(probablyMeant("trino", "region_name")).toBe("");
  expect(probablyMeant("api", "connection_name")).toBe("");
});

it("reads old names of OAuth settings as the new ones", () => {
  expect(tidied("api", { oauth2_client_id: "a", auth_mode: "oauth2_client_credentials" })).toEqual({ oauth_client_id: "a", auth_mode: "oauth", oauth_grant: "client_credentials" });
  expect(tidied("mcp", { endpoint: "e", oauth: { client_id: "a", odd: "b" } })).toEqual({ endpoint: "e", oauth_client_id: "a", oauth_odd: "b" });
  expect(changedNames("trino", { ssl: true, host: "a" }, { ssl: false, host: "a" })).toEqual(["Use TLS"]);
});
