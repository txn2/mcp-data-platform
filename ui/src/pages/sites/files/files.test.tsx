import { fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { useToastState } from "@/lib/toast";
import { findSite, newest, PRIYA, publish } from "@/mocks/data/siteStore";
import { act, at, begin, changes, end, fill, menu, open, press, reads, said } from "../testSite";

vi.mock("@/components/SourceEditor", () => ({
  SourceEditor: ({ content, onChange, readOnly, onSave }: { content: string; onChange: (text: string) => void; readOnly: boolean; onSave: () => void }) => (
    <textarea aria-label="The text" value={content} readOnly={readOnly} onChange={(e) => onChange(e.target.value)} onKeyDown={(e) => e.key === "s" && e.ctrlKey && onSave()} />
  ),
}));

beforeEach(() => begin());
afterEach(end);

const files = () => Object.keys(newest(findSite("marketing")!)!.files);
const editor = () => screen.findByLabelText("The text");
const write = async (text: string) => fireEvent.change(await editor(), { target: { value: text } });

describe("the files of dev", () => {
  it("opens a folder by its address, and searches all of them", async () => {
    open("/sites/marketing/files?folder=news%2F");
    const [first] = files().filter((f) => f.startsWith("news/")).sort();
    expect(await screen.findByRole("link", { name: new RegExp(`^${first!.slice(5)}`) })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: /^index\.html/ })).toBeNull();
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "hero" } });
    expect(await screen.findByRole("link", { name: /hero\.png/ })).toBeInTheDocument();
    expect(at()).toContain("q=hero");
  });

  it("says when the folder of a link is gone", async () => {
    open("/sites/marketing/files?folder=nothing%2F");
    expect(await screen.findByText("This folder has no files")).toBeInTheDocument();
    await press("Go to top folder");
    expect(await screen.findByRole("link", { name: /^index\.html/ })).toBeInTheDocument();
  });

  it("says when the preview is not the whole page", async () => {
    open("/sites/marketing/file/index.html", http.post("*/sites/marketing/files/preview", () => HttpResponse.json({ page: { path: "index.html", address: "/" }, html: "<p>x</p>", left_out: 2, failures: [] })));
    await reads("2 files of this page are not included in the preview.");
  });

  it("deletes a page after saying who uses it, and gives it back", async () => {
    open("/sites/marketing/files");
    await menu("More actions for contact.html", "Delete…");
    await screen.findByRole("dialog", { name: /contact\.html/ });
    await reads(/use/);
    await act(/^Delete/);
    await waitFor(() => expect(files()).not.toContain("contact.html"));
    expect(newest(findSite("marketing")!)!.number).toBe(43);
    expect(said()).toBe("“contact.html” deleted");
  });

  it("renames a page and keeps its old address working", async () => {
    const sent = open("/sites/marketing/files");
    await menu("More actions for contact.html", "Rename or move…");
    const redirect = await screen.findByRole("checkbox", { name: /^Redirect the old address/ });
    expect(redirect).toBeChecked();
    await fill(/^Name/, "touch.html");
    await act("Save");
    await waitFor(() => expect(files()).toContain("touch.html"));
    expect(files()).not.toContain("contact.html");
    expect(changes(sent)[0]?.body).toMatchObject({ redirect: true });
  });

  it("replaces a file, and gives the one before back", async () => {
    const before = newest(findSite("marketing")!)!.number;
    open("/sites/marketing/files");
    await menu("More actions for contact.html", "Replace…");
    const window = await screen.findByRole("dialog", { name: /contact\.html/ });
    fireEvent.change(window.querySelector("input[type=file]")!, { target: { files: [new File(["<h1>New</h1>"], "new.html", { type: "text/html" })] } });
    await act("Replace file");
    await waitFor(() => expect(newest(findSite("marketing")!)!.number).toBe(before + 1));
    await waitFor(() => expect(said()).toBe(`“contact.html” replaced. dev now has release ${before + 1}`));
    useToastState.getState().shown!.undo!();
    await waitFor(() => expect(newest(findSite("marketing")!)!.number).toBe(before));
  });

  it("says that somebody published meanwhile, and saves on top of it only after a second press", async () => {
    open("/sites/marketing/files");
    await menu("More actions for contact.html", "Rename or move…");
    await fill(/^Name/, "touch.html");
    const s = findSite("marketing")!;
    publish(s, { ...newest(s)!.files }, "Meanwhile", { by: PRIYA });
    await act("Save");
    await reads("Priya Patel published release 43 while this window was open.");
    expect(files()).not.toContain("touch.html");
    await act("Save");
    await waitFor(() => expect(files()).toContain("touch.html"));
    expect(newest(s)!.number).toBe(44);
  });

  it("shows somebody who may only open the site no way to change a file", async () => {
    begin(false);
    open("/sites/staff-handbook/files");
    await reads(/This page is available to people who can manage this site/);
    expect(screen.queryByRole("button", { name: /^New file|^Upload/ })).toBeNull();
  });
});

describe("changing a file", () => {
  it("saves into dev after showing what changed, and offers to promote", async () => {
    const sent = open("/sites/marketing/file/index.html");
    const before = (await editor()) as HTMLTextAreaElement;
    expect(screen.getByRole("button", { name: "Save…" })).toBeDisabled();
    await write(`${before.value}\n<p>New line</p>`);
    await press("Save…");
    await screen.findByRole("dialog", { name: "Save “index.html”" });
    await reads("The change is published to dev. Visitors do not see it yet.");
    await fill("What changed", "One more line");
    await act("Save");
    expect(await screen.findByText("Release 43 was saved to dev.")).toBeInTheDocument();
    expect(changes(sent).find((s) => s.method === "PUT")?.path).toMatch(/\/sites\/marketing\/file/);
    expect(newest(findSite("marketing")!)!.files["index.html"]!.text).toContain("New line");
    expect(screen.getByRole("button", { name: "Promote to stage…" })).toBeInTheDocument();
  });

  it("opens Save with the keyboard", async () => {
    open("/sites/marketing/file/index.html");
    await write("<h1>Hi</h1>");
    fireEvent.keyDown(await editor(), { key: "s", ctrlKey: true });
    expect(await screen.findByRole("dialog", { name: "Save “index.html”" })).toBeInTheDocument();
  });

  it("keeps the text when somebody else saved first, and combines both", async () => {
    open("/sites/marketing/file/index.html");
    const before = ((await editor()) as HTMLTextAreaElement).value;
    await write(`${before}\nmine at the end`);
    const s = findSite("marketing")!;
    const old = newest(s)!.files;
    publish(s, { ...old, "index.html": { ...old["index.html"]!, text: `theirs at the start\n${before}`, sha: "another" } }, "Theirs", { by: PRIYA });
    await press("Save…");
    await act("Save");
    await screen.findByText(/changed this file/);
    expect((await editor() as HTMLTextAreaElement).value).toContain("mine at the end");
    await press("Merge…");
    await act("Use merged text");
    await waitFor(async () => expect((await editor() as HTMLTextAreaElement).value).toBe(`theirs at the start\n${before}\nmine at the end`));
  });

  it("asks before the changes are thrown away", async () => {
    open("/sites/marketing/file/index.html");
    const before = ((await editor()) as HTMLTextAreaElement).value;
    await write("gone");
    await press("Discard");
    await press("Discard changes");
    await waitFor(async () => expect(await editor()).toHaveValue(before));
  });

  it("creates a new file with its name in the folder it belongs to", async () => {
    open("/sites/marketing/newfile/news%2Fsummer.html");
    expect(await screen.findByText("New file, not saved yet")).toBeInTheDocument();
    await write("<h1>Summer</h1>");
    await press("Save…");
    await act("Save");
    await waitFor(() => expect(files()).toContain("news/summer.html"));
    await waitFor(() => expect(at()).toBe("/sites/marketing/file/news%2Fsummer.html"));
  });

  it("frames what a file shows without any right", async () => {
    open("/sites/marketing/file/index.html");
    await editor();
    for (const frame of document.querySelectorAll("iframe")) expect(frame.getAttribute("sandbox")).toBe("");
  });

  it("says that a file is not there", async () => {
    open("/sites/marketing/file/missing.html");
    expect(await screen.findByText("File not found")).toBeInTheDocument();
  });
});
