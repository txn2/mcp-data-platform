import { render, screen } from "@testing-library/react";
import { Table2 } from "lucide-react";
import { act } from "react";
import { afterEach, expect, it, vi } from "vitest";

import { Diagram } from "./diagram";

const NAME = "Sales of every store by day, week and month, with returns and gift cards";

const draw = () =>
  render(<Diagram title="Near by" heads={["Tables", "Tables made from them"]} none="Nothing" data={{
    nodes: [{ id: "a", name: NAME, kind: "Table", icon: Table2, column: 0 }, { id: "b", name: "Stores", kind: "Table", icon: Table2, column: 1 }],
    edges: [{ from: "a", to: "b" }],
  }} />);

const reach = (name: RegExp) => act(async () => screen.getByRole("button", { name }).focus());

afterEach(() => vi.restoreAllMocks());

it("shows the whole name of a box when it is cut", async () => {
  vi.spyOn(HTMLElement.prototype, "scrollWidth", "get").mockReturnValue(400);
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(120);
  draw();
  await reach(/^Sales of every store/);
  expect(await screen.findByRole("tooltip")).toHaveTextContent(NAME);
});

it("shows nothing more when the name fits", async () => {
  draw();
  await reach(/^Stores/);
  expect(screen.queryByRole("tooltip")).toBeNull();
});
