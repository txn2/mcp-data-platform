import { useState } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";

import { Sheet } from "./sheet";

afterEach(cleanup);

function Finding({ onClose }: { onClose: () => void }) {
  const [words, setWords] = useState("");
  return (
    <Sheet open onClose={onClose} title="Move to">
      <input type="search" aria-label="Search a folder" value={words} onChange={(e) => setWords(e.target.value)} />
      <p>{words ? `Folders with ${words}` : "All folders"}</p>
    </Sheet>
  );
}

describe("Escape in a panel", () => {
  it("empties a search box that has words, and closes the panel the next time", () => {
    const onClose = vi.fn();
    render(<Finding onClose={onClose} />);
    const box = screen.getByRole("searchbox", { name: "Search a folder" });
    fireEvent.change(box, { target: { value: "reports" } });
    expect(screen.getByText("Folders with reports")).toBeInTheDocument();

    fireEvent.keyDown(box, { key: "Escape" });
    expect(onClose).not.toHaveBeenCalled();
    expect(box).toHaveValue("");
    expect(screen.getByText("All folders")).toBeInTheDocument();

    fireEvent.keyDown(box, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
