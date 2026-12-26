import { describe, expect, it } from "vitest";

import { addressesIn, bareHost, covers, hostProblem, ipProblem, rangeProblem, siteProblem } from "./hosts";

describe("websites", () => {
  it("takes what people paste and leaves the name of the website", () => {
    expect(bareHost(" https://Player.Example.com/ ")).toBe("player.example.com");
    expect(bareHost("http://localhost:3000")).toBe("http://localhost:3000");
  });

  it.each([
    ["player.example.com", ""],
    ["https://player.example.com:8443", ""],
    ["*.example.com", ""],
    ["http://player.example.com", "It has to start with https://."],
    ["player.example.com/embed", "It can have no path. Use player.example.com."],
    ["one.example.com two.example.com", "This is more than one address. Put each one in a row of its own."],
    ["player.example.com:70000", "It has a port that does not exist."],
    ["video", "This is not a website address. It should look like player.example.com."],
    ["player.example.com';script-src", "This is more than one address. Put each one in a row of its own."],
  ])("says what is wrong with %s", (text, says) => expect(hostProblem(text)).toBe(says));

  it("allows a page on somebody's own computer only where maps are shown", () => {
    expect(siteProblem("http://localhost:3000")).toBe("");
    expect(siteProblem("http://www.example.com")).toBe("It has to start with https://.");
  });

  it("knows that *. allows subdomains, and not the domain itself", () => {
    expect(covers("*.example.com", "shop.example.com")).toBe(true);
    expect(covers("*.example.com", "example.com")).toBe(false);
    expect(covers("*.example.com", "badexample.com")).toBe(false);
    expect(covers("example.com", "example.com")).toBe(true);
  });
});

describe("addresses and ranges", () => {
  it.each([["203.0.113.10", ""], ["2001:db8::10", ""], ["pages.example.net", "This is a name. Type an IP address, such as 203.0.113.10."], ["203.0.113", "This is not an IP address. It should look like 203.0.113.10 or 2001:db8::10."], ["1::2::3", "This is not an IP address. It should look like 203.0.113.10 or 2001:db8::10."]])(
    "checks the address %s",
    (text, says) => expect(ipProblem(text)).toBe(says),
  );

  it("checks a range and counts its addresses", () => {
    expect(rangeProblem("10.20.0.0/16")).toBe("");
    expect(rangeProblem("fd00::/8")).toBe("");
    expect(rangeProblem("10.20.0.0")).toBe("This needs a range such as 10.20.0.0/16.");
    expect(rangeProblem("10.20.0.0/33")).toBe("This is not a range. It should look like 10.20.0.0/16.");
    expect(addressesIn("10.20.0.0/16")).toBe(65_536);
    expect(addressesIn("10.20.0.7/32")).toBe(1);
    expect(addressesIn("fd00::/8")).toBeNull();
  });
});
