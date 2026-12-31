import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Tabs, TabsList, TabsTrigger } from "./tabs";

const WIDTH = 100;
const SHOWN = 250;
let grow: () => void = () => undefined;
let wide = WIDTH;

/** Lays the tabs out in a row that shows two and a half of them. */
function layOut() {
  const place = (el: Element) => [...(el.parentElement?.children ?? [])].indexOf(el);
  vi.spyOn(HTMLElement.prototype, "offsetLeft", "get").mockImplementation(function (this: HTMLElement) { return place(this) * wide; });
  vi.spyOn(HTMLElement.prototype, "offsetWidth", "get").mockImplementation(() => wide);
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(SHOWN);
  vi.stubGlobal("ResizeObserver", class { constructor(seen: () => void) { grow = seen; } observe() {} disconnect() {} });
}

const Row = ({ value, tabs = ["One", "Two", "Three", "Four"] }: { value: string; tabs?: string[] }) => <Tabs value={value}><TabsList aria-label="Parts">{tabs.map((t) => <TabsTrigger key={t} value={t}>{t}</TabsTrigger>)}</TabsList></Tabs>;

afterEach(() => { wide = WIDTH; vi.restoreAllMocks(); vi.unstubAllGlobals(); });

describe("a row of tabs that does not fit", () => {
  it("brings the chosen tab into view, on both sides", async () => {
    layOut();
    const { rerender } = render(<Row value="One" />);
    const row = screen.getByRole("tablist");
    expect(row.scrollLeft).toBe(0);
    await act(async () => rerender(<Row value="Four" />));
    expect(row.scrollLeft).toBe(276);
    await act(async () => rerender(<Row value="Two" />));
    expect(row.scrollLeft).toBe(76);
  });

  it("brings it into view when it comes later than the row", async () => {
    layOut();
    const { rerender } = render(<Row value="Four" tabs={["One", "Two", "Three"]} />);
    const row = screen.getByRole("tablist");
    expect(row.scrollLeft).toBe(0);
    await act(async () => rerender(<Row value="Four" />));
    expect(row.scrollLeft).toBe(276);
  });

  it("keeps it in view when a count makes a tab wider", () => {
    layOut();
    render(<Row value="Two" />);
    const row = screen.getByRole("tablist");
    expect(row.scrollLeft).toBe(0);
    wide = 120;
    act(() => grow());
    expect(row.scrollLeft).toBe(96);
  });
});

describe("what opens a tab", () => {
  const Chosen = ({ onTab }: { onTab: (tab: string) => void }) => (
    <><button type="button">Stay here</button><Tabs value="One" onValueChange={onTab}><TabsList aria-label="Parts">{["One", "Two"].map((t) => <TabsTrigger key={t} value={t}>{t}</TabsTrigger>)}</TabsList></Tabs></>
  );
  const tab = (name: string) => screen.getByRole("tab", { name });

  it("is a press, but not the cursor coming back from a question", () => {
    const onTab = vi.fn();
    render(<Chosen onTab={onTab} />);
    fireEvent.mouseDown(tab("Two"), { button: 0 });
    expect(onTab).toHaveBeenCalledExactlyOnceWith("Two");
    act(() => screen.getByRole("button", { name: "Stay here" }).focus());
    act(() => tab("Two").focus());
    expect(onTab).toHaveBeenCalledOnce();
    fireEvent.keyDown(tab("Two"), { key: "Enter" });
    expect(onTab).toHaveBeenCalledTimes(2);
  });

  it("is the cursor when it moves along the row", async () => {
    const onTab = vi.fn();
    render(<Chosen onTab={onTab} />);
    act(() => tab("One").focus());
    expect(onTab).not.toHaveBeenCalled();
    fireEvent.keyDown(tab("One"), { key: "ArrowRight" });
    await waitFor(() => expect(tab("Two")).toHaveFocus());
    expect(onTab).toHaveBeenCalledExactlyOnceWith("Two");
  });
});
