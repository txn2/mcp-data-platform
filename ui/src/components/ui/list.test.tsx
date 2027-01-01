import { useState } from "react";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { Copy, History } from "lucide-react";
import { afterEach, expect, it, vi } from "vitest";

import { EMPTY_LIST, type ListState } from "@/lib/list";
import { ListPage, type ListPageProps } from "./list";
import { dayColumn } from "./list-days";

afterEach(cleanup);

interface Row { id: string; name: string; by: string; at: string }
const ago = (days: number, hour: number) => {
  const at = new Date();
  at.setDate(at.getDate() - days);
  at.setHours(hour, 0, 0, 0);
  return at.toISOString();
};
const ROWS: Row[] = [
  { id: "3", name: "Email", by: "Priya Shah", at: ago(1, 15) },
  { id: "2", name: "Maps", by: "Sam Ortiz", at: ago(1, 9) },
  { id: "1", name: "Shop", by: "Priya Shah", at: ago(2, 11) },
];

function List({ from, onSeen, ...props }: Partial<ListPageProps<Row>> & { from?: Partial<ListState>; onSeen?: (state: ListState) => void }) {
  const [state, setState] = useState<ListState>({ ...EMPTY_LIST, ...from });
  const by = state.filters.by ?? [];
  const rows = props.rows ?? ROWS.filter((r) => !by.length || by.includes(r.by));
  return (
    <ListPage
      title="Change Log"
      nouns={["change", "changes"]}
      icon={History}
      state={state}
      onState={(s) => { setState(s); onSeen?.(s); }}
      startSort={{ key: "at", dir: "desc" }}
      total={rows.length}
      all={3}
      rowOf={(r) => ({ id: r.id, name: r.name, href: `/portal/x?open=${r.id}`, line: [r.by], only: [{ filter: "by", value: r.by, label: "Only changes of this person" }] })}
      columns={[dayColumn("at", "When", (r: Row) => r.at), { id: "by", label: "Person", text: (r) => r.by, width: 100, order: "text" }]}
      filters={[{ id: "by", label: "Person", options: [{ value: "Priya Shah" }, { value: "Sam Ortiz" }] }]}
      searchLabel="Search by name"
      empty="No changes were saved."
      {...props}
      rows={rows}
    />
  );
}

it("stands under its days in the order of time, and says the day itself in any other", () => {
  const { unmount } = render(<List />);
  expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent?.trim())).toEqual(["Yesterday", expect.stringMatching(/^\w+day, \w+ \d+/)]);
  expect(screen.getByRole("row", { name: /Email/ })).toHaveTextContent(/3:00\sPM/);
  unmount();
  render(<List from={{ sort: { key: "by", dir: "asc" } }} />);
  expect(screen.queryAllByRole("heading", { level: 2 })).toHaveLength(0);
  expect(screen.getByRole("row", { name: /Email/ })).toHaveTextContent(/\w{3} \d+(, \d{4})?, 3:00\sPM/); // with the year on the first day of one
});

it("does not say that the best match is first where it is not", () => {
  render(<List from={{ q: "e" }} ranked={false} />);
  expect(screen.getByText("3 of 3 changes")).toBeInTheDocument();
  expect(screen.getAllByRole("heading", { level: 2 })).toHaveLength(2);
});

it("does not repeat the name of the tab it is in, and still says how many there are", () => {
  render(<List within="tab" intro="What was changed." parts={<p>All 3</p>} />);
  expect(screen.getByRole("heading", { name: /Change Log/ })).toHaveClass("sr-only");
  expect(screen.getByText("3 changes")).toBeInTheDocument();
  expect(screen.getByText("What was changed.").compareDocumentPosition(screen.getByText("All 3")) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
});

it("does not offer the order of names where the server has none", () => {
  render(<List nameSorts={false} nameLabel="Changes" />);
  expect(within(screen.getByRole("columnheader", { name: "Changes" })).queryByRole("button")).toBeNull();
  expect(within(screen.getByRole("columnheader", { name: "Person" })).getByRole("button")).toBeInTheDocument();
});

it("narrows to what a row says from its menu", () => {
  render(<List />);
  fireEvent.keyDown(screen.getByRole("button", { name: "Actions for Maps" }), { key: "Enter" });
  expect(screen.getAllByRole("menuitem").map((m) => m.textContent)).toEqual(["Open in a new tab", "Copy link", "Only changes of this person"]);
  fireEvent.click(screen.getByRole("menuitem", { name: "Only changes of this person" }));
  expect(screen.queryByRole("link", { name: "Email" })).toBeNull();
  expect(screen.getByRole("button", { name: "Remove Person: Sam Ortiz" })).toBeInTheDocument();
});

it("opens a row in a new tab", () => {
  const opened = vi.spyOn(window, "open").mockReturnValue(null);
  render(<List />);
  fireEvent.keyDown(screen.getByRole("button", { name: "Actions for Maps" }), { key: "Enter" });
  fireEvent.click(screen.getByRole("menuitem", { name: "Open in a new tab" }));
  expect(opened).toHaveBeenCalledWith("/portal/x?open=2", "_blank", "noopener");
  opened.mockRestore();
});

it("gives the cursor back to the row that was shown last", () => {
  const { rerender } = render(<List open="3" />);
  expect(screen.getByRole("row", { name: /Email/ })).toHaveAttribute("data-state", "selected");
  rerender(<List open="2" />);
  rerender(<List open={null} />);
  expect(screen.getByRole("link", { name: "Maps" })).toHaveFocus();
});

it("gives the cursor back to a row that is still loading when it is closed", () => {
  const { rerender } = render(<List open="2" rows={[]} load="loading" />);
  rerender(<List open={null} rows={[]} load="loading" />);
  expect(screen.getByRole("heading", { name: "Change Log" })).toHaveFocus();
  rerender(<List open={null} />);
  expect(screen.getByRole("link", { name: "Maps" })).toHaveFocus();
});

it("leaves the cursor where the reader put it while the row was loading", () => {
  const { rerender } = render(<List open="2" rows={[]} load="loading" />);
  rerender(<List open={null} rows={[]} load="loading" />);
  screen.getByRole("searchbox").focus();
  rerender(<List open={null} />);
  expect(screen.getByRole("searchbox")).toHaveFocus();
});

it("counts what arrived, and shows it from the first page", () => {
  const [onShow, onSeen] = [vi.fn(), vi.fn()];
  render(<List fresh={{ count: 14, onShow }} from={{ page: 2 }} onSeen={onSeen} />);
  fireEvent.click(screen.getByRole("button", { name: "Show 14 new changes" }));
  expect(onShow).toHaveBeenCalled();
  expect(onSeen).toHaveBeenLastCalledWith(expect.objectContaining({ page: 1 }));
  expect(screen.getByRole("heading", { name: "Change Log" })).toHaveFocus();
});

it("offers the whole list when the link asks for what it does not have", async () => {
  const onSeen = vi.fn();
  render(<List load="refused" rows={[]} from={{ sort: { key: "colour", dir: "asc" } }} onSeen={onSeen} />);
  fireEvent.click(screen.getByRole("button", { name: "Show all changes" }));
  expect(onSeen).toHaveBeenCalledWith(EMPTY_LIST);
  await waitFor(() => expect(screen.getByRole("searchbox")).toHaveFocus());
});

it("says that reading takes too long, and keeps the search and filters", () => {
  const [onSeen, onAgain] = [vi.fn(), vi.fn()];
  render(<List load="refused" rows={[]} tooMuch="Reading that many changes takes too long. Choose a shorter time under “When”." onAgain={onAgain} onSeen={onSeen} />);
  expect(screen.getByText(/takes too long\. Choose a shorter time/)).toBeInTheDocument();
  expect(screen.queryByText(/This link is outdated/)).not.toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(onAgain).toHaveBeenCalled();
  expect(onSeen).not.toHaveBeenCalled();
});

it("can say something else than that there is nothing yet", () => {
  render(<List rows={[]} all={0} emptyTitle="Changes are not recorded on this server" />);
  expect(screen.getByText("Changes are not recorded on this server")).toBeInTheDocument();
});

it("says what did not load where the title names more", () => {
  render(<List load="failed" rows={[]} holds="Changes" />);
  expect(screen.getByText("Changes could not be loaded")).toBeTruthy();
});

it("can draw the same things another way, without columns and pages", () => {
  render(<List total={200} drawing={<p>Over time</p>} />);
  expect(screen.getByText("Over time")).toBeTruthy();
  expect(screen.queryByRole("table")).toBeNull();
  expect(screen.queryByRole("button", { name: /Columns/ })).toBeNull();
  expect(screen.queryByRole("navigation")).toBeNull();
  cleanup();
  render(<List rows={[]} from={{ q: "x" }} drawing={<p>Over time</p>} />);
  expect(screen.getByText("No matching changes")).toBeTruthy();
});

it("names a row that has no page without a link, and offers no link to it", async () => {
  render(<List rows={[ROWS[0]!]} rowOf={(c) => ({ id: c.id, name: c.name, line: [], actions: [[{ id: "x", label: "Resubmit", onSelect: () => {} }]] })} />);
  const name = ROWS[0]!.name;
  expect(screen.getByText(name)).toBeInTheDocument();
  expect(screen.queryByRole("link", { name })).toBeNull();
  fireEvent.keyDown(screen.getByRole("button", { name: `Actions for ${name}` }), { key: "Enter" });
  expect(await screen.findByRole("menuitem", { name: "Resubmit" })).toBeInTheDocument();
  expect(screen.queryByRole("menuitem", { name: "Copy link" })).toBeNull();
});

it("shows on a phone what a row says of itself between its name and its facts, and its main action", () => {
  const wide = window.innerWidth;
  window.innerWidth = 390;
  const copy = vi.fn();
  render(<List rowOf={(r) => ({ id: r.id, name: r.name, href: `/portal/x?open=${r.id}`, says: r.id === "3" ? "A new address." : undefined, line: [r.by], direct: { id: "copy", label: "Copy", icon: Copy, onSelect: copy } })} />);
  fireEvent.click(screen.getByRole("button", { name: "Copy Email" }));
  expect(copy).toHaveBeenCalledOnce();
  const row = screen.getByRole("link", { name: /Email/ });
  expect(row).toHaveTextContent(/A new address\.\s*Priya Shah/);
  expect(screen.getByRole("link", { name: /Maps/ })).not.toHaveTextContent("A new address");
  window.innerWidth = wide;
});

it("keeps the page's own filter within reach when nothing matches it, and takes it off by itself", () => {
  const onClear = vi.fn();
  const own = { rows: [], tools: <button type="button">Attributes</button>, narrowedBy: { name: "attributes", onClear } };
  const { unmount } = render(<List {...own} emptyTitle="No changes yet" />);
  expect(screen.queryByText("No changes yet")).toBeNull();
  expect(screen.getByText("No matching changes")).toBeInTheDocument();
  expect(screen.getByText("0 changes")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Attributes" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /^Clear/ })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Remove attributes" }));
  expect(onClear).toHaveBeenCalledOnce();
  unmount();
  render(<List {...own} from={{ q: "x" }} />);
  expect(screen.getByRole("button", { name: "Clear search and filters" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Remove attributes" })).toBeInTheDocument();
});
