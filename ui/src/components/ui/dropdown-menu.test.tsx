import { useRef } from "react";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";

import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "./dropdown-menu";

afterEach(cleanup);

function Page() {
  const box = useRef<HTMLInputElement>(null);
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger>More</DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem onSelect={() => { setTimeout(() => box.current?.focus()); }}>Write</DropdownMenuItem>
          <DropdownMenuItem>Pin</DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
      <input ref={box} aria-label="Text" />
    </>
  );
}

async function choose(item: string) {
  render(<Page />);
  const more = screen.getByRole("button", { name: "More" });
  more.focus();
  fireEvent.keyDown(more, { key: "Enter" });
  fireEvent.click(await screen.findByRole("menuitem", { name: item }));
  await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
  // Radix gives the cursor back in a timer of its own, after the menu is gone.
  await new Promise((done) => setTimeout(done, 20));
}

describe("a menu that closes", () => {
  it("leaves the cursor where the chosen item put it", async () => {
    await choose("Write");
    expect(screen.getByLabelText("Text")).toHaveFocus();
  });

  it("gives the cursor back to its button when nothing took it", async () => {
    await choose("Pin");
    expect(screen.getByRole("button", { name: "More" })).toHaveFocus();
  });
});
