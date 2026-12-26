import { zipSync, strToU8 } from "fflate";
import { describe, expect, it } from "vitest";

import type { BranchCheck } from "@/api/sites/branches";
import type { AddressCheck } from "@/api/sites/addresses";
import type { Picked } from "@/lib/upload";
import { asCSV, readList } from "./addresses/addressList";
import { stillOpen } from "./branches/openItems";
import { askOf, formOf, NEW_FORM } from "./capture/captureForm";
import { cleanPrefix, prefixProblem } from "./content/prefix";
import { csvOf } from "./csv";
import { messageFor } from "./domains/domainWords";
import { chosen, combine } from "./file/combine";
import { addressPath, cleanFolder, isTextFile, kindOf, nameProblem } from "./files/kinds";
import { readPicked, topFolder } from "./publish/localFiles";
import { asSentence, bareAddress, lineOf } from "./words";

const picked = (path: string, text = "x"): Picked => ({ path, name: path.split("/").pop()!, file: new File([text], path) }) as Picked;

describe("words", () => {
  it("starts a sentence with a capital, and leaves an email address alone", () => {
    expect(asSentence("the server is busy")).toBe("The server is busy");
    expect(asSentence("dana@example.com has no account")).toBe("dana@example.com has no account");
    expect(asSentence("")).toBe("");
  });
  it("reads the line of an address, also with something after it", () => {
    expect(lineOf("/sites/a/file/index.html?line=14#top")).toBe(14);
    expect(lineOf("/sites/a/file/index.html?line=abc")).toBe(0);
    expect(bareAddress("https://stores.example.com/")).toBe("stores.example.com");
  });
});

describe("a table for a spreadsheet", () => {
  it("does not let a spreadsheet run what strangers wrote", () => {
    expect(csvOf([["=1+1", "+a", "-a", "@a", "\ta", "plain"]])).toBe(`"'=1+1","'+a","'-a","'@a","'\ta","plain"`);
    expect(csvOf([['say "hi"', "a,b"], ["two\nlines"]])).toBe('"say ""hi""","a,b"\r\n"two\nlines"');
  });
  it("holds the redirect that was added a moment ago", () => {
    const check = { items: [{ address: "/old", result: "not_found", status: 404, similar: "/new" }] } as unknown as AddressCheck;
    expect(asCSV(check, { "/old": "/new" })).toContain('"/old","Not found","404","/new","/new"');
  });
});

describe("a pasted list of addresses", () => {
  it("counts each address once, and names the lines that are none", () => {
    expect(readList("/a\n /a \n# old ones\n\nhttps://example.com/b\nabout us")).toEqual({ addresses: 3, twice: 1, wrong: 1, full: true, sitemap: false });
  });
  it("reads a sitemap", () => {
    expect(readList("<urlset><url><loc> https://example.com/a </loc></url><url><loc>https://example.com/b</loc></url></urlset>")).toMatchObject({ addresses: 2, wrong: 0, sitemap: true });
  });
});

describe("files", () => {
  it("knows what a file is and where visitors find it", () => {
    expect([kindOf("_redirects").word, kindOf("_layouts/page.html").word, kindOf("a/b.WEBP").word, kindOf("LICENSE").word]).toEqual(["Redirects", "Page template", "Picture", "File"]);
    expect([addressPath("index.html"), addressPath("news/index.html"), addressPath("news/holidays.html"), addressPath("a.pdf")]).toEqual(["/", "/news/", "/news/holidays", "/a.pdf"]);
    expect([isTextFile("logo.svg"), isTextFile("photo.png"), isTextFile("css/site.css")]).toEqual([true, false, true]);
  });
  it("refuses names that a website cannot have", () => {
    for (const bad of ["../a.html", "a//b.html", ".env", "a/.git/config", "a\\b"]) expect(nameProblem(bad), bad).not.toBe("");
    for (const good of ["a.html", ".well-known/security.txt", "a/b.c/d.txt"]) expect(nameProblem(good), good).toBe("");
    expect(nameProblem("a".repeat(1025))).toMatch(/1,024/);
    expect(cleanFolder(" /News of today/ ")).toBe("News-of-today/");
    expect(cleanFolder("/")).toBe("");
  });
  it("says why a folder cannot be shown at an address", () => {
    expect(cleanPrefix("photos")).toBe("/photos/");
    expect(prefixProblem("photos", ["/news/"])).toBe("");
    for (const bad of ["/", "my photos", "/_layouts/", "/.well-known/", "/a/../b", "/news", "x".repeat(600)]) expect(prefixProblem(bad, ["/news/"]), bad).not.toBe("");
  });
});

describe("what is published from this computer", () => {
  it("takes the folder off that everything is in, and leaves what a computer adds", async () => {
    const read = await readPicked([picked("site/index.html", "hello"), picked("site/img/a.png"), picked("site/.DS_Store")]);
    expect(read.name).toBe("site");
    expect(read.files.map((f) => f.path)).toEqual(["index.html", "img/a.png"]);
    expect(read.files[0]).toMatchObject({ size: 5, sha256: "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824" });
    expect(topFolder(["a/b", "c"])).toBe("");
  });
  it("opens a .zip file, and says when it is damaged or empty", async () => {
    const zip = new File([zipSync({ "site/index.html": strToU8("hello") }) as BlobPart], "site.zip");
    expect(await readPicked([{ name: "site.zip", path: "site.zip", file: zip } as Picked])).toMatchObject({ name: "site.zip", zip: true, files: [{ path: "index.html" }] });
    await expect(readPicked([picked("broken.zip", "not a zip")])).rejects.toThrow("This .zip file could not be opened.");
    await expect(readPicked([picked("site/.DS_Store")])).rejects.toThrow("This folder is empty.");
  });
  it("does not read files that are too large", async () => {
    const limits = { max_release_files: 10, max_file_bytes: 3, max_release_bytes: 100 };
    expect((await readPicked([picked("a.txt", "four")], limits)).files[0]!.sha256).toBe("0".repeat(64));
  });
});

describe("two versions of one text", () => {
  const base = "one\ntwo\nthree\nfour";
  it("combines what only one of the two changed", () => {
    const c = combine(base, "ONE\ntwo\nthree\nfour", "one\ntwo\nthree\nfour\nfive");
    expect(c).toMatchObject({ settled: 2, clashes: [] });
    expect(chosen(c, [])).toBe("ONE\ntwo\nthree\nfour\nfive");
  });
  it("asks where both changed the same line", () => {
    const c = combine(base, "one\nmine\nthree\nfour", "one\ntheirs\nthree\nfour");
    expect(c.clashes).toEqual([{ at: 2, mine: ["mine"], theirs: ["theirs"] }]);
    expect(chosen(c, ["mine"])).toBe("one\nmine\nthree\nfour");
    expect(chosen(c, ["theirs"])).toBe("one\ntheirs\nthree\nfour");
    expect(chosen(c, ["both"])).toBe("one\nmine\ntheirs\nthree\nfour");
  });
});

describe("a branch before its release", () => {
  const check = {
    changes: [{ path: "a", here: "changed" }, { path: "b", here: "old" }, { path: "c", here: "same" }],
    missing_pages: [{ path: "/x" }, { path: "/y", chosen: "/z" }, { path: "/w", left_gone: true }],
  } as unknown as BranchCheck;
  it("counts only what is still open", () => {
    expect(stillOpen(check, [])).toBe("2 files from step 1 and 1 page from step 2");
    expect(stillOpen(check, ["a", "b"])).toBe("1 page from step 2");
    expect(stillOpen({ ...check, changes: [], missing_pages: [] }, [])).toBe("");
  });
});

describe("a picture of a page", () => {
  it("asks for what was chosen, and reads it back for another one", () => {
    const form = { ...NEW_FORM, path: "/news", screen: "all" as const, dark: true, of: "element" as const, element: "#menu", steps: [{ key: 0, kind: "fill" as const, selector: "#q", value: "store" }, { key: 1, kind: "click" as const, selector: "button", value: "" }] };
    const asked = askOf(form);
    expect(asked).toMatchObject({ path: "/news", sizes: ["phone", "tablet", "desktop"], clip_selector: "#menu", color_scheme: "dark", steps: [{ fill: "#q", value: "store" }, { click: "button" }] });
    expect(asked).not.toHaveProperty("size");
    expect(formOf({ asked })).toMatchObject({ screen: "all", dark: true, of: "element", element: "#menu", steps: form.steps });
  });
  it("sends a width and a height of its own", () => {
    expect(askOf({ ...NEW_FORM, screen: "width", width: 1024, height: null })).toMatchObject({ width: 1024, height: 800 });
  });
});

describe("the message for the person who manages the domains", () => {
  it("names each record in short and in full", () => {
    const text = messageFor({ hostname: "example.org", records: [{ type: "A", name: "@", zone: "example.org", value: "203.0.113.10" }] } as unknown as Parameters<typeof messageFor>[0]);
    expect(text).toContain("Please create this DNS record, so that example.org opens our website:");
    expect(text).toContain("Name: @ (in full: example.org)");
  });
});
