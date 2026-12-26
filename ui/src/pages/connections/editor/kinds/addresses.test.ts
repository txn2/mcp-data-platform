import { describe, expect, it } from "vitest";

import { pastedDatabase, pastedHost, wrongHost } from "./hosts";
import { isInside, wrongOtherHost } from "./otherHosts";
import { mayNameBucket, typedRegion, wrongPrefix, wrongStore } from "./s3";

describe("a pasted address", () => {
  it.each([
    ["https://trino.example.com:8443/ui", { host: "trino.example.com", port: 8443, scheme: "https" }],
    ["jdbc:trino://user@lake.example.com:443/hive", { host: "lake.example.com", port: 443, scheme: "jdbc:trino" }],
    ["lake.example.com:8080", { host: "lake.example.com", port: 8080, scheme: "" }],
    ["http://lake.example.com", { host: "lake.example.com", port: undefined, scheme: "http" }],
  ])("%s", (text, parts) => expect(pastedHost(text)).toEqual(parts));
  it("is not a host that was only typed", () => expect(pastedHost("lake.example.com")).toBeNull());

  it("fills the fields of a database", () => {
    expect(pastedDatabase("postgresql://app:p%40ss@db.example.com:5433/orders?sslmode=require")).toEqual({ host: "db.example.com", port: 5433, database: "orders", user: "app", password: "p@ss", sslmode: "require" });
    expect(pastedDatabase("jdbc:postgresql://db.example.com/orders?user=app&password=x&sslmode=prefer")).toEqual({ host: "db.example.com", port: undefined, database: "orders", user: "app", password: "x", sslmode: undefined });
    expect(pastedDatabase("db.example.com")).toBeNull();
  });
});

it.each([["a.example.com,b.example.com", /Enter one host/], ["lake:8080", /port in its own field/], ["lake example", /without spaces/], ["lake.example.com", /^$/]])("a host: %s", (host, says) => expect(wrongHost(host)).toMatch(says));

describe("another host of the same company", () => {
  const check = (host: string) => wrongOtherHost(host, "https://api.example.com/v1");
  it.each([["*.example.com", /Wildcards \(\*\) are not supported/], ["https://a.example.com", /without https/], ["me@a.example.com", /username/], ["a.example.com:8443", /Remove the port/], ["a_b.example.com", /valid host name/], ["api.example.com", /URL above/], ["10.0.0.7", /Private addresses are allowed only if/], ["files.example.com", /^$/]])("%s", (host, says) => expect(check(host)).toMatch(says));
  it("is only possible beside an encrypted address", () => expect(wrongOtherHost("a.example.com", "http://api.example.com")).toMatch(/https/));
  it("can be private when the address is private", () => expect(wrongOtherHost("10.0.0.8", "https://10.0.0.7")).toBe(""));
  it.each([["localhost", true], ["db.internal", true], ["fd00::1", true], ["172.20.0.1", true], ["172.40.0.1", false], ["example.com", false]])("inside: %s", (host, inside) => expect(isInside(host)).toBe(inside));
});

describe("a store of files", () => {
  it("has an address without a bucket", () => {
    expect(wrongStore("https://reports.s3.eu-west-1.amazonaws.com")).toMatch(/Remove the bucket name/);
    expect(wrongStore("https://s3.amazonaws.com/reports")).toMatch(/Remove the bucket name/);
    expect(wrongStore("https://files.example.com")).toBe("");
    expect(mayNameBucket("https://files.example.com/reports")).toBe(true);
    expect(mayNameBucket("https://files.example.com/")).toBe(false);
  });
  it("takes a region that is new", () => {
    expect(typedRegion("mx-central-1")?.id).toBe("mx-central-1");
    expect(typedRegion("Mexico")).toBeNull();
  });
  it("has buckets in lowercase letters", () => expect(wrongPrefix("Reports")).toMatch(/lowercase letters/));
});
