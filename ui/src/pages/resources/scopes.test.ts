import { describe, it, expect } from "vitest";
import type { UserProfile } from "@/stores/auth";
import type { PortalAccess } from "@/lib/portalAccess";
import {
  canWriteScope,
  EXTERNAL_PREFIX,
  externalFilesLevel,
  externalRoot,
  currentLibrary,
  displayPath,
  libraryCopy,
  libraryOptions,
  moveTargets,
  memberPersonas,
  writesPersonaFolder,
  personRoot,
  rootFor,
  rootsFor,
  targetKey,
  uploadTargets,
  withheldUploadPersonas,
  PERSON_TARGET,
} from "./scopes";

function reader(overrides: Partial<UserProfile> = {}): UserProfile {
  return {
    user_id: "analyst@example.com",
    email: "analyst@example.com",
    roles: ["dp_analyst"],
    is_admin: false,
    persona: "analyst",
    ...overrides,
  };
}

// #2899: the persona folders a caller writes are the ones /me names, and a
// combined persona (#2882) is each of its personas.
describe("persona folders a caller holds and writes", () => {
  it("splits a combined persona into its personas, primary first", () => {
    expect(memberPersonas(reader({ persona: "sales+support" }))).toEqual(["sales", "support"]);
    expect(memberPersonas(reader({ persona: undefined }))).toEqual([]);
    expect(memberPersonas(null)).toEqual([]);
  });

  it("writes a folder /me names for a persona the caller holds, and no other", () => {
    const user = reader({ persona: "sales+support", write_persona_folders: ["sales", "finance"] });
    expect(writesPersonaFolder(user, "sales")).toBe(true);
    expect(writesPersonaFolder(user, "support")).toBe(false);
    expect(writesPersonaFolder(user, "finance")).toBe(false);
    expect(writesPersonaFolder(user, "")).toBe(false);
    expect(writesPersonaFolder(reader(), "analyst")).toBe(false);
  });
});

describe("the folder a top-level key names", () => {
  it("writes to the caller's own identity from My Resources, and reads every key they own", () => {
    const mine = rootFor("user", rootsFor(reader(), []));
    expect(mine.label).toBe("My Resources");
    expect(mine.target).toEqual({ scope: "user", scope_id: "analyst@example.com" });
    // No id: the server reads the subject and the address the caller's files
    // can be keyed by.
    expect(mine.params).toEqual({ scope: "user" });
  });

  it("reads any other key as a persona, listed or not", () => {
    expect(rootFor("finance", rootsFor(reader(), [])).target).toEqual({ scope: "persona", scope_id: "finance" });
  });

  it("reads a person's key as that person's folder, named by their address", () => {
    const person = rootFor("person:sub-9", [], () => "nine@example.com");
    expect(person.label).toBe("nine@example.com");
    expect(person.params).toEqual({ scope: "user", scope_id: "sub-9" });
    expect(personRoot("sub-9").label).toBe("sub-9");
  });

  it("writes a location as a path from the top-level folder", () => {
    const [mine, , global] = rootsFor(reader(), []);
    expect(displayPath(global!, "data/weekly")).toBe("/Global/data/weekly");
    expect(displayPath(mine!, "")).toBe("/My Resources");
    expect(displayPath(personRoot("sub-9", "nine@example.com"), "a")).toBe("/People/nine@example.com/a");
  });
});

describe("who may add to a library", () => {
  it("lets any reader add to their own", () => {
    expect(canWriteScope(reader(), rootFor("user", rootsFor(reader(), [])).target)).toBe(true);
  });

  it("refuses a reader the global library", () => {
    expect(canWriteScope(reader(), { scope: "global", scope_id: "" })).toBe(false);
  });

  it("refuses a reader a persona folder /me does not say they write", () => {
    expect(canWriteScope(reader(), { scope: "persona", scope_id: "analyst" })).toBe(false);
  });

  it("grants the persona folder /me says they write, and only that one", () => {
    const user = reader({ write_persona_folders: ["analyst"] });
    expect(canWriteScope(user, { scope: "persona", scope_id: "analyst" })).toBe(true);
    expect(canWriteScope(user, { scope: "persona", scope_id: "finance" })).toBe(false);
    expect(canWriteScope(user, { scope: "global", scope_id: "" })).toBe(false);
  });

  // The server grants a platform admin every library whatever route the request
  // arrived on (CanWriteScope, pkg/resource/permission.go), so the browser does
  // too: the authority is the identity's, not the page's (#1527).
  it("grants a platform admin every library, however their admin status is stated", () => {
    for (const admin of [
      reader({ is_admin: true }),
      reader({ roles: ["admin"] }),
      reader({ roles: ["platform-admin"] }),
    ]) {
      expect(canWriteScope(admin, { scope: "global", scope_id: "" })).toBe(true);
      expect(canWriteScope(admin, { scope: "persona", scope_id: "finance" })).toBe(true);
      expect(canWriteScope(admin, { scope: "user", scope_id: "someone@example.com" })).toBe(true);
      // The admin all-scopes tab names no library; the dialog picks there.
      expect(canWriteScope(admin, null)).toBe(true);
    }
  });

  it("refuses a reader the all-scopes tab, which names no library to check", () => {
    expect(canWriteScope(reader(), null)).toBe(false);
  });

  it("refuses an unauthenticated caller everything", () => {
    expect(canWriteScope(null, { scope: "user", scope_id: "analyst@example.com" })).toBe(false);
  });

  it("refuses a caller with no resolved id their own library rather than matching on empty", () => {
    expect(canWriteScope(reader({ user_id: "" }), { scope: "user", scope_id: "" })).toBe(false);
  });
});

describe("what a library is called", () => {
  it("names each scope and says who else sees it", () => {
    expect(libraryCopy({ scope: "user", scope_id: "analyst@example.com" }).name).toBe("My Resources");
    expect(libraryCopy({ scope: "user", scope_id: "sub-me" }).audience).toBe("Only you can see it.");
    // An external person's own folder is read by staff with External files and administrators (#2744).
    const external = { user_id: "sub-x", roles: [], is_admin: false, portal: { external: true, resources: "shared", uploads: true } } as UserProfile;
    expect(libraryCopy({ scope: "user", scope_id: "sub-x" }, external).audience).toContain("staff who look after files from outside the organization");
    expect(libraryCopy({ scope: "global", scope_id: "" }).name).toBe("Global");
    expect(libraryCopy({ scope: "persona", scope_id: "analyst" }).name).toBe("analyst persona");
    expect(libraryCopy({ scope: "persona", scope_id: "analyst" }).audience).toBe(
      "Everyone in the analyst persona shares this folder: they see, add, replace and delete its files.",
    );
    expect(libraryCopy({ scope: "persona", scope_id: "analyst" }, reader()).audience).toContain(
      "Your persona's Resources setting lets you read this folder, not add to it",
    );
    expect(libraryCopy({ scope: "persona", scope_id: "analyst" }, reader({ write_persona_folders: ["analyst"] })).audience).toContain(
      "shares this folder",
    );
  });

  it("says who fills a library the caller cannot", () => {
    expect(libraryCopy({ scope: "global", scope_id: "" }).source).toContain("platform administrators");
    expect(libraryCopy({ scope: "persona", scope_id: "finance" }).source).toContain(
      "an administrator changes that in the persona",
    );
  });
});

describe("the libraries a resource can be moved to", () => {
  // #2899: a move into a persona folder follows the upload rule.
  it("offers a persona folder exactly when the caller writes it", () => {
    expect(moveTargets(reader(), []).map((t) => targetKey(t))).toEqual(["user:analyst@example.com"]);
    const writer = reader({ write_persona_folders: ["analyst"] });
    expect(moveTargets(writer, []).map((t) => targetKey(t))).toEqual(["user:analyst@example.com", "persona:analyst"]);
    expect(canWriteScope(writer, { scope: "persona", scope_id: "analyst" })).toBe(true);
  });

  it("offers nothing but their own library to a reader in no persona", () => {
    const targets = moveTargets(reader({ persona: undefined, roles: [] }), []);
    expect(targets.map((t) => targetKey(t))).toEqual(["user:analyst@example.com"]);
  });

  it("offers each persona of a combined persona the caller writes, once", () => {
    const targets = moveTargets(reader({ persona: "finance+ops", write_persona_folders: ["finance", "ops", "finance"] }), []);
    expect(targets.filter((t) => t.scope === "persona").map(targetKey)).toEqual(["persona:finance", "persona:ops"]);
  });

  // A reader is never offered a persona out of the deployment's list, whatever
  // list they are handed: the fetched names are the administrator's, and the
  // page that has no administrator to fetch them for passes none.
  it("offers a reader nothing out of a persona list they hold no authority over", () => {
    const targets = moveTargets(reader({ write_persona_folders: ["analyst"] }), ["finance", "ops"]);
    expect(targets.map((t) => targetKey(t))).toEqual([
      "user:analyst@example.com",
      "persona:analyst",
    ]);
  });

  it("gives an administrator every persona, the global library, and a named person", () => {
    const targets = moveTargets(reader({ is_admin: true, persona: undefined }), ["finance", "ops"]);
    expect(targets.map((t) => targetKey(t))).toEqual([
      "user:analyst@example.com",
      "persona:finance",
      "persona:ops",
      "global:",
      `user:${PERSON_TARGET}`,
    ]);
  });

  // The same targets wherever the picker is drawn: the override is the
  // identity's and not the page's, and withholding Global from the person the
  // server grants it to was the defect (#1527).
  it("keeps an administrator the personas their own claims name before the list arrives", () => {
    const targets = moveTargets(reader({ is_admin: true, persona: "analyst" }), []);
    expect(targets.map((t) => targetKey(t))).toEqual([
      "user:analyst@example.com",
      "persona:analyst",
      "global:",
      `user:${PERSON_TARGET}`,
    ]);
  });

  it("names a persona once when both the list and the caller's claims carry it", () => {
    const targets = moveTargets(reader({ is_admin: true, persona: "finance" }), ["finance", "ops"]);
    expect(targets.filter((t) => t.scope === "persona").map((t) => t.scope_id)).toEqual([
      "finance",
      "ops",
    ]);
  });

  // #2389: the personas between "My Resources" and the administrator's
  // entries are in name order, whatever order the list arrived in.
  it("orders the personas by name and keeps the pinned entries where they are", () => {
    const targets = moveTargets(reader({ is_admin: true, persona: "analyst" }), ["ops-10", "Finance", "ops-2"]);
    expect(targets.map((t) => t.label)).toEqual([
      "My Resources",
      "analyst persona",
      "Finance persona",
      "ops-2 persona",
      "ops-10 persona",
      "Global",
      "A person's folder...",
    ]);
  });

  it("offers nobody anything when nobody is signed in", () => {
    expect(moveTargets(null, ["finance"])).toEqual([]);
  });
});

describe("the library a resource is in now", () => {
  it("is the reader's own when it is keyed on them", () => {
    expect(currentLibrary({ scope: "user", scope_id: "analyst@example.com" }, reader()).label).toBe(
      "My Resources",
    );
  });

  it("names another person by the address it is keyed on", () => {
    expect(currentLibrary({ scope: "user", scope_id: "her@example.com" }, reader()).label).toBe(
      "her@example.com's resources",
    );
  });

  it("describes a library keyed on a subject identifier rather than printing it", () => {
    // A raw UUID names nobody to the person reading it.
    expect(
      currentLibrary({ scope: "user", scope_id: "550e8400-e29b-41d4-a716-446655440000" }, reader())
        .label,
    ).toBe("Another person's resources");
  });

  it("names a persona and the global library", () => {
    expect(currentLibrary({ scope: "persona", scope_id: "ops" }, reader()).label).toBe("ops persona");
    expect(currentLibrary({ scope: "global", scope_id: "" }, reader()).label).toBe("Global");
  });
});

describe("the options the Library picker offers", () => {
  it("puts the current library first and never twice", () => {
    const options = libraryOptions({ scope: "user", scope_id: "analyst@example.com" }, reader({ write_persona_folders: ["analyst"] }), []);
    expect(options.map((t) => targetKey(t))).toEqual([
      "user:analyst@example.com",
      "persona:analyst",
    ]);
  });

  it("offers nothing when a reader may move the file nowhere else", () => {
    expect(libraryOptions({ scope: "user", scope_id: "analyst@example.com" }, reader(), [])).toEqual([]);
  });

  it("offers the current library even when the caller could not move it there", () => {
    // An administrator editing a file in somebody else's library has to be able
    // to leave it where it is.
    const options = libraryOptions(
      { scope: "user", scope_id: "her@example.com" },
      reader({ is_admin: true }),
      ["ops"],
    );
    expect(options[0]).toMatchObject({ scope: "user", scope_id: "her@example.com" });
  });

  it("is empty when there is nowhere else to put the file", () => {
    // A picker whose only entry is where the file already sits is a control
    // that cannot do anything, so the field is not shown at all.
    const own = { scope: "user", scope_id: "analyst@example.com" } as const;
    expect(libraryOptions(own, reader({ persona: undefined, roles: [] }), [])).toEqual([]);
  });
});

describe("the top-level folders a caller sees", () => {
  it("gives a reader their own, what is shared with them, Global, then their persona", () => {
    expect(rootsFor(reader(), []).map((r) => r.key)).toEqual(["user", "shared-with-me", "global", "analyst"]);
  });

  // A person of an external persona never reads Global (#2257).
  it("gives a person of an external persona no Global", () => {
    const keys = rootsFor(reader({ portal: { external: true, resources: "shared" } }), []).map((r) => r.key);
    expect(keys).not.toContain("global");
    expect(keys).toContain("shared-with-me");
  });

  it("names each persona of a combined persona as its own folder", () => {
    const keys = rootsFor(reader({ persona: "analyst+finance" }), []).map((r) => r.key);
    expect(keys).toContain("analyst");
    expect(keys).toContain("finance");
    expect(keys).not.toContain("analyst+finance");
  });

  // Listing is membership-scoped for an ordinary caller, so a persona they are
  // not in would list nothing; the deployment's persona list is not theirs.
  it("does not hand a reader the deployment's other personas", () => {
    const keys = rootsFor(reader(), ["ops", "finance"]).map((r) => r.key);
    expect(keys).not.toContain("ops");
    expect(keys).not.toContain("finance");
  });

  // An administrator may write and list every persona (resource.ListScopes), so
  // hiding one would hide a folder they own material in (#1553).
  it("gives a platform administrator every persona the deployment defines, once each", () => {
    const keys = rootsFor(reader({ is_admin: true }), ["ops", "finance", "analyst"]).map((r) => r.key);
    expect(keys).toEqual(["user", "shared-with-me", "global", "analyst", "finance", "ops"]);
  });

  it("offers My Resources and Global to a caller who is not signed in", () => {
    expect(rootsFor(null, ["ops"]).map((r) => r.key)).toEqual(["user", "shared-with-me", "global"]);
  });
});

describe("where an upload may land", () => {
  it("is the caller's own library and nothing else for an ordinary reader", () => {
    expect(uploadTargets(reader(), []).map(targetKey)).toEqual(["user:analyst@example.com"]);
  });

  it("leaves out a persona folder the caller only reads", () => {
    expect(uploadTargets(reader(), []).map(targetKey)).not.toContain("persona:analyst");
  });

  it("includes a persona folder the caller writes", () => {
    const keys = uploadTargets(reader({ persona: "finance", write_persona_folders: ["finance"] }), []).map(targetKey);
    expect(keys).toContain("persona:finance");
  });

  it("gives an administrator every persona, the global library and a named person", () => {
    const keys = uploadTargets(reader({ is_admin: true }), ["ops"]).map(targetKey);
    expect(keys).toContain("persona:ops");
    expect(keys).toContain("global:");
    expect(keys).toContain(`user:${PERSON_TARGET}`);
  });
});

// #1866: the persona library a member cannot upload into is named, so its
// absence from the destinations reads as a boundary rather than a gap.
describe("the persona libraries an upload is withheld from", () => {
  it("names the persona folder a reader reads and does not write", () => {
    expect(withheldUploadPersonas(reader())).toEqual(["analyst"]);
    expect(withheldUploadPersonas(reader({ persona: "analyst+ops", write_persona_folders: ["ops"] }))).toEqual(["analyst"]);
  });

  it("names nothing once the caller writes that folder", () => {
    expect(withheldUploadPersonas(reader({ write_persona_folders: ["analyst"] }))).toEqual([]);
  });

  it("names nothing at Own folder, which shows no persona folder, or for an external person", () => {
    expect(withheldUploadPersonas(reader({ portal: { resources: "own" } }))).toEqual([]);
    expect(withheldUploadPersonas(reader({ portal: { external: true, resources: "shared" } }))).toEqual([]);
  });

  it("names nothing for an administrator, who may upload anywhere", () => {
    expect(withheldUploadPersonas(reader({ is_admin: true }))).toEqual([]);
  });

  it("names nothing for a caller with no persona or no session", () => {
    expect(withheldUploadPersonas(reader({ persona: undefined }))).toEqual([]);
    expect(withheldUploadPersonas(null)).toEqual([]);
  });
});

describe("resources levels (#2225)", () => {
  const base = { user_id: "u1", roles: ["dp_ops"], is_admin: false, persona: "ops", write_persona_folders: ["ops"] };

  it("writes nothing at Read and only the caller's own folder at Own folder", () => {
    const own = { scope: "user" as const, scope_id: "u1" };
    const ops = { scope: "persona" as const, scope_id: "ops" };
    expect(canWriteScope({ ...base, portal: { resources: "shared" } }, own)).toBe(false);
    expect(canWriteScope({ ...base, portal: { resources: "own" } }, own)).toBe(true);
    expect(canWriteScope({ ...base, portal: { resources: "own" } }, ops)).toBe(false);
    expect(canWriteScope({ ...base, portal: { resources: "persona" } }, ops)).toBe(true);
  });

  it("lists no persona folder at Own folder", () => {
    const keys = (portal: PortalAccess) => rootsFor({ ...base, portal }, ["ops"]).map((r) => r.key);
    expect(keys({ resources: "own" })).toEqual(["user", "shared-with-me", "global"]);
    expect(keys({ resources: "persona" })).toContain("ops");
  });
});

// A person of an external persona at Read writes nothing, unless the persona
// lets its people upload, and then only to their own folder (#2258, #2290).
describe("uploads by external people", () => {
  const own = { scope: "user" as const, scope_id: "ext:1" };
  const ext = (uploads: PortalAccess["uploads"]) =>
    reader({ user_id: "ext:1", email: "vendor@example.com", persona: "vendors", portal: { external: true, resources: "shared", uploads } });
  it("writes nothing without uploads", () => {
    expect(canWriteScope(ext(false), own)).toBe(false);
    expect(canWriteScope(ext(undefined), own)).toBe(false);
  });
  it("writes their own folder with uploads", () => {
    expect(canWriteScope(ext(true), own)).toBe(true);
    expect(canWriteScope(ext(true), { scope: "persona", scope_id: "vendors" })).toBe(false);
  });
  it("lists only their own folder and what is shared with them", () => {
    expect(rootsFor(ext(true), ["vendors", "ops"]).map((r) => r.key)).toEqual(["user", "shared-with-me"]);
  });
});

// External files (#2290): an administrator manages, anyone else has their
// persona's level; an external person's folder is named for them and their
// persona and reads under External files.
describe("external files", () => {
  it("reads the caller's level", () => {
    expect(externalFilesLevel(null)).toBe("none");
    expect(externalFilesLevel(reader({ is_admin: true }))).toBe("manage");
    expect(externalFilesLevel(reader({ portal: { external_files: "view" } }))).toBe("view");
    expect(externalFilesLevel(reader({ portal: {} }))).toBe("none");
  });
  it("names a folder and resolves its key", () => {
    const f = { scope_id: "sub-dana", email: "dana@client-a.example.com", name: "Dana Reyes", persona: "client-a", persona_display_name: "Client A" };
    const root = externalRoot(f);
    expect(root.label).toBe("Dana Reyes (Client A)");
    expect(root.params).toEqual({ scope: "user", scope_id: "sub-dana" });
    expect(displayPath(root, "q3")).toBe("/External files/Dana Reyes (Client A)/q3");
    expect(rootFor(EXTERNAL_PREFIX + "sub-dana", [], undefined, () => root)).toBe(root);
    const unresolved = rootFor(EXTERNAL_PREFIX + "sub-x", []);
    expect(unresolved.external).toBe(true);
    expect(unresolved.params).toEqual({ scope: "user", scope_id: "sub-x" });
    expect(externalRoot({ ...f, name: "", persona_display_name: "" }).label).toBe("dana@client-a.example.com (client-a)");
  });
});
