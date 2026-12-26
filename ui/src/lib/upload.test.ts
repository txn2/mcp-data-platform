import { describe, expect, it } from "vitest";

import { addTo, groupsOf, progressOf, sayFile, sayResult, sayRules, settle, whyRefused, willGo, type UploadFile, type UploadRules } from "./upload";

const GB = 1024 ** 3;
const RULES: UploadRules = {
  maxSize: GB,
  maxCount: 5000,
  there: ["Photo.jpg", "notes-for-lena.txt"],
  taken: ["new", "both", "skip"],
  tidy: (n) => n.toLowerCase().replace(/ /g, "-"),
  sign: (n) => `-${n}`,
};
let last = 0;
const add = (names: [string, number][], rules = RULES, files: UploadFile[] = []) => addTo(files, names.map(([name, size]) => ({ name, size })), rules, () => `f${++last}`);
const say = (f: UploadFile | undefined) => sayFile(f!, { versions: true }).text;

describe("what may be added", () => {
  it("is said before a file is chosen", () => {
    expect(sayRules(RULES)).toBe("Up to 5,000 files, up to 1 GB each.");
    expect(sayRules({ maxSize: 1024, maxCount: 1, endingsSay: "a .pem or .crt file" })).toBe("A .pem or .crt file. At most 1 KB.");
  });

  it("refuses what is too large or of another kind, and takes an empty file", () => {
    const form = { ...RULES, endings: ["jpg"], endingsSay: "photos" };
    expect(whyRefused({ name: "a.docx", size: 1 }, form)).toBe("Only photos can be added here");
    expect(whyRefused({ name: "a.jpg", size: GB + 1 }, form)).toBe("This file is larger than 1 GB");
    expect(whyRefused({ name: "a.jpg", size: 0 }, form)).toBe("");
  });

  it("counts what does not fit in one go, without the refused ones", () => {
    const { files, over } = add([["big", GB + 1], ["a", 1], ["b", 1], ["c", 1]], { ...RULES, maxCount: 2 });
    expect([files.length, over]).toEqual([3, 1]);
  });

  it("does not add the same file twice", () => {
    const { files } = add([["a.jpg", 5]]);
    expect(add([["a.jpg", 5]], RULES, files).files).toHaveLength(1);
  });
});

describe("a name that is taken", () => {
  it("becomes the new version until a person chooses", () => {
    const [f] = add([["Photo.jpg", 9]]).files;
    expect(f).toMatchObject({ clash: true, twice: false, take: "new", as: "photo.jpg" });
    expect(say(f)).toBe("9 B. photo.jpg already exists");
  });

  it("gets the first free number when both are kept", () => {
    const rules = { ...RULES, there: ["photo.jpg", "photo-2.jpg"] };
    const { files } = add([["photo.jpg", 9]], rules);
    const [f] = settle([{ ...files[0]!, take: "both", chosen: true }], rules);
    expect(f!.as).toBe("photo-3.jpg");
    expect(say(f)).toBe("9 B. Will be named photo-3.jpg");
  });

  it("numbers a second one on the list, and never makes it a version of the first", () => {
    const { files } = add([["a.jpg", 1], ["A.jpg", 2]], { ...RULES, there: [] });
    expect(files.map((f) => [f.as, f.twice])).toEqual([["a.jpg", false], ["a-2.jpg", true]]);
    expect(say(files[1])).toBe("2 B. This name is on the list twice. Will be named a-2.jpg");
  });

  it("leaves a second one out where both cannot be kept", () => {
    const { files } = add([["a.jpg", 1], ["a.jpg", 2]], { ...RULES, there: [], taken: ["new", "skip"] });
    expect(files[1]).toMatchObject({ take: "skip" });
    expect(files.filter(willGo)).toHaveLength(1);
    expect(say(files[1])).toBe("2 B. Skipped, because it is on the list twice");
  });

  it("is free again when the one before it is left out", () => {
    const { files } = add([["a.jpg", 1], ["a.jpg", 2]], { ...RULES, there: [] });
    expect(settle(files.slice(1), { ...RULES, there: [] })[0]).toMatchObject({ clash: false, as: "a.jpg" });
  });

  it("never gives two files one name", () => {
    const { files } = add([["photo.jpg", 1], ["photo.jpg", 2], ["photo-2.jpg", 3], ["photo.jpg", 4]]);
    const kept = settle(files.map((f) => ({ ...f, take: "both" as const, chosen: true })), RULES);
    const names = kept.map((f) => f.as);
    expect(new Set(names).size).toBe(4);
    expect(names).not.toContain("photo.jpg");
  });
});

describe("what is said", () => {
  it("names a tidied name before it is uploaded", () => {
    expect(say(add([["Shop List.csv", 0]]).files[0])).toBe("Empty, 0 bytes. Will be named shop-list.csv");
  });

  it("follows a file to its end", () => {
    const [f] = add([["b.csv", 2048]]).files;
    expect(say({ ...f!, state: "sending", share: 0.5 })).toBe("1 KB of 2 KB");
    expect(say({ ...f!, state: "waiting" })).toBe("Waiting, 2 KB");
    expect(say({ ...f!, state: "done" })).toBe("Added");
    expect(say({ ...f!, state: "done", clash: true, take: "new" })).toBe("Added as the new version");
    expect(sayFile({ ...f!, state: "done", clash: true, take: "new" }).text).toBe("Replaced");
    expect(sayFile({ ...f!, state: "failed", why: "The connection was lost" })).toEqual({ text: "The connection was lost", tone: "bad" });
  });

  it("puts what needs a person first", () => {
    const { files } = add([["photo.jpg", 1], ["ok.jpg", 1], ["big.mp4", 2 * GB]]);
    expect(groupsOf(files, {}).map((g) => [g.title, g.files.map((f) => f.name)])).toEqual([["Not uploaded yet", ["photo.jpg", "big.mp4"]], ["Ready to upload", ["ok.jpg"]]]);
  });

  it("sums up what arrived and what did not", () => {
    const { files } = add([["photo.jpg", 10], ["ok.jpg", 10], ["c.jpg", 10], ["d.jpg", 10]]);
    const end = files.map((f, i): UploadFile => ({ ...f, state: (["done", "done", "failed", "stopped"] as const)[i]! }));
    expect(sayResult(end, { versions: true })).toEqual({ title: "1 file added, 1 updated to a new version.", rest: "1 could not be uploaded. 1 canceled.", bad: true });
    expect(sayResult(end, { form: true })).toEqual({ title: "Your form has not been sent yet.", rest: "2 files are missing.", bad: true });
    expect(progressOf(end)).toEqual({ done: 2, of: 2, bytes: 20, ofBytes: 20 });
  });
});
