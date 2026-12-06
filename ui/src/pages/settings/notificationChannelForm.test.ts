import { describe, it, expect } from "vitest";
import { blankChannelForm, channelFormFrom, channelInputFrom, replyToProblem } from "./notificationChannelForm";

describe("an email channel's Reply-To (#2903)", () => {
  it("accepts one plain address or nothing", () => {
    expect(replyToProblem("")).toBeNull();
    expect(replyToProblem("  support@example.com ")).toBeNull();
  });

  it("names the fix for a name, a list or no address", () => {
    const fix = "Enter one address with no name, such as web@example.com.";
    for (const v of ["Web Team <web@example.com>", "a@example.com, b@example.com", "a@example.com;b@example.com", "web", "a b@example.com"]) {
      expect(replyToProblem(v)).toBe(fix);
    }
  });

  it("is sent trimmed for an email channel and never for another kind", () => {
    expect(channelInputFrom({ ...blankChannelForm, kind: "email", reply_to: " web@example.com " }).reply_to).toBe("web@example.com");
    expect(channelInputFrom({ ...blankChannelForm, kind: "slack", reply_to: "web@example.com" }).reply_to).toBeUndefined();
  });

  it("reads back from a stored channel", () => {
    const ch = { name: "forms", kind: "email", enabled: true, mode: "immediate", repeat_after: "1h", max_per_hour: 60, reply_to: "web@example.com" };
    expect(channelFormFrom(ch).reply_to).toBe("web@example.com");
    expect(channelFormFrom({ ...ch, reply_to: undefined }).reply_to).toBe("");
  });
});
