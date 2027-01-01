import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { MarkdownEditor } from "@/components/MarkdownEditor";
import { CommentFiles } from "@/components/discussion/Files";
import { CommentBody } from "@/components/feedback/CommentBody";
import { endProjects, serveProjects, showProjects } from "@/test/projects";
import { MarkdownRenderer } from "./MarkdownRenderer";

// Pictures in a text (#3731, #3755): of a comment, a work item and an epic.

vi.mock("@/components/renderers/MermaidBlock", () => ({ default: ({ content }: { content: string }) => <figure>{content}</figure> }));

// CodeMirror brings the cursor into view, and jsdom lays nothing out.
Range.prototype.getClientRects = () => [] as unknown as DOMRectList;

afterEach(cleanup);

const DOOR = "![The front door](mcp:resource:file-door-1)";
const AT = "/api/v1/resources/file-door-1/content";
const DIAGRAM = '```mermaid\nflowchart LR\nA["<img src=https://pictures.example.com/a.png>"] --> B\n```';

describe.each([
  ["a comment", (text: string) => <QueryClientProvider client={new QueryClient()}><CommentBody body={text} /></QueryClientProvider>],
  ["a description", (text: string) => <MarkdownRenderer content={text} bare asks />],
])("a picture in %s", (_, drawing) => {
  it("is drawn at its place, and opens its file", () => {
    const { container } = render(drawing(`Go in here:\n\n${DOOR}\n\nThen left.`));
    const picture = screen.getByRole("img", { name: "The front door" });
    expect(picture).toHaveAttribute("src", AT);
    expect(screen.getByRole("link", { name: "Open The front door" }).getAttribute("href")).toMatch(/\/resources\/file-door-1$/);
    expect(container.textContent).toMatch(/Go in here:\s*Then left\./);
  });

  it("is its words for a reader who may not open the file", () => {
    const { container } = render(drawing(DOOR));
    fireEvent.error(screen.getByRole("img"));
    expect(container.querySelector("img, a")).toBeNull();
    expect(container.textContent?.trim()).toBe("The front door");
  });

  it("is not loaded from another host until the reader asks", () => {
    const { container } = render(drawing("![The desk](https://pictures.example.com/desk.png)"));
    expect(container.querySelector("img")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Load the picture from pictures.example.com: The desk" }));
    expect(container.querySelector("img")).toHaveAttribute("referrerpolicy", "no-referrer");
  });

  it("is a file or nothing: no other thing of the platform, and no path out of its place", () => {
    const { container } = render(drawing("![a](mcp:asset:x1) ![b](mcp:resource:../../admin) ![c](javascript:alert(1))"));
    expect(container.querySelector("img, a, button")).toBeNull();
    expect(container.textContent?.trim()).toBe("a b c");
  });

  it("is not loaded by a diagram either", async () => {
    render(drawing(DIAGRAM));
    expect(screen.queryByRole("figure")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Load the diagram, with pictures from elsewhere" }));
    expect(await screen.findByRole("figure")).toBeInTheDocument();
  });
});

describe("the text of a page that does not ask", () => {
  it("draws a picture of Resources and loads others as before", () => {
    render(<MarkdownRenderer content={`${DOOR}\n\n![The desk](https://pictures.example.com/desk.png)`} bare />);
    expect(screen.getAllByRole("img").map((i) => i.getAttribute("src"))).toEqual([AT, "https://pictures.example.com/desk.png"]);
  });
});

describe("the editor of a description", () => {
  it("shows its pictures in the preview as they will read", () => {
    render(<MarkdownEditor value={`${DOOR}\n\n![x](https://pictures.example.com/x.png)`} onChange={() => {}} label="Text" asks />);
    fireEvent.click(screen.getByRole("radio", { name: "Preview" }));
    const shown = within(screen.getByRole("region", { name: "Preview" }));
    expect(shown.getAllByRole("img").map((i) => i.getAttribute("src"))).toEqual([AT]);
    expect(shown.getByRole("button", { name: /Load the picture from pictures\.example\.com/ })).toBeInTheDocument();
  });
});

describe("a file that came with a comment", () => {
  const file = (name: string, mime_type: string) => ({ resource_id: "file-1", name, mime_type, size_bytes: 10, added_by: "", added_at: "" });
  it.each([
    ["Shelf plan", "image/png", true], ["Shelf plan.png", "application/octet-stream", true], ["photo.png", "application/pdf", false], ["Prices.pdf", "application/pdf", false], ["Prices", "application/pdf", false], ["photo", "image/heic", false],
  ])("%s of type %s is drawn: %s", (name, type, drawn) => {
    render(<CommentFiles files={[file(name, type)]} placed={new Set()} />);
    expect(screen.queryAllByRole("img", { name })).toHaveLength(drawn ? 1 : 0);
    expect(screen.getByRole("link", { name: `Open ${name}` })).toBeInTheDocument();
  });
});

describe("the page of a work item and of an epic", () => {
  beforeEach(() => localStorage.clear());
  afterEach(endProjects);

  it.each(["WEB-23", "WEB-2"])("%s draws the picture its text names", async (ref) => {
    serveProjects();
    const at = `/api/v1/portal/projects/prj_web/work/${ref}`;
    const { version } = await (await fetch(at)).json();
    expect((await fetch(at, { method: "PATCH", headers: { "Content-Type": "application/json" }, body: JSON.stringify({ text: DOOR, base_version: version }) })).ok).toBe(true);
    showProjects(`/projects/prj_web/work/${ref}`);
    const about = within(await screen.findByRole("region", { name: "Description" }));
    expect(await about.findByRole("img", { name: "The front door" })).toHaveAttribute("src", AT);
  });
});
