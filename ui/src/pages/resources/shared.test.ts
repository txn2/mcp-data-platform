import { describe, it, expect } from "vitest";
import type { UserProfile } from "@/stores/auth";
import { listedName, savedName, scopeIcon, scopeLabel } from "./shared";

// How a library is named to the person reading it. A user library is only "My
// Resources" to the person it belongs to, and the administrator's section lists
// every library at once (#1502).

const viewer = (id: string): UserProfile => ({ user_id: id }) as UserProfile;

describe("naming the library a resource is filed in", () => {
  it("names the global library and a persona by what they are", () => {
    expect(scopeLabel("global", "", viewer("sub-1"))).toBe("Global");
    expect(scopeLabel("persona", "analyst", viewer("sub-1"))).toBe("analyst");
  });

  it("names the reader's own library as theirs", () => {
    expect(scopeLabel("user", "sub-1", viewer("sub-1"))).toBe("My Resources");
  });

  // A raw subject identifier names nobody, so a library keyed by one is
  // described rather than printed.
  it("names somebody else's library by address, and describes one keyed by an identifier", () => {
    expect(scopeLabel("user", "her@example.com", viewer("sub-1"))).toBe("her@example.com's resources");
    expect(scopeLabel("user", "sub-9", viewer("sub-1"))).toBe("Another person's resources");
  });

  it("leaves a user library undecided with nobody signed in", () => {
    expect(scopeLabel("user", "sub-9", null)).toBe("My Resources");
  });
});

describe("the icon a library wears", () => {
  it("gives each scope its own", () => {
    const icons = ["global", "persona", "user"].map(scopeIcon);
    expect(new Set(icons).size).toBe(3);
  });
});

describe("the name a file is saved and listed under (#3026)", () => {
  it("saves a file under the name it was given, and under its address when none was recorded", () => {
    expect(savedName({ filename: "skill.md", original_filename: "SKILL.md" })).toBe("SKILL.md");
    expect(savedName({ filename: "report-q3.pdf" })).toBe("report-q3.pdf");
    expect(savedName({ filename: "a.md", original_filename: "" })).toBe("a.md");
  });

  it("lists the given name only where the display name is the lowercased address", () => {
    expect(listedName({ filename: "makefile", display_name: "makefile", original_filename: "Makefile" })).toBe("Makefile");
    expect(listedName({ filename: "skill.md", display_name: "", original_filename: "SKILL.md" })).toBe("SKILL.md");
    expect(listedName({ filename: "skill.md", display_name: "Team skill", original_filename: "SKILL.md" })).toBe("Team skill");
    expect(listedName({ filename: "report-q3.pdf", display_name: "report-q3.pdf" })).toBe("report-q3.pdf");
    expect(listedName({ filename: "notes.md", display_name: "" })).toBe("notes.md");
  });
});
