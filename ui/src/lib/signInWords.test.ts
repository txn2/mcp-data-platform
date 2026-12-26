import { describe, expect, it } from "vitest";
import { faultOf, whyNoAnswer, whyNotSignedIn } from "./signInWords";

describe("faultOf", () => {
  it.each([[null, null], ["", null], ["access_denied", "denied"], ["invalid_request", "invalid"], ["invalid_state", "slow"], ["auth_failed", "failed"], ["constructor", "failed"], ["<b>x</b>", "failed"]])("%j is %j", (code, fault) => {
    expect(faultOf(code)).toBe(fault);
  });
});

describe("whyNotSignedIn", () => {
  const at = new Date(2026, 11, 24, 15, 45);

  it("names whom to write to and the time, where someone can help", () => {
    expect(whyNotSignedIn("failed", "team@example.com", at)).toMatch(/If the problem continues, contact team@example\.com and mention the time 3:45\sPM\.$/);
    expect(whyNotSignedIn("invalid", "team@example.com", at)).toMatch(/not set up correctly\..* Contact team@example\.com/);
  });

  it("names nobody when the deployment names nobody, or when the reader can solve it", () => {
    expect(whyNotSignedIn("failed", undefined, at)).toMatch(/Try again\.$/);
    expect(whyNotSignedIn("slow", "team@example.com", at)).toMatch(/try again\.$/);
  });
});

describe("whyNoAnswer", () => {
  it("tells a portal that does not answer from one that failed", () => {
    expect(whyNoAnswer("down", "Acme Data").title).toBe("Acme Data is currently unavailable");
    expect(whyNoAnswer("failed", "Acme Data").title).toBe("Something went wrong");
    expect(whyNoAnswer("down", "Acme Data", "team@example.com").text.join(" ")).toContain("contact team@example.com");
  });
});
