import { useState } from "react";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { History } from "lucide-react";
import { afterEach, expect, it, vi } from "vitest";

import { EMPTY_LIST, type ListState } from "@/lib/list";
import { ListPage } from "./list";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const FILTERS = ["Owner", "Status", "Project", "Category", "Tag", "Kind", "Team", "Place"];

function List({ count }: { count: number }) {
  const [state, setState] = useState<ListState>(EMPTY_LIST);
  return (
    <ListPage
      title="Automations"
      nouns={["automation", "automations"]}
      icon={History}
      folds
      state={state}
      onState={setState}
      startSort={{ key: "name", dir: "asc" }}
      rows={[{ id: "1", name: "Report" }]}
      total={1}
      all={1}
      rowOf={(r) => ({ id: r.id, name: r.name, href: "/portal/x", line: [] })}
      columns={[]}
      filters={FILTERS.map((label) => ({ id: label, label, options: [{ value: "One", count }] }))}
      searchLabel="Search automations"
      empty="No automations."
    />
  );
}

it("keeps the filters open when an answer makes the bar too long for one line", async () => {
  // A browser without layout: the last thing in the bar goes to a second line once the bar is too long.
  let long = false;
  vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockReturnValue(36);
  vi.spyOn(HTMLElement.prototype, "offsetTop", "get").mockImplementation(function (this: HTMLElement) {
    return long && this.classList.contains("ml-auto") ? 44 : 0;
  });
  const { rerender } = render(<List count={1} />);
  fireEvent.click(screen.getByRole("button", { name: "More filters" }));
  const filters = await screen.findByRole("dialog", { name: "Filters" });

  long = true;
  rerender(<List count={2} />);
  expect(filters).toBeInTheDocument();
  fireEvent.click(within(filters).getAllByRole("checkbox")[0]!);
  expect(filters).toBeInTheDocument();

  // The bar folds once they are closed.
  fireEvent.click(within(filters).getByRole("button", { name: /^Show / }));
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(screen.getByRole("button", { name: /^Filters/ })).toBeInTheDocument();
});
