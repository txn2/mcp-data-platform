import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { ListMenu } from "./list-menu";

const openMenu = (name: string) => fireEvent.keyDown(screen.getByRole("button", { name }), { key: "Enter" });

describe("ListMenu", () => {
  it("is a small button with a name of its own in a row", async () => {
    const chosen = vi.fn();
    render(<ListMenu quiet label="+2" said="2 more for Harbor Street" groups={[[{ id: "a", label: "One till is now offline", onSelect: chosen }]]} />);
    expect(screen.getByRole("button", { name: "2 more for Harbor Street" })).toHaveTextContent("+2");
    openMenu("2 more for Harbor Street");
    fireEvent.click(await screen.findByRole("menuitem", { name: "One till is now offline" }));
    expect(chosen).toHaveBeenCalledOnce();
  });

  it("offers one of several choices, and says why something cannot be done", async () => {
    const [change, act] = [vi.fn(), vi.fn()];
    render(<ListMenu label="Views" choices={{ value: "all", onChange: change, sections: [{ options: [{ value: "all", label: "All" }, { value: "mine", label: "Mine" }] }] }} groups={[[{ id: "save", label: "Save", reason: "No changes to save", onSelect: act }]]} />);
    openMenu("Views");
    expect(await screen.findByRole("menuitemradio", { name: "All" })).toBeChecked();
    fireEvent.click(screen.getByRole("menuitem", { name: /^Save/ }));
    expect(act).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("menuitemradio", { name: "Mine" }));
    expect(change).toHaveBeenCalledWith("mine");
  });

  it("is not there without anything to choose", () => {
    render(<ListMenu label="Empty" groups={[[]]} />);
    expect(screen.queryByRole("button")).toBeNull();
  });
});
