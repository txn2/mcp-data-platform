import { act, createEvent, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { keepDraft, readDraft } from "@/lib/drafts";
import { trashed } from "@/mocks/data/fileStore";
import { fileHandlers } from "@/mocks/handlers/files";
import { fileListHandlers } from "@/mocks/handlers/fileLists";
import { button, endProjects, menu, said, serveProjects, showProjects } from "@/test/projects";
import { SentFiles } from "@/test/sentFiles";
import { forget, MOST_FILES, ownNames, pastedName, stillThere, uploadForm } from "./attachments";

// Files in a discussion (#3595), against the mock portal's routes.

const ITEM = "/projects/prj_web/work/WEB-23";
const PAGE = "kp_wi_23";
const text = (name: string, says = `about ${name}`) => new File([says], name, { type: "text/plain" });

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("XMLHttpRequest", SentFiles);
});
afterEach(() => {
  endProjects();
  trashed.clear();
  vi.unstubAllGlobals();
});

const field = () => screen.findByTestId("message-field");
const box = () => screen.findByRole("textbox", { name: "Write a comment" });
const waiting = async () => within(await screen.findByRole("list", { name: "Attached files" }));
const open = async (...first: Parameters<typeof serveProjects>) => {
  const sent = serveProjects(...first, ...fileHandlers, ...fileListHandlers);
  showProjects(ITEM);
  // The box takes files once the project's side of the discussion is known.
  await waitFor(() => expect(sent.some((r) => r.path.includes("/of-page/files"))).toBe(true));
  await screen.findAllByText(/^Files/);
  return sent;
};
const drop = async (...files: File[]) => {
  const over = createEvent.drop(await field());
  Object.defineProperty(over, "dataTransfer", { value: { types: ["Files"], files, items: files.map((f) => ({ kind: "file", getAsFile: () => f, webkitGetAsEntry: () => null })) } });
  fireEvent(await field(), over);
};
const posted = (sent: { method: string; path: string; body: unknown }[]) => sent.find((r) => r.method === "POST" && r.path.endsWith("/threads"))?.body as { attachments?: string[]; body: string };

describe("attaching", () => {
  it("takes a file dropped on the box, uploads it at once, and posts it with the comment", async () => {
    const sent = await open();
    await drop(text("hours.txt"));
    expect(await (await waiting()).findByRole("button", { name: "Take hours.txt out" })).toBeInTheDocument();
    await waitFor(async () => expect(await button("Comment")).toBeEnabled());
    expect(sent.some((r) => r.method === "POST" && r.path === "/api/v1/resources")).toBe(true);
    fireEvent.click(await button("Comment"));
    const link = await screen.findByRole("link", { name: "Open hours.txt" });
    expect(link).toHaveTextContent(/Text|text/);
    expect(link.getAttribute("href")).toMatch(/\/resources\/file-new-\d+$/);
    expect(posted(sent).attachments).toEqual([expect.stringMatching(/^file-new-\d+$/)]);
    await waitFor(() => expect(said()).toBe("1 file kept in Resources, in discussions/web-23"));
    expect(await screen.findByText("Files 1")).toBeInTheDocument();
  });

  it("takes files by the button, as many as were chosen", async () => {
    await open();
    fireEvent.change(await box(), { target: { value: "Two files" } });
    fireEvent.change(await screen.findByLabelText("Files to attach"), { target: { files: [text("one.txt"), text("two.txt")] } });
    expect(await (await waiting()).findByRole("button", { name: "Take one.txt out" })).toBeInTheDocument();
    expect(await (await waiting()).findByRole("button", { name: "Take two.txt out" })).toBeInTheDocument();
  });

  it("takes a pasted picture under a name of its own, and leaves pasted text alone", async () => {
    await open();
    const picture = new File(["x"], "image.png", { type: "image/png" });
    fireEvent.paste(await box(), { clipboardData: { files: [picture], getData: () => "a cell" } });
    expect(screen.queryByRole("list", { name: "Attached files" })).toBeNull();
    fireEvent.paste(await box(), { clipboardData: { files: [picture], getData: () => "" } });
    // It stands in the text, where the cursor was, and not in a list under it.
    await waitFor(async () => expect((await box() as HTMLTextAreaElement).value).toMatch(/^!\[picture-\d{4}-\d{2}-\d{2}-\d{6}\.png\]\(mcp:resource:[\w-]+\)\s*$/));
    expect(screen.queryByRole("list", { name: "Attached files" })).toBeNull();
    await waitFor(async () => expect(await button("Comment")).toBeEnabled());
    fireEvent.click(await button("Comment"));
    expect(await screen.findByRole("img", { name: /^picture-/ })).toBeInTheDocument();
  });

  it("takes the place of a picture out of the text with its upload", async () => {
    await open(http.post("*/api/v1/resources", () => HttpResponse.json({ detail: "The file could not be read." }, { status: 422 })));
    fireEvent.change(await box(), { target: { value: "Look" } });
    fireEvent.paste(await box(), { clipboardData: { files: [new File(["x"], "desk.png", { type: "image/png" })], getData: () => "" } });
    expect((await box() as HTMLTextAreaElement).value).toContain("![Uploading desk.png…]()");
    fireEvent.click(await (await waiting()).findByRole("button", { name: "Take desk.png out" }));
    expect((await box() as HTMLTextAreaElement).value.trim()).toBe("Look");
  });

  it("attaches a file the project has as it is, without an upload", async () => {
    const files = [{ id: "file-plan", name: "The plan", filename: "plan.pdf", path: "papers", size_bytes: 2048 }];
    const sent = await open(http.get("*/api/v1/portal/resources/list", () => HttpResponse.json({ items: files, total: 1 })));
    fireEvent.change(await box(), { target: { value: "See this" } });
    await menu("Attach", /^From Resources/);
    const sheet = within(await screen.findByRole("dialog", { name: "Attach from Resources" }));
    fireEvent.click(await sheet.findByRole("combobox"));
    fireEvent.click(await screen.findByRole("option", { name: /The plan/ }));
    fireEvent.click(sheet.getByRole("button", { name: "Attach" }));
    expect(await (await waiting()).findByText(/from Resources/)).toBeInTheDocument();
    expect(sent.find((r) => r.path.includes("/resources/list"))?.path).toContain("library=project%3Aprj_web");
    fireEvent.click(await button("Comment"));
    await waitFor(() => expect(posted(sent)?.attachments).toEqual(["file-plan"]));
    expect(sent.some((r) => r.method === "POST" && r.path === "/api/v1/resources")).toBe(false);
  });

  it("says why a file was not taken, keeps the text, and posts once the file is out", async () => {
    await open();
    fireEvent.change(await box(), { target: { value: "My long text" } });
    await drop(text("infected.txt"));
    expect(await screen.findByText(/The file scanner found something in this file/)).toBeInTheDocument();
    expect(await box()).toHaveValue("My long text");
    expect(await button("Comment")).toBeDisabled();
    fireEvent.click(await button("Take infected.txt out"));
    expect(await button("Comment")).toBeEnabled();
  });

  it("deletes an uploaded file that is taken out again, and keeps the others with the draft", async () => {
    const sent = await open();
    await drop(text("keep.txt"), text("drop.txt"));
    await waitFor(() => expect(readDraft<{ files: unknown[] }>(`comment-new:${PAGE}`)?.value.files).toHaveLength(2));
    fireEvent.click(await button("Take drop.txt out"));
    await waitFor(() => expect(sent.filter((r) => r.method === "DELETE").map((r) => r.path)).toEqual([expect.stringMatching(/^\/api\/v1\/resources\/file-new-\d+$/)]));
    endProjects();
    await open();
    expect(await (await waiting()).findByRole("button", { name: "Take keep.txt out" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Take drop.txt out" })).toBeNull();
  });
});

describe("a picture in the text", () => {
  const picture = (says: string, name = "desk.png") => new File([says], name, { type: "image/png" });
  const written = async () => (await box() as HTMLTextAreaElement).value;
  /** Keeps a message as the page before left it. */
  const kept = (draft: object) => {
    serveProjects();
    keepDraft(`comment-new:${PAGE}`, draft);
  };
  /** Answers uploads in the order a test lets them go: up-1, up-2. */
  const uploads = () => {
    const arrive: Record<string, () => void> = {};
    let n = 0;
    const handler = http.post("*/api/v1/resources", async () => {
      const id = `up-${++n}`;
      await new Promise<void>((go) => { arrive[id] = go; });
      return HttpResponse.json({ id, outcome: "created" }, { status: 201 });
    });
    return { arrive, handler };
  };

  it("has a place for each upload, also for two of one name, whichever arrives first", async () => {
    const { arrive, handler } = uploads();
    await open(handler);
    await drop(picture("one"), picture("two"));
    expect(await written()).toBe("![Uploading desk.png…]()\n\n![Uploading desk-2.png…]()\n\n");
    await waitFor(() => expect(Object.keys(arrive)).toEqual(["up-1", "up-2"]));
    arrive["up-2"]!();
    await waitFor(async () => expect(await written()).toBe("![Uploading desk.png…]()\n\n![desk-2.png](mcp:resource:up-2)\n\n"));
    expect(await button("Comment")).toBeDisabled();
    fireEvent.click(await (await waiting()).findByRole("button", { name: "Take desk.png out" }));
    expect(await written(), "the one that is taken out is the one that was still on its way").toBe("![desk-2.png](mcp:resource:up-2)\n\n");
    expect(await button("Comment")).toBeEnabled();
  });

  it("takes its place in a text that was typed while it arrived", async () => {
    const { arrive, handler } = uploads();
    await open(handler);
    await drop(picture("one"));
    const before = await written();
    await waitFor(() => expect(Object.keys(arrive)).toEqual(["up-1"]));
    arrive["up-1"]!();
    await waitFor(async () => expect(await written()).toBe("![desk.png](mcp:resource:up-1)\n\n"));
    // The box had not been drawn again when the key was pressed.
    fireEvent.change(await box(), { target: { value: `${before}See` } });
    expect(await written()).toBe("![desk.png](mcp:resource:up-1)\n\nSee");
    expect(await button("Comment")).toBeEnabled();
  });

  it("is another one than the next that is pasted in the same second", async () => {
    await open();
    const paste = async () => fireEvent.paste(await box(), { clipboardData: { files: [picture("a", "image.png"), picture("b", "image.png")], getData: () => "" } });
    await paste();
    await paste();
    await waitFor(async () => expect((await written()).match(/!\[picture-[\w-]+\.png\]\(mcp:resource:[\w-]+\)/g)).toHaveLength(4));
    const [names, ids] = [/\[(.*?)\]/g, /resource:([\w-]+)/g].map((r) => [...document.querySelector("textarea")!.value.matchAll(r)].map((m) => m[1]));
    expect(new Set(names).size).toBe(4);
    expect(new Set(ids).size).toBe(4);
  });

  it("has no place where it is not taken: too large, or one too many", async () => {
    await open();
    await drop(Object.defineProperty(picture("x", "poster.png"), "size", { value: 2 ** 50 }));
    expect(await screen.findByText(/This file is larger than/)).toBeInTheDocument();
    expect(await written()).toBe("");
    fireEvent.click(await button("Take poster.png out"));
    const { handler } = uploads();
    endProjects();
    await open(handler);
    await drop(...Array.from({ length: MOST_FILES + 2 }, (_, i) => picture("x", `${i + 1}.png`)));
    expect(await screen.findByText("A comment takes at most 20 files. The others were left out.")).toBeInTheDocument();
    expect((await written()).match(/Uploading/g)).toHaveLength(MOST_FILES);
    expect(await written()).not.toContain("21.png");
  });

  it("is not posted while the text waits for one that nothing uploads", async () => {
    const sent = await open();
    fireEvent.change(await box(), { target: { value: "Look ![Uploading desk.png…]()" } });
    expect(await screen.findByText("The text waits for a picture that is not being uploaded.")).toBeInTheDocument();
    expect(await button("Comment")).toBeDisabled();
    fireEvent.keyDown(await box(), { key: "Enter", ctrlKey: true });
    fireEvent.click(await button("Take it out of the text"));
    expect(await written()).toBe("Look ");
    expect(await button("Comment")).toBeEnabled();
    expect(posted(sent)).toBeUndefined();
  });

  it("leaves a kept text once it was deleted, and the writer is told which", async () => {
    const [old, now] = [Date.now() - 21 * 3_600_000, Date.now()];
    kept({ text: "One\n\n![desk.png](mcp:resource:old)\n\nTwo\n\n![shop.png](mcp:resource:new)", files: [{ id: "old", name: "desk.png", size: 1, at: old }, { id: "plan", name: "plan.pdf", size: 1, at: old }, { id: "new", name: "shop.png", size: 1, at: now }] });
    const told = "desk.png and plan.pdf were uploaded too long ago and are no longer there. Add them again.";
    const sent = await open();
    expect(await written()).toBe("One\n\nTwo\n\n![shop.png](mcp:resource:new)");
    expect(await screen.findByText(told)).toBeInTheDocument();
    // It is still said when the page is opened again.
    endProjects();
    await open();
    fireEvent.click(await button("Hide"));
    expect(screen.queryByText(told)).toBeNull();
    fireEvent.click(await button("Comment"));
    await waitFor(() => expect(readDraft(`comment-new:${PAGE}`)).toBeNull());
    expect(sent.filter((r) => r.method === "DELETE")).toEqual([]);
  });

  const chooseShop = async () => {
    await menu("Attach", /^From Resources/);
    const sheet = within(await screen.findByRole("dialog", { name: "Attach from Resources" }));
    fireEvent.click(await sheet.findByRole("combobox"));
    fireEvent.click(await screen.findByRole("option", { name: /The shop/ }));
    fireEvent.click(sheet.getByRole("button", { name: "Attach" }));
  };
  const shop = http.get("*/api/v1/portal/resources/list", () => HttpResponse.json({ items: [{ id: "file-shop", name: "The shop", filename: "shop.png", path: "papers", size_bytes: 2048 }], total: 1 }));

  it("from Resources goes where the cursor is", async () => {
    await open(shop);
    fireEvent.change(await box(), { target: { value: "Before after" } });
    (await box() as HTMLTextAreaElement).setSelectionRange(6, 6);
    await chooseShop();
    await waitFor(async () => expect(await written()).toBe("Before\n\n![shop.png](mcp:resource:file-shop)\n\nafter"));
  });

  it("from Resources is left out, and said to be, where the message has 20 files", async () => {
    kept({ text: "Full", files: Array.from({ length: MOST_FILES }, (_, i) => ({ id: `lib-${i}`, name: `${i}.txt`, size: 1, at: 0, library: true })) });
    await open(shop);
    await chooseShop();
    expect(await screen.findByText("A comment takes at most 20 files. The others were left out.")).toBeInTheDocument();
    expect(await written()).toBe("Full");
  });
});

describe("a draft that is open in two tabs", () => {
  it("does not delete a file here that was posted in the other", async () => {
    const deleted: string[] = [];
    serveProjects(
      http.get("*/api/v1/portal/threads/of-page/files", () => HttpResponse.json({ files: [{ resource_id: "posted", name: "a" }], project_id: "p", folder: "f", work_key: "W", leads: false })),
      http.delete("*/api/v1/resources/:id", ({ params }) => { deleted.push(String(params.id)); return new HttpResponse(null, { status: 204 }); }),
    );
    const file = (id: string, library = false) => ({ id, name: id, size: 1, at: 0, library });
    await forget(PAGE, [file("posted"), file("alone"), file("lib", true)]);
    expect(deleted).toEqual(["alone"]);
  });
});

describe("the files of a comment", () => {
  const comment = (more: object) => http.get("*/api/v1/portal/threads/of-page", () => HttpResponse.json({
    items: [{ id: "t", kind: "comment", status: "open", events: [{ id: "e", thread_id: "t", event_type: "comment", author_email: "sarah.chen@example.com", body: "Look", created_at: "2026-12-20T10:00:00Z", ...more }, { id: "e2", thread_id: "t", event_type: "comment", author_email: "marcus.johnson@example.com", body: "I did", created_at: "2026-12-20T11:00:00Z" }] }],
    total: 1, all: 1, page: 1, per_page: 200,
  }));

  it("says that a file was deleted, or that the reader has no access, and links to neither", async () => {
    await open(comment({ files: [{ resource_id: "f1", name: "old.csv", unavailable: "deleted" }, { resource_id: "f2", unavailable: "no_access" }] }));
    expect(await screen.findByText("This file was deleted")).toBeInTheDocument();
    expect(screen.getByText("You do not have access to this file")).toBeInTheDocument();
    expect(within(screen.getByRole("list", { name: "Files" })).queryByRole("link")).toBeNull();
  });

  it("says before it is deleted that its file stays, and after", async () => {
    await open(comment({ files: [{ resource_id: "f1", name: "plan.csv", size_bytes: 10 }] }));
    fireEvent.keyDown((await screen.findAllByRole("button", { name: "More for this comment" }))[0]!, { key: "Enter" });
    fireEvent.click(screen.getByRole("menuitem", { name: "Delete…" }));
    expect(await screen.findByRole("dialog")).toHaveTextContent("Its file stays in the project’s Resources.");
    endProjects();
    await open(comment({ body: undefined, deleted_at: "2026-12-20T12:00:00Z", files_kept: 2 }));
    expect(await screen.findByText("This comment was deleted. Its files are still in Resources.")).toBeInTheDocument();
    await act(async () => undefined);
  });
});

describe("what is sent and kept", () => {
  it("puts the page before the file, which the server streams where it finds it", () => {
    expect([...uploadForm(PAGE, text("a.txt"), "a.txt").keys()]).toEqual(["discussion", "display_name", "file"]);
  });

  it("names a picture from the clipboard by the time, and any other file as it is called", () => {
    const now = new Date(2026, 11, 3, 14, 5, 9);
    expect(pastedName(new File([], "image.png"), now)).toBe("picture-2026-12-03-140509.png");
    expect(pastedName(new File([], "desk.jpg"), now)).toBe("desk.jpg");
  });

  it("gives no two uploads of a message one name, and leaves a file of the library out of that", () => {
    const picked = ["desk.png", "desk.png", "plan", "plan", "shop.png"].map((name) => ({ name, size: 1 }));
    const ready = [{ id: "a", name: "desk.png", size: 1, at: 0 }, { id: "b", name: "shop.png", size: 1, at: 0, library: true }];
    expect(ownNames(picked, { ready, moving: [] }).map((p) => p.name)).toEqual(["desk-2.png", "desk-3.png", "plan", "plan-2", "shop.png"]);
  });

  it("stops naming an uploaded file before the server deletes it, and never one of the library", () => {
    const hour = 3_600_000;
    const files = [{ id: "new", name: "a", size: 1, at: 0 }, { id: "lib", name: "b", size: 1, at: 0, library: true }];
    expect(stillThere(files, 19 * hour)).toHaveLength(2);
    expect(stillThere(files, 21 * hour).map((f) => f.id)).toEqual(["lib"]);
    expect(MOST_FILES).toBe(20);
  });
});
