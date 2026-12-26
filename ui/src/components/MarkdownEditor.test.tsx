import { useState } from "react";
import { describe, it, expect, afterEach, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { EditorView } from "@codemirror/view";
import { MarkdownEditor } from "./MarkdownEditor";

// CodeMirror brings the cursor into view, and jsdom lays nothing out.
Range.prototype.getClientRects = () => [] as unknown as DOMRectList;

const search = vi.hoisted(() => ({ found: [] as { kind: string; id: string; name: string }[], looking: false, failed: false, retry: () => {} }));
vi.mock("@/lib/useLinkSearch", () => ({ useLinkSearch: () => search }));

afterEach(cleanup);

// The editing surface is CodeMirror's own element, not a React node, so the
// accessible name reaches it through the contentAttributes facet rather than a
// JSX attribute. These tests pin that wiring: the vocabulary description
// editors (#1200) name their editor this way, and every call site predating the
// prop leaves the editor unnamed.
describe("MarkdownEditor", () => {
  it("names the editing surface with the given label", () => {
    render(<MarkdownEditor value="## Included" onChange={() => {}} label="Term definition" />);

    const surface = screen.getByLabelText("Term definition");
    expect(surface).toHaveClass("cm-content");
  });

});

function Page({ start = "", ...rest }: { start?: string } & Partial<React.ComponentProps<typeof MarkdownEditor>>) {
  const [text, setText] = useState(start);
  return <><MarkdownEditor {...rest} value={text} onChange={setText} label="Page" /><output>{text}</output></>;
}
const press = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
const written = () => screen.getByText((_, el) => el?.tagName === "OUTPUT").textContent;
const view = () => EditorView.findFromDOM(screen.getByLabelText("Page"))!;
const select = (from: number, to = from) => act(() => view().dispatch({ selection: { anchor: from, head: to } }));

describe("writing", () => {
  it("marks the selected words, and undo takes it back in one step", () => {
    render(<Page start="Monday call" />);
    select(0, 6);
    press("Bold");
    expect(written()).toBe("**Monday** call");
    fireEvent.keyDown(screen.getByLabelText("Page"), { key: "z", ctrlKey: true });
    expect(written()).toBe("Monday call");
  });

  it("keeps the text and its undo while the preview shows", () => {
    render(<Page start="Monday" />);
    select(0, 6);
    press("Italic");
    fireEvent.click(screen.getByRole("radio", { name: "Preview" }));
    expect(within(screen.getByRole("region", { name: "Preview" })).getByText("Monday").tagName).toBe("EM");
    expect(screen.queryByRole("toolbar")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("radio", { name: "Write" }));
    fireEvent.keyDown(screen.getByLabelText("Page"), { key: "z", ctrlKey: true });
    expect(written()).toBe("Monday");
  });

  it("offers help for an empty text, and keeps it until it is closed", () => {
    render(<Page />);
    expect(screen.getByRole("button", { name: "Help" })).toHaveAttribute("aria-expanded", "true");
    press("Heading");
    expect(written()).toBe("## ");
    expect(screen.getByRole("button", { name: "Help" })).toHaveAttribute("aria-expanded", "true");
    press("Close help");
    expect(screen.getByRole("button", { name: "Help" })).toHaveAttribute("aria-expanded", "false");
  });

  it("does not open help over a text that arrives after the page", () => {
    const { rerender } = render(<MarkdownEditor label="Description" value="" onChange={() => {}} />);
    rerender(<MarkdownEditor label="Description" value="Loaded" onChange={() => {}} />);
    expect(screen.getByRole("button", { name: "Help" })).toHaveAttribute("aria-expanded", "false");
  });

  it("has one stop for Tab in its buttons, and the arrows go along them", () => {
    render(<Page start="a" />);
    const tools = within(screen.getByRole("toolbar", { name: "Formatting" })).getAllByRole("button");
    expect(tools.filter((b) => b.tabIndex === 0)).toHaveLength(1);
    act(() => tools[0]!.focus());
    fireEvent.keyDown(tools[0]!, { key: "ArrowLeft" });
    expect(screen.getByRole("button", { name: "Help" })).toHaveFocus();
  });

  it("shows only the text to someone who cannot change it", () => {
    render(<MarkdownEditor value="# Rules" onChange={() => {}} readOnly label="Page" />);
    expect(screen.getByRole("heading", { name: "Rules" })).toBeInTheDocument();
    expect(screen.queryByLabelText("Page")).not.toBeInTheDocument();
    expect(screen.queryByRole("button")).not.toBeInTheDocument();
  });

  it("has an Image button only where an image can be chosen", async () => {
    const { unmount } = render(<Page start="a" />);
    expect(screen.queryByRole("button", { name: "Image" })).not.toBeInTheDocument();
    unmount();
    render(<Page onPicture={() => Promise.resolve({ name: "Store map", address: "/map.png" })} />);
    press("Image");
    await waitFor(() => expect(written()).toBe("![Store map](/map.png)\n"));
  });
});

describe("what it says below the text", () => {
  it("shows the limit from 80% on, and does not cut what is over it", () => {
    const { rerender } = render(<MarkdownEditor label="Description" value={"a".repeat(80)} onChange={() => {}} max={100} />);
    expect(screen.queryByText(/characters left/)).not.toBeInTheDocument();
    rerender(<MarkdownEditor label="Description" value={"a".repeat(81)} onChange={() => {}} max={100} />);
    expect(screen.getByText("19 characters left")).toBeInTheDocument();
    rerender(<MarkdownEditor label="Description" value={"a".repeat(130)} onChange={() => {}} max={100} />);
    expect(screen.getByRole("alert")).toHaveTextContent("30 characters over the limit of 100");
  });

  it("says whether it is saved only when the page knows", () => {
    const { rerender } = render(<MarkdownEditor label="Description" value="a" onChange={() => {}} />);
    expect(screen.getByRole("status")).toBeEmptyDOMElement();
    rerender(<MarkdownEditor label="Description" value="a" saved="a" onChange={() => {}} />);
    expect(screen.getByRole("status")).toHaveTextContent("Saved");
    rerender(<MarkdownEditor label="Description" value="b" saved="a" onChange={() => {}} />);
    expect(screen.getByRole("status")).toHaveTextContent("Unsaved changes");
    rerender(<MarkdownEditor label="Description" value="b" saved="a" busy onChange={() => {}} />);
    expect(screen.getByRole("status")).toHaveTextContent("Saving");
  });
});

describe("adding a link", () => {
  const box = () => screen.getByRole("searchbox", { name: "Link to" });

  it("links the selected words to something in the portal", async () => {
    search.found = [{ kind: "knowledge_page", id: "p1", name: "How we count a sale" }];
    render(<Page start="See the rules" />);
    select(4, 13);
    press("Link");
    expect(screen.getByRole("textbox", { name: /Link text/ })).toHaveValue("the rules");
    fireEvent.change(box(), { target: { value: "count" } });
    fireEvent.keyDown(box(), { key: "Enter" });
    expect(screen.getByText("Knowledge page")).toBeInTheDocument();
    press("Add link");
    await waitFor(() => expect(written()).toBe("See [the rules](mcp:knowledge_page:p1)"));
    await waitFor(() => expect(screen.getByLabelText("Page")).toHaveFocus());
  });

  it("takes a pasted address, and uses it where no words are given", async () => {
    render(<Page start="a" />);
    select(1);
    press("Link");
    fireEvent.change(box(), { target: { value: "example.com/returns" } });
    expect(screen.getByText(/Web page: https:\/\/example.com\/returns/)).toBeInTheDocument();
    press("Add link");
    await waitFor(() => expect(written()).toBe("a [https://example.com/returns](https://example.com/returns)"));
  });

  it("never offers an address that runs something", () => {
    search.found = [];
    render(<Page start="a" />);
    press("Link");
    fireEvent.change(box(), { target: { value: "javascript:alert(1)" } });
    expect(screen.getByRole("button", { name: "Add link" })).toBeDisabled();
  });

  it("says when part of the portal could not be searched", () => {
    Object.assign(search, { found: [], failed: true });
    render(<Page start="a" />);
    press("Link");
    fireEvent.change(box(), { target: { value: "sales" } });
    expect(screen.getByText(/Some results may be missing\. You can still paste an address\./)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Try again" })).toBeInTheDocument();
    search.failed = false;
  });
});
