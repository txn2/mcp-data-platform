import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useState } from "react";
import { EditorView } from "@codemirror/view";
import { SourceEditor } from "./SourceEditor";

// The source editor's Wrap lines and Tidy up (#1839, #3301), on the real CodeMirror
// and the real Prettier plugins. jsdom lays nothing out, so the editor's width
// is stubbed where a test needs one, and the HTML render check (which needs a
// browser) answers as told; e2e/interactive/source-format.spec.ts runs both
// for real.

const sameRendering = vi.hoisted(() => ({ value: true }));
vi.mock("@/lib/htmlRenderCheck", () => ({
  rendersSameText: vi.fn(async () => sameRendering.value),
}));

/** The editor under a parent that holds the buffer, as every caller does. */
function Harness({
  initial,
  contentType,
  onChange = () => {},
}: {
  initial: string;
  contentType: string;
  onChange?: (v: string) => void;
}) {
  const [content, setContent] = useState(initial);
  return (
    <>
      <SourceEditor
        content={content}
        contentType={contentType}
        onChange={(v) => {
          setContent(v);
          onChange(v);
        }}
      />
      <output data-testid="buffer">{content}</output>
    </>
  );
}

const wrapButton = () => screen.getByRole("button", { name: "Wrap lines" });
const cmContent = (container: HTMLElement) => container.querySelector(".cm-content")!;

/** Gives every CodeMirror scroller the width, leaving other elements at 0. */
function stubScrollerWidth(width: () => number) {
  Object.defineProperty(HTMLElement.prototype, "clientWidth", {
    configurable: true,
    get(this: HTMLElement) {
      return this.classList.contains("cm-scroller") ? width() : 0;
    },
  });
}

let observers: Array<() => void> = [];

beforeEach(() => {
  sameRendering.value = true;
  observers = [];
  vi.stubGlobal(
    "ResizeObserver",
    class {
      constructor(private cb: () => void) {}
      observe() {
        observers.push(this.cb);
      }
      unobserve() {}
      disconnect() {
        observers = observers.filter((o) => o !== this.cb);
      }
    },
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
  // Back to jsdom's own (always 0) clientWidth.
  delete (HTMLElement.prototype as { clientWidth?: number }).clientWidth;
});

describe("SourceEditor: Wrap lines", () => {
  it("toggles line wrapping without touching the document", async () => {
    const onChange = vi.fn();
    const { container } = render(<Harness initial="<p>a</p>" contentType="text/html" onChange={onChange} />);

    expect(wrapButton()).toHaveAttribute("aria-pressed", "false");
    expect(cmContent(container)).not.toHaveClass("cm-lineWrapping");

    fireEvent.click(wrapButton());
    expect(wrapButton()).toHaveAttribute("aria-pressed", "true");
    expect(cmContent(container)).toHaveClass("cm-lineWrapping");

    fireEvent.click(wrapButton());
    expect(wrapButton()).toHaveAttribute("aria-pressed", "false");
    expect(onChange).not.toHaveBeenCalled();
  });

  it("opens wrapped when the longest line is wider than the editor", () => {
    stubScrollerWidth(() => 600);
    const { container } = render(<Harness initial={"<p>" + "x".repeat(4000) + "</p>"} contentType="text/html" />);
    expect(wrapButton()).toHaveAttribute("aria-pressed", "true");
    expect(cmContent(container)).toHaveClass("cm-lineWrapping");
  });

  it("opens unwrapped when every line fits", () => {
    stubScrollerWidth(() => 600);
    render(<Harness initial={"<p>short</p>\n<p>lines</p>"} contentType="text/html" />);
    expect(wrapButton()).toHaveAttribute("aria-pressed", "false");
  });

  it("decides when a hidden editor is first shown, and not again", async () => {
    let width = 0;
    stubScrollerWidth(() => width);
    render(<Harness initial={"x".repeat(4000)} contentType="text/html" />);
    expect(wrapButton()).toHaveAttribute("aria-pressed", "false");

    // The Source tab is shown: the editor gets a width and the observer fires.
    width = 600;
    act(() => observers.forEach((o) => o()));
    expect(wrapButton()).toHaveAttribute("aria-pressed", "true");

    // The reader turns it off; a later resize does not turn it back on.
    fireEvent.click(wrapButton());
    act(() => observers.forEach((o) => o()));
    expect(wrapButton()).toHaveAttribute("aria-pressed", "false");
  });
});

describe("SourceEditor: Tidy up", () => {
  it("is offered for families with a formatter only", () => {
    const { unmount } = render(<Harness initial="{}" contentType="application/json" />);
    expect(screen.getByRole("button", { name: "Tidy up" })).toBeInTheDocument();
    unmount();

    render(<Harness initial="select 1" contentType="application/sql" />);
    expect(screen.queryByRole("button", { name: "Tidy up" })).not.toBeInTheDocument();
    expect(wrapButton()).toBeInTheDocument();
  });

  it("puts the formatted HTML in the buffer as an edit, for Save to store", async () => {
    const onChange = vi.fn();
    render(<Harness initial="<div><p>a</p><p>b</p></div>" contentType="text/html" onChange={onChange} />);

    fireEvent.click(screen.getByRole("button", { name: "Tidy up" }));

    const expected = "<div>\n  <p>a</p>\n  <p>b</p>\n</div>\n";
    await waitFor(() => expect(onChange).toHaveBeenCalledWith(expected));
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(screen.getByTestId("buffer").textContent).toBe(expected);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });

  it("formats JSON", async () => {
    const onChange = vi.fn();
    render(<Harness initial={'{"a":1}'} contentType="application/json" onChange={onChange} />);
    fireEvent.click(screen.getByRole("button", { name: "Tidy up" }));
    await waitFor(() => expect(onChange).toHaveBeenCalledWith('{ "a": 1 }\n'));
  });

  it("leaves unparseable input as it was and says why", async () => {
    const onChange = vi.fn();
    render(<Harness initial="<p>hi</div>" contentType="text/html" onChange={onChange} />);

    fireEvent.click(screen.getByRole("button", { name: "Tidy up" }));

    expect(await screen.findByRole("alert")).toHaveTextContent('Unexpected closing tag "div"');
    expect(onChange).not.toHaveBeenCalled();
    expect(screen.getByTestId("buffer").textContent).toBe("<p>hi</div>");
  });

  it("leaves HTML as it was when the formatted document would display differently", async () => {
    sameRendering.value = false;
    const onChange = vi.fn();
    render(<Harness initial="<div><p>a</p></div>" contentType="text/html" onChange={onChange} />);

    fireEvent.click(screen.getByRole("button", { name: "Tidy up" }));

    expect(await screen.findByRole("alert")).toHaveTextContent("would change how this document's text displays");
    expect(onChange).not.toHaveBeenCalled();
  });

  it("says so when the source is already formatted", async () => {
    const onChange = vi.fn();
    render(<Harness initial={'{ "a": 1 }\n'} contentType="application/json" onChange={onChange} />);
    fireEvent.click(screen.getByRole("button", { name: "Tidy up" }));
    expect(await screen.findByText("Already tidy. Nothing was changed.")).toBeInTheDocument();
    expect(onChange).not.toHaveBeenCalled();
  });
});

// The script page's Flow tab opens a card's lines here, and reads back the
// lines selected here (#1906).
describe("SourceEditor: marked and selected lines", () => {
  it("marks the lines it is given, when it opens and when they change", () => {
    const doc = "a = 1\nb = 2\nc = 3\n";
    const { rerender, container } = render(
      <SourceEditor content={doc} contentType="text/x-python" onChange={() => {}} markedLines={[2]} />,
    );
    const marked = () => [...container.querySelectorAll(".cm-marked-line")].map((l) => l.textContent);
    expect(marked()).toEqual(["b = 2"]);
    rerender(
      <SourceEditor content={doc} contentType="text/x-python" onChange={() => {}} markedLines={[1, 3]} />,
    );
    expect(marked()).toEqual(["a = 1", "c = 3"]);
  });

  it("reports a selection to the newest callback it was given", () => {
    const first = vi.fn();
    const second = vi.fn();
    const doc = "a = 1\nb = 2\n";
    const { rerender, container } = render(
      <SourceEditor content={doc} contentType="text/x-python" onChange={() => {}} onSelectLines={first} />,
    );
    rerender(
      <SourceEditor content={doc} contentType="text/x-python" onChange={() => {}} onSelectLines={second} />,
    );
    const view = EditorView.findFromDOM(container.querySelector(".cm-editor") as HTMLElement)!;
    act(() => view.dispatch({ selection: { anchor: 0, head: 8 } }));
    expect(second).toHaveBeenLastCalledWith({ from: 1, to: 2 });
    expect(first).not.toHaveBeenCalled();
  });
});

describe("SourceEditor: finding a mistake", () => {
  it("names it with its line, and one press goes there", async () => {
    const { container } = render(<Harness initial={'{\n  "a": 1\n  "b": 2\n}'} contentType="application/json" />);
    expect(screen.getByText("Line 2: A comma is missing at the end of this line.")).toBeInTheDocument();
    expect(container.querySelector(".cm-gutterElement.cm-mistake")).toHaveTextContent("2");
    fireEvent.click(screen.getByRole("button", { name: "Go to it" }));
    const view = EditorView.findFromDOM(container.querySelector(".cm-editor") as HTMLElement)!;
    expect(view.state.doc.lineAt(view.state.selection.main.head).number).toBe(2);
  });

  it("does not check a file that is only read", () => {
    render(<SourceEditor content="[1" contentType="application/json" onChange={() => {}} readOnly />);
    expect(screen.queryByText(/still open/)).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Tidy up" })).not.toBeInTheDocument();
  });
});

describe("SourceEditor: Find", () => {
  const open = () => {
    fireEvent.click(screen.getByRole("button", { name: /^Find/ }));
    return screen.getByRole("searchbox", { name: "Find in this file" });
  };

  it("counts what it finds, and replaces one or all of it", () => {
    render(<Harness initial={"store = 1\nStore = 2\nx = store\n"} contentType="text/x-python" />);
    const field = open();
    fireEvent.change(field, { target: { value: "store" } });
    expect(screen.getByText("1 of 3")).toBeInTheDocument();
    fireEvent.keyDown(field, { key: "Enter", shiftKey: true });
    expect(screen.getByText("3 of 3")).toBeInTheDocument();
    fireEvent.keyDown(field, { key: "Enter" });

    // What is put in holds the words itself, and is not found again at once.
    fireEvent.change(screen.getByRole("textbox", { name: "Replace with" }), { target: { value: "store_id" } });
    fireEvent.click(screen.getByRole("button", { name: "Replace" }));
    expect(screen.getByTestId("buffer").textContent).toBe("store_id = 1\nStore = 2\nx = store\n");
    expect(screen.getByText("2 of 3")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Replace all" }));
    expect(screen.getByTestId("buffer").textContent).toBe("store_id_id = 1\nstore_id = 2\nx = store_id\n");
    expect(screen.getByText("Replaced 3 matches")).toBeInTheDocument();
  });

  it("opens and closes by keyboard, and leaves the place selected", () => {
    const { container } = render(<Harness initial={"a = 1\nb = 2\n"} contentType="text/x-python" />);
    fireEvent.keyDown(cmContent(container), { key: "f", metaKey: true });
    const field = screen.getByRole("searchbox", { name: "Find in this file" });
    fireEvent.change(field, { target: { value: "b =" } });
    fireEvent.keyDown(field, { key: "Escape" });
    expect(screen.queryByRole("search")).not.toBeInTheDocument();
    const view = EditorView.findFromDOM(container.querySelector(".cm-editor") as HTMLElement)!;
    expect(view.state.sliceDoc(view.state.selection.main.from, view.state.selection.main.to)).toBe("b =");
  });

  it("offers no replacing in a file that is only read", () => {
    render(<SourceEditor content="a" contentType="text/plain" onChange={() => {}} readOnly />);
    open();
    expect(screen.queryByRole("textbox", { name: "Replace with" })).not.toBeInTheDocument();
  });
});

it("runs the page's Save on the shortcut, and leaves it to the browser without one", () => {
  const onSave = vi.fn();
  const { container, rerender } = render(<SourceEditor content="a" contentType="text/plain" onChange={() => {}} onSave={onSave} />);
  expect(fireEvent.keyDown(cmContent(container), { key: "s", ctrlKey: true })).toBe(false);
  expect(onSave).toHaveBeenCalledTimes(1);
  rerender(<SourceEditor content="a" contentType="text/plain" onChange={() => {}} />);
  expect(fireEvent.keyDown(cmContent(container), { key: "s", ctrlKey: true })).toBe(true);
});
