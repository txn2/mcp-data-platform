import { describe, expect, it } from "vitest";
import { folderChanges, type Site, type SiteEnvironment, type SiteMedia } from "@/api/portal/hooks/sites";
import { folderSaves, ownFoldersOf, servesNotice } from "./siteFolders";

const at = "2026-12-17T09:00:00Z";
const mount = (prefix: string, folder: string, content: boolean): SiteMedia => ({ prefix, scope: "global", folder, content, created_by: "lee@example.com", created_at: at });
const site = { media: [mount("/posts/", "garden-club/posts", true), mount("/media/", "garden-club/media", false)] } as Site;
const env = (media: SiteMedia[]) => ({ name: "dev", media }) as SiteEnvironment;

describe("the folders a save changes (#3162)", () => {
  it("is nothing when neither the folder nor how it is served changed", () => {
    const dev = env([mount("/posts/", "garden-club/posts-dev", true)]);
    expect(folderSaves(site, dev, ownFoldersOf(dev))).toEqual([]);
  });

  it("reads a folder stored with no flag as files", () => {
    const dev = env([{ ...mount("/media/", "garden-club/new", false), content: undefined }]);
    expect(folderSaves(site, dev, ownFoldersOf(dev))).toEqual([]);
  });

  it("sends neither a folder nor a flag to go back to the site's", () => {
    const dev = env([mount("/posts/", "garden-club/posts-dev", false)]);
    const saves = folderSaves(site, dev, { "/posts/": undefined });
    expect(saves).toEqual([{ prefix: "/posts/", scope: "", scope_id: "", folder: "" }]);
    expect(servesNotice(site, dev, saves)).toBe("Saved. /posts/ in dev now serves pages.");
  });

  it("says nothing of a folder served the same way as before", () => {
    const dev = env([]);
    const saves = folderSaves(site, dev, { "/posts/": { scope: "global", scopeID: "", folder: "garden-club/posts-dev/", pages: true } });
    expect(saves).toEqual([{ prefix: "/posts/", scope: "global", scope_id: "", folder: "garden-club/posts-dev", content: true }]);
    expect(servesNotice(site, dev, saves)).toBe("");
  });

  it("reads how a folder is served off an approval", () => {
    expect(folderChanges("/posts/ from global:a to global:a as files")).toEqual([{ prefix: "/posts/", from: "global:a", to: "global:a as files" }]);
  });
});
