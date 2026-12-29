import { act, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { SharedAsset } from "./SharedAsset";
import { SharedCollection } from "./SharedCollection";
import { cut, firstName, kindOf, matches, type SharedCard, type SharedPage } from "./shared";
import { SharedContent, writtenAs } from "./SharedContent";

const page = (over: Partial<SharedPage> = {}): SharedPage => ({
  kind: "asset", name: "Weekly sales by store", made: "2026-12-07T09:00:00Z", changed: "2026-12-20T09:00:00Z", sharedBy: "Priya Shah", portal: "ACME Data",
  signIn: "/portal/auth/login?return_to=x", file: { contentType: "text/markdown", sizeBytes: 18_432, version: 6, tags: ["sales"], url: "/portal/view/tok/content", content: "# Sales\n\nUp." }, ...over,
});

let bar: HTMLElement;
let phone = false;
let wide = true;

beforeEach(() => {
  phone = false;
  wide = true;
  bar = document.createElement("div");
  bar.id = "shared-bar";
  document.body.append(bar);
  window.scrollTo = () => {};
  Element.prototype.scrollIntoView = () => {};
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: query.includes("min-width: 1000px") ? wide : query.includes("max-width") && phone, media: query, addEventListener: () => {}, removeEventListener: () => {},
  }));
  Object.defineProperty(window, "innerWidth", { value: 1440, configurable: true, writable: true });
});

afterEach(() => {
  bar.remove();
  vi.unstubAllGlobals();
});

/** Opens a menu, as Enter does. */
const open = (button: HTMLElement) => fireEvent.keyDown(button, { key: "Enter" });

const onPhone = () => {
  phone = true;
  wide = false;
  window.innerWidth = 390;
};

describe("the words", () => {
  it("cuts a long text at a word", () => {
    expect(cut("Sales of the week, and more", 100)).toBe("Sales of the week, and more");
    expect(cut("Sales of the week, and more", 20)).toBe("Sales of the week…");
  });

  it("names a kind without its format", () => {
    expect(kindOf("text/csv", "a.csv")).toBe("Table");
    expect(firstName("Priya Shah")).toBe("Priya");
    expect(firstName()).toBe("the person who shared it");
  });

  it("looks for every word in all that is said of an item", () => {
    const card: SharedCard = { name: "Returns", description: "By store", contentType: "text/csv", url: "" };
    expect(matches("table  RETURNS", card, "Sales")).toBe(true);
    expect(matches("sales store", card, "Sales")).toBe(true);
    expect(matches("returns robots", card, "Sales")).toBe(false);
  });

  it("knows which files are made from a text", () => {
    const file = page().file!;
    expect(writtenAs(file, "a")).toBe("page");
    expect(writtenAs({ ...file, contentType: "text/vnd.graphviz" }, "a")).toBe("picture");
    expect(writtenAs({ ...file, contentType: "text/csv" }, "a")).toBeNull();
  });
});

describe("the page of an asset", () => {
  it("says who shared it and offers what can be done", async () => {
    render(<SharedAsset page={page({ until: new Date(Date.now() + 9 * 86_400_000).toISOString(), notice: "The final numbers come in January." })} />);
    expect(screen.getByText("Shared by Priya Shah")).toBeInTheDocument();
    expect(screen.getByText(/^Open until /)).toBeInTheDocument();
    expect(screen.getByText("The final numbers come in January.")).toBeInTheDocument();
    expect(within(bar).getByRole("link", { name: "Sign in to leave feedback" })).toHaveAttribute("href", "/portal/auth/login?return_to=x");
    expect(await screen.findByRole("link", { name: "Download" })).toHaveAttribute("href", "/portal/view/tok/content");

    fireEvent.click(screen.getByRole("button", { name: "Show source" }));
    expect(await screen.findByText(/# Sales/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show page" }));

    fireEvent.click(screen.getByRole("button", { name: "About" }));
    const about = screen.getByRole("dialog", { name: /^About this/ });
    expect(within(about).getByText("Markdown, 18 KB")).toBeInTheDocument();
    expect(within(about).getByText("None")).toBeInTheDocument();
    fireEvent.click(within(about).getAllByRole("button", { name: "Close" })[0]!);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("folds a long title, notice and description", async () => {
    render(<SharedAsset page={page({ name: "Sales of the week ".repeat(14).trim(), notice: "Do not send this on. ".repeat(20).trim() })} />);
    fireEvent.click(screen.getByRole("button", { name: "Show full title" }));
    expect(screen.getByRole("button", { name: "Show less" })).toHaveAttribute("aria-expanded", "true");
    fireEvent.click(screen.getByRole("button", { name: "Show full notice" }));
    expect(screen.getAllByRole("button", { name: "Show less" })).toHaveLength(2);
  });

  it("warns before the link ends, and says when it has", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      render(<SharedAsset page={page({ until: new Date(Date.now() + 60_000).toISOString() })} />);
      expect(screen.getByText(/This link expires in 1 minute, at/)).toBeInTheDocument();
      act(() => void vi.advanceTimersByTime(70_000));
      expect(screen.getByText("This link has expired.")).toBeInTheDocument();
      expect(within(bar).queryByRole("link")).toBeNull();
      expect(screen.queryByRole("link", { name: "Download" })).toBeNull();
      expect(screen.getByRole("button", { name: "Download" })).toHaveAttribute("aria-disabled", "true");
    } finally {
      vi.useRealTimers();
    }
  });

  it("tells a guest how long they can read, and offers no feedback", () => {
    render(<SharedAsset page={page({ guest: true, signIn: undefined, until: new Date(Date.now() + 9e8).toISOString() })} />);
    expect(screen.getByText("Guest access. Ends when you close the browser, or after 12 hours")).toBeInTheDocument();
    expect(screen.queryByText(/Open until/)).toBeNull();
    expect(within(bar).queryByRole("link")).toBeNull();
  });

  it("changes its colors, for the server's part of the page too", async () => {
    render(<SharedAsset page={page({ open: "/portal/assets/a1", signIn: undefined })} />);
    expect(within(bar).getByRole("link", { name: "Open in ACME Data" })).toHaveAttribute("href", "/portal/assets/a1");
    open(within(bar).getByRole("button", { name: "Theme" }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: "Dark" }));
    expect(document.documentElement).toHaveAttribute("data-theme", "dark");
    open(within(bar).getByRole("button", { name: "Theme" }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: "System" }));
    expect(document.documentElement).toHaveAttribute("data-theme", "light");
  });

  it("keeps the rest in one menu on a phone", async () => {
    onPhone();
    render(<SharedAsset page={page()} />);
    open(within(bar).getByRole("button", { name: "More" }));
    expect(screen.getByRole("menuitem", { name: "Sign in to leave feedback" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("menuitem", { name: "Show source" }));
    expect(await screen.findByRole("button", { name: "Show page" })).toBeInTheDocument();
    open(within(bar).getByRole("button", { name: "More" }));
    fireEvent.click(screen.getByRole("menuitem", { name: "About" }));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
  });

  it("goes from one item of a collection to the next", () => {
    render(<SharedAsset page={page({ kind: "item", item: { section: "Sales", position: 1, count: 13, next: "/portal/view/tok/items/a2/view", back: "/portal/view/tok", backTo: "Monthly store pack" } })} />);
    expect(screen.getByRole("link", { name: "Monthly store pack" })).toHaveAttribute("href", "/portal/view/tok");
    expect(screen.getByText("In Sales")).toBeInTheDocument();
    const items = screen.getByRole("navigation", { name: "Items" });
    expect(items).toHaveTextContent("1 of 13");
    expect(within(items).getByRole("button", { name: "Previous" })).toBeDisabled();
    expect(within(items).getByRole("link", { name: "Next" })).toHaveAttribute("href", "/portal/view/tok/items/a2/view");
  });

  it("prints the rows of a table that are not on the screen", () => {
    const rows = Array.from({ length: 240 }, (_, i) => `Store ${i},${i}`).join("\n");
    render(<SharedAsset page={page({ file: { contentType: "text/csv", sizeBytes: 9, url: "/x", content: `store,sales\n${rows}` } })} />);
    expect(screen.queryByText(/Rows 1 to 200/)).toBeNull();
    act(() => void window.dispatchEvent(new Event("beforeprint")));
    expect(screen.getByText("Rows 1 to 200 of 240. Download the file to see all rows.")).toBeInTheDocument();
    expect(screen.getAllByText("Store 199").length).toBeGreaterThan(0);
    act(() => void window.dispatchEvent(new Event("afterprint")));
    expect(screen.queryByText(/Rows 1 to 200/)).toBeNull();
  });
});

describe("the content", () => {
  const long = { contentType: "text/markdown", sizeBytes: 1000, url: "/portal/view/tok/content", text: true };

  it("reads a long text after the page opened, and again after a failure", async () => {
    const answers = [new Response("", { status: 502 }), new Response("The whole text.")];
    vi.stubGlobal("fetch", vi.fn(async () => answers.shift()!));
    render(<SharedContent file={long} name="a.md" />);
    expect(await screen.findByText("The content could not be loaded")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("The whole text.")).toBeInTheDocument();
  });

  it("draws a page of 31 MB, and offers one past 32 MB as a download", async () => {
    const read = vi.fn(async () => new Response("<p>Stores</p>"));
    vi.stubGlobal("fetch", read);
    const { unmount } = render(<SharedContent file={{ ...long, contentType: "text/html", sizeBytes: 31 * 1024 * 1024 }} name="a.html" />);
    expect(await screen.findByTitle("HTML Preview")).toBeInTheDocument();
    unmount();
    read.mockClear();
    render(<SharedContent file={{ ...long, contentType: "text/html", sizeBytes: 33 * 1024 * 1024 }} name="a.html" />);
    expect(screen.getByText("Too large to show here")).toBeInTheDocument();
    expect(read).not.toHaveBeenCalled();
  });

  it("does not load what its viewer cannot show", async () => {
    const read = vi.fn();
    vi.stubGlobal("fetch", read);
    render(<SharedContent file={{ ...long, sizeBytes: 90_000_000 }} name="a.md" />);
    expect(screen.getByText("Too large to show here")).toBeInTheDocument();
    expect(read).not.toHaveBeenCalled();
  });
});

describe("the page of a collection", () => {
  const card = (n: number): SharedCard => ({ name: `Returns, week ${n}`, description: n === 1 ? "Closed stores are left out." : undefined, contentType: "text/csv", url: `/portal/view/tok/items/a${n}/view`, picture: n === 1 ? "/pic" : undefined });
  const collection = (sections: NonNullable<SharedPage["collection"]>["sections"], cardSize: "medium" | "none" = "medium") =>
    page({ kind: "collection", name: "Monthly store pack", file: undefined, description: "Start with **Read me first**.", collection: { cardSize, sections } });
  const full = [
    { title: "Start here", description: "What is in this pack.", items: [{ name: "Read me first", contentType: "text/markdown", url: "/portal/view/tok/items/r/view" }] },
    { title: "Returns", items: Array.from({ length: 30 }, (_, i) => card(i + 1)), deleted: 1 },
    { title: "Later", items: [] },
  ];

  it("lists its sections and says what is missing", async () => {
    render(<SharedCollection page={collection(full)} />);
    expect(screen.getByText("31 items")).toBeInTheDocument();
    expect(await screen.findByText("Read me first", { selector: "strong" })).toBeInTheDocument();
    expect(screen.getByText("One item was deleted.")).toBeInTheDocument();
    expect(screen.getByText("No items in this section.")).toBeInTheDocument();
    expect(screen.getAllByRole("link", { name: /week/ })).toHaveLength(12);
    fireEvent.click(screen.getByRole("button", { name: "Show all 30" }));
    expect(screen.getAllByRole("link", { name: /week/ })).toHaveLength(30);
    expect(screen.getAllByRole("link", { name: /week/ })[1]).toHaveAttribute("href", "/portal/view/tok/items/a2/view");
    fireEvent.click(within(screen.getByRole("navigation", { name: "Sections" })).getByRole("button", { name: /Returns/ }));
    await waitFor(() => expect(screen.getByRole("heading", { name: /^Returns/ })).toHaveFocus());
  });

  it("finds items by every word", async () => {
    render(<SharedCollection page={collection(full, "none")} />);
    const find = screen.getByRole("searchbox", { name: "Search items" });
    fireEvent.change(find, { target: { value: "returns table" } });
    expect(screen.getByRole("heading", { name: "30 items found" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Show 6 more" }));
    expect(screen.getAllByRole("link", { name: /week/ })).toHaveLength(30);
    fireEvent.change(find, { target: { value: "returns table robots" } });
    expect(screen.getByText("No items match “returns table robots”.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Clear search" }));
    expect(screen.getByRole("heading", { name: /Start here/ })).toBeInTheDocument();
  });

  it("shows a sign for a picture that does not load", () => {
    const { container } = render(<SharedCollection page={collection(full)} />);
    fireEvent.error(container.querySelector("img")!);
    expect(container.querySelector("img")).toBeNull();
  });

  it("goes to a section on a phone", async () => {
    onPhone();
    render(<SharedCollection page={collection(full)} />);
    expect(screen.queryByRole("navigation", { name: "Sections" })).toBeNull();
    open(screen.getByRole("button", { name: "Go to section" }));
    fireEvent.click(screen.getByRole("menuitem", { name: /Later/ }));
    await waitFor(() => expect(screen.getByRole("heading", { name: /^Later/ })).toHaveFocus());
  });

  it("says when there is nothing in it", () => {
    render(<SharedCollection page={collection([])} />);
    expect(screen.getByText("Priya Shah has not added any items yet.")).toBeInTheDocument();
  });
});
