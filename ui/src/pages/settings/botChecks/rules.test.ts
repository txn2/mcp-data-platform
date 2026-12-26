import { describe, expect, it } from "vitest";

import type { Secret } from "@/api/admin/types";
import { inputOf, levelOf, nameProblem, newCheck, sayLevel, sayWait, secretProblem, siteKeyProblem, waitSentence } from "./rules";
import { secretInput, secretsSource } from "./secret";

describe("a bot check", () => {
  it("says how long a visitor waits", () => {
    expect(sayWait(14)).toBe("a visitor notices no wait");
    expect(sayWait(16)).toBe("a visitor waits about a quarter of a second");
    expect(sayWait(19)).toBe("a visitor waits about 2 seconds");
    expect(sayWait(28)).toBe("a visitor waits about 18 minutes");
    expect(waitSentence(3)).toBe("");
    expect(sayLevel(20)).toBe("Level 20");
  });

  it("sends the keys only of the kinds that have some", () => {
    const pow = { ...newCheck("pow"), siteKey: "left over", how: "own" as const, level: 21 };
    expect(levelOf(pow)).toBe(21);
    expect(inputOf(pow, "left-over")).toMatchObject({ provider: "pow", site_key: "", secret_name: "", difficulty: 21 });
    expect(inputOf({ ...newCheck("turnstile"), siteKey: " key " }, "stored")).toMatchObject({ site_key: "key", secret_name: "stored" });
  });

  it("notices a name that is taken and keys that were mixed up", () => {
    expect(nameProblem("Contact Form", ["contact-form"])).toContain("already");
    expect(nameProblem("--", [])).not.toBe("");
    expect(siteKeyProblem("a b")).not.toBe("");
    expect(secretProblem("abcdefgh", "abcdefgh")).toContain("This is the site key");
    expect(secretProblem("abc", "")).toContain("at least 6");
  });

  it("stores the secret for bot checks alone, and offers only such secrets", () => {
    expect(secretInput("signup", "typed")).toMatchObject({ allow_connections: ["bot_check"], allow_personas: [] });
    const secret = (name: string, more: Partial<Secret>) => ({ name, description: "", kind: "value", allow_connections: ["bot_check"], allow_personas: [], ...more }) as Secret;
    const source = secretsSource({ data: { secrets: [secret("fits", {}), secret("api", { allow_connections: ["crm"] }), secret("shared", { allow_personas: ["analyst"] })] }, isError: false, refetch: () => undefined });
    expect((source as { items?: { id: string }[] }).items?.map((i) => i.id)).toEqual(["fits"]);
  });
});
