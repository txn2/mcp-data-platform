import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { Archive, SquareCheck, Zap } from "lucide-react";
import { describe, expect, it, vi } from "vitest";

import { Board } from "./board";
import { nextPlace, TimeTable, TimeTableKey, type TimeRow } from "./time-table";
import { Tree } from "./tree";

const menu = async (name: string) => {
  fireEvent.keyDown(await screen.findByRole("button", { name }), { key: "Enter" });
  return (await screen.findAllByRole("menuitem")).map((m) => m.textContent);
};

describe("a tree whose first page stays", () => {
  const nodes = [{ id: "brief", title: "Brief", in: "" }, { id: "a", title: "Decisions", in: "" }, { id: "b", title: "Suppliers", in: "" }];
  const show = (onMove = vi.fn(async () => {})) => {
    render(<Tree bare label="Pages" nodes={nodes} current="a" onOpen={() => {}} onMove={onMove} first={{ id: "brief", reason: "“About this project” is always the first page." }} more={(id) => ({ destructive: id === "brief" ? undefined : [{ id: "delete", label: "Delete…", icon: Archive, onSelect: () => {} }] })} />);
    return onMove;
  };

  it("offers no move for it, and what the page adds for the others", async () => {
    show();
    expect(await menu("More actions for Suppliers")).toEqual(expect.arrayContaining(["Move to…", "Delete…"]));
  });

  it("puts nothing above it with the keys either", async () => {
    const onMove = show();
    fireEvent.keyDown(screen.getByRole("button", { name: "Decisions" }), { key: "ArrowUp", altKey: true });
    expect((await screen.findAllByText(/“About this project” is always the first page/)).length).toBeGreaterThan(0);
    expect(onMove).not.toHaveBeenCalled();
    fireEvent.keyDown(screen.getByRole("button", { name: "Brief" }), { key: "ArrowDown", altKey: true });
    expect(onMove).not.toHaveBeenCalled();
  });
});

describe("a board with actions of its page", () => {
  it("offers them before the moves, and says what went wrong with a card", async () => {
    const onOk = vi.fn();
    render(<Board label="Work" columns={[{ id: "todo", title: "To Do" }]} cards={[{ id: "1", in: "todo", title: "Order the tills", actions: [{ id: "archive", label: "Archive…", icon: Archive, onSelect: () => {} }], remark: { text: "Your note was not saved.", onOk } }]} onOpen={() => {}} />);
    expect(screen.getByText("Your note was not saved.")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "OK" }));
    expect(onOk).toHaveBeenCalled();
    expect(await menu("Actions for Order the tills")).toEqual(["Open", "Archive…"]);
  });
});

describe("a table of time", () => {
  const rows: TimeRow[] = [
    { id: "work", label: "Work", icon: SquareCheck, places: [{ column: 0, changes: 1, says: "Work, Dec 16: 1 change" }, { column: 3, changes: 2, says: "Work, Dec 19: 2 changes" }] },
    { id: "none", label: "Sites", icon: SquareCheck, places: [] },
    { id: "runs", label: "Automations", icon: Zap, places: [{ column: 2, changes: 0, runs: 9, failed: 3, says: "Automations, Dec 18: 9 runs, 3 failed" }] },
  ];
  const columns = [16, 17, 18, 19].map((d) => ({ id: `${d}`, label: `Dec ${d}`, says: `Dec ${d}` }));

  it("leads the arrows to the next place that holds something", () => {
    expect(nextPlace(rows, "work", 0, [1, 0])).toEqual({ row: "work", column: 3 });
    expect(nextPlace(rows, "work", 3, [1, 0])).toBeNull();
    expect(nextPlace(rows, "work", 3, [0, 1])).toEqual({ row: "runs", column: 2 });
  });

  it("is one stop for the Tab key, and opens a place", async () => {
    const onChoose = vi.fn();
    render(<TimeTable caption="What happened" columns={columns} rows={rows} every={1} onChoose={onChoose} />);
    const table = screen.getByRole("table", { name: "What happened" });
    const stops = () => within(table).getAllByRole("button").filter((b) => b.tabIndex === 0).map((b) => b.getAttribute("aria-label"));
    expect(stops()).toEqual(["Work, Dec 19: 2 changes"]);
    fireEvent.keyDown(screen.getByRole("button", { name: "Work, Dec 19: 2 changes" }), { key: "ArrowDown" });
    await waitFor(() => expect(stops()).toEqual(["Automations, Dec 18: 9 runs, 3 failed"]));
    fireEvent.click(screen.getByRole("button", { name: "Automations, Dec 18: 9 runs, 3 failed" }));
    expect(onChoose).toHaveBeenCalledWith("runs", 2);
  });

  it("marks runs with a change to the automation, and explains the mark", () => {
    const { container } = render(<><TimeTable caption="What happened" columns={columns} rows={[{ id: "a", label: "Import", icon: Archive, places: [{ column: 0, runs: 9, changes: 0, says: "9 runs" }, { column: 1, runs: 9, changes: 1, says: "9 runs, 1 change" }] }]} every={1} onChoose={() => {}} /><TimeTableKey /></>);
    expect(container.querySelectorAll("table [data-also]")).toHaveLength(1);
    expect(screen.getByText("runs and a change to the automation").querySelector("[data-also]")).not.toBeNull();
  });
});
