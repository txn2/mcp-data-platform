import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { useOpenedFrom } from "./openedFrom";

afterEach(cleanup);

let opened: ReturnType<typeof useOpenedFrom>;

function Page() {
  opened = useOpenedFrom();
  return (
    <>
      <button type="button">Open</button>
      <h1 tabIndex={-1}>Next page</h1>
      <div role="dialog" aria-label="Under it" tabIndex={-1} />
      <section aria-label="Card"><button type="button">Close</button></section>
    </>
  );
}

/** The window was opened from the button, and the cursor went into it and was lost when it closed. */
function openAndClose() {
  render(<Page />);
  const opener = screen.getByRole("button", { name: "Open" });
  opener.focus();
  opened.remember();
  opener.blur();
  return opener;
}

describe("the cursor after a window closes", () => {
  it("goes back to what opened it", () => {
    const opener = openAndClose();
    opened.goBack();
    expect(opener).toHaveFocus();
  });

  it("stays where the next page has put it", () => {
    openAndClose();
    const title = screen.getByRole("heading", { name: "Next page" });
    title.focus();
    opened.goBack();
    expect(title).toHaveFocus();
  });

  it("goes back from a part that is still there while it closes", () => {
    const opener = openAndClose();
    screen.getByRole("button", { name: "Close" }).focus();
    opened.goBack(screen.getByRole("region", { name: "Card" }));
    expect(opener).toHaveFocus();
  });

  it("goes back into the window under it, which holds the cursor on its frame", () => {
    const opener = openAndClose();
    screen.getByRole("dialog", { name: "Under it" }).focus();
    opened.goBack();
    expect(opener).toHaveFocus();
  });
});
