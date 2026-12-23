import { cleanup, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { afterEach, expect, it, vi } from "vitest";
import type { Resource } from "@/api/resources/types";
import { Listing } from "./Listing";
import type { Entry } from "./model";
import type { FmSelection } from "./useFmSelection";

// A file with times on sites carries what sites do with it now, in a column a
// listing has only while a file in it does (#3253).

afterEach(cleanup);

const file = (id: string, over: Partial<Resource> = {}): Entry => ({
  kind: "file",
  key: id,
  name: `${id}.json`,
  resource: {
    id, scope: "global", scope_id: "", path: "news", filename: `${id}.json`, display_name: id, description: "", mime_type: "application/json", size_bytes: 10,
    s3_key: "k", uri: `mcp://global/news/${id}.json`, tags: [], uploader_sub: "u", uploader_email: "u@example.com", created_at: "2026-12-01T00:00:00Z", updated_at: "2026-12-01T00:00:00Z", ...over,
  },
}) as Entry;

const selection = { keys: [], focus: null, has: () => false, toggle: vi.fn(), add: vi.fn(), clear: vi.fn() } as unknown as FmSelection;
const handlers = { onClick: vi.fn(), onOpen: vi.fn(), onContextMenu: vi.fn(), onDragStart: vi.fn(), accepts: () => false, onDrop: vi.fn(), onReveal: vi.fn() };

function show(entries: Entry[], viewMode: "table" | "grid" = "table") {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Listing entries={entries} viewMode={viewMode} flat={false} root={{ scope: "global", scope_id: "" } as never} admin={false} selection={selection} sort="name" onSort={vi.fn()} edit={null} handlers={handlers} />
    </QueryClientProvider>,
  );
}

const ended = file("ended", { visible_until: "2026-01-02T00:00:00Z" });

it("has an On sites column only when a file's times say something", () => {
  show([file("plain"), file("since", { visible_from: "2020-01-01T00:00:00Z" })]);
  expect(screen.queryByRole("columnheader", { name: "On sites" })).toBeNull();
  cleanup();
  show([file("plain"), ended]);
  expect(screen.getByRole("columnheader", { name: "On sites" })).toBeTruthy();
  expect(within(screen.getByTestId("row-ended")).getAllByText(/^Hidden since /)).toHaveLength(2); // under the name at phone width, else in the column
  expect(within(screen.getByTestId("row-plain")).queryByText(/Hidden|Shows|Showing/)).toBeNull();
});

it("says it on a tile too", () => {
  show([ended], "grid");
  expect(within(screen.getByTestId("tile-ended")).getByText(/^Hidden since /)).toBeTruthy();
});
