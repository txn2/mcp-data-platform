import { describe, it, expect } from "vitest";
import { onHost } from "./CallSnippet";

// An operation the catalog sends to one of the connection's additional hosts
// (#3130) shows that host in the call it describes, on the base URL's scheme,
// port and path.
describe("onHost", () => {
  it.each([
    ["https://invoices.example.com/v1", undefined, "https://invoices.example.com/v1"],
    ["https://invoices.example.com/v1", "payouts.example.com", "https://payouts.example.com/v1"],
    ["https://invoices.example.com:8443/v1", "payouts.example.com", "https://payouts.example.com:8443/v1"],
    ["https://localhost:8443", "::1", "https://[::1]:8443"],
    [undefined, "payouts.example.com", ""],
    ["not a url", "payouts.example.com", "not a url"],
  ])("%s on %s", (base, host, want) => {
    expect(onHost(base, host)).toBe(want);
  });
});
