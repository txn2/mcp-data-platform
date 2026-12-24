import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { Hint } from "@/components/ui/hint";

afterEach(cleanup);

const text = () => screen.queryByRole("tooltip");

function open() {
  render(<Hint text="Saves every hour"><button type="button">Save</button></Hint>);
  return screen.getByRole("button", { name: "Save" });
}

describe("the text of a control", () => {
  it("stays while the page scrolls to a control the keyboard reached", async () => {
    const button = open();
    act(() => button.focus());
    expect(await screen.findByRole("tooltip")).toHaveTextContent("Saves every hour");
    fireEvent.scroll(document);
    expect(text()).toHaveTextContent("Saves every hour");
    act(() => button.blur());
    await waitFor(() => expect(text()).toBeNull());
  });

  it("closes on a scroll when it was only pointed at", async () => {
    fireEvent.pointerMove(open(), { pointerType: "mouse" });
    await screen.findByRole("tooltip");
    fireEvent.scroll(document);
    await waitFor(() => expect(text()).toBeNull());
  });

  it("closes on Escape with the keyboard still on the control", async () => {
    const button = open();
    act(() => button.focus());
    await screen.findByRole("tooltip");
    fireEvent.keyDown(button, { key: "Escape" });
    await waitFor(() => expect(text()).toBeNull());
  });
});
