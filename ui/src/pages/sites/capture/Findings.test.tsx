import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it } from "vitest";

import type { BlockedThing, Capture } from "@/api/sites/captures";
import { Files } from "./Findings";

const found = (blocked?: BlockedThing[], more?: number) =>
  ({ id: "shot_1", path: "/", pictures: [], found: { status: 200, not_found: false, failed: [], notes: [], settled: true, drawn_at: "", blocked, blocked_more: more } }) as unknown as Capture;

// What the page's own policy blocked (#3743): each item with its directive,
// how often, and the hash that allows an inline script.
it("lists what the page's security policy blocked", () => {
  render(<Files capture={found([{ directive: "script-src", address: "inline", count: 2, hash: "sha256-abc=" }, { directive: "img-src", address: "https://pics.example.com/a.png", count: 1 }])} view={{}} />);
  expect(screen.getByRole("heading", { name: "2 items blocked by the page's security policy" })).toBeInTheDocument();
  expect(screen.getAllByRole("listitem").map((x) => x.textContent)).toEqual(["inlinescript-src, 2 times, sha256-abc=", "https://pics.example.com/a.pngimg-src"]);
});

it("says how many items are not listed", () => {
  render(<Files capture={found(Array.from({ length: 50 }, (_, i) => ({ directive: "img-src", address: `/${i}.png`, count: 1 })), 150)} view={{}} />);
  expect(screen.getByRole("heading", { name: "200 items blocked by the page's security policy" })).toBeInTheDocument();
  expect(screen.getAllByRole("listitem")).toHaveLength(5);
  fireEvent.click(screen.getByRole("button", { name: "Show all 50" }));
  expect(screen.getAllByRole("listitem")).toHaveLength(50);
  expect(screen.getByText("150 more items not listed.")).toBeInTheDocument();
});

it("shows nothing for a page whose policy blocked nothing", () => {
  const { container } = render(<Files capture={found()} view={{}} />);
  expect(container).toBeEmptyDOMElement();
});
