import { useRef } from "react";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { History } from "lucide-react";
import { afterEach, expect, it, vi } from "vitest";

import { ListSheet, StepButtons, useLetterKeys } from "./list-sheet";

afterEach(cleanup);

const sheet = (more: Partial<React.ComponentProps<typeof ListSheet>> = {}) => (
  <ListSheet id="7" icon={History} title="Change" name="Email" what="This change" onAgain={vi.fn()} onClose={vi.fn()} {...more}>
    <input aria-label="Note" />
    <div role="menu"><button type="button">Copy</button></div>
  </ListSheet>
);
const key = (target: Element | Document, k: string, more = {}) => fireEvent.keyDown(target, { key: k, ...more });

it("goes through the list with its buttons and with J and K, and says where it is", () => {
  const onStep = vi.fn();
  render(sheet({ steps: { at: 1, total: 3, onStep } }));
  expect(screen.getByRole("status")).toHaveTextContent("2 of 3: Email");
  fireEvent.click(screen.getByRole("button", { name: "Next" }));
  key(document.body, "k");
  key(screen.getByRole("dialog"), "j");
  expect(onStep.mock.calls).toEqual([[1], [-1], [1]]);
});

it("leaves J and K to a field, a menu and the browser", () => {
  const onStep = vi.fn();
  render(sheet({ steps: { at: 1, total: 3, onStep } }));
  key(screen.getByRole("textbox", { name: "Note" }), "j");
  key(screen.getByRole("button", { name: "Copy" }), "j");
  key(document.body, "k", { metaKey: true });
  key(document.body, "x");
  expect(onStep).not.toHaveBeenCalled();
});

it("stops at both ends", () => {
  const onStep = vi.fn();
  const { rerender } = render(sheet({ steps: { at: 0, total: 2, onStep } }));
  key(document.body, "k");
  expect(screen.getByRole("button", { name: "Previous" })).toHaveAttribute("aria-disabled", "true");
  rerender(sheet({ steps: { at: 1, total: 2, onStep } }));
  key(document.body, "j");
  expect(screen.getByRole("button", { name: "Next" })).toHaveAttribute("aria-disabled", "true");
  expect(onStep).not.toHaveBeenCalled();
});

it("says that it loads, did not load, or is not there any more", () => {
  const [onAgain, onClose] = [vi.fn(), vi.fn()];
  const { rerender } = render(sheet({ load: "loading" }));
  expect(screen.getByText("Loading")).toBeInTheDocument();
  rerender(sheet({ load: "failed", onAgain }));
  expect(screen.getByRole("alert")).toHaveTextContent("This change could not be loaded");
  fireEvent.click(screen.getByRole("button", { name: "Try again" }));
  expect(onAgain).toHaveBeenCalled();
  rerender(sheet({ load: "gone", onClose }));
  expect(screen.getByText("This change was not found")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Show the list" }));
  expect(onClose).toHaveBeenCalled();
});

it("steps through a list from the head of a page", () => {
  const onStep = vi.fn();
  const { rerender, container } = render(<StepButtons steps={{ at: 0, total: 3, onStep }} />);
  expect(screen.getByRole("status")).toHaveTextContent("1 of 3");
  fireEvent.click(screen.getByRole("button", { name: "The next one (J)" }));
  key(document.body, "k");
  key(document.body, "j");
  expect(onStep.mock.calls).toEqual([[1], [1]]);
  rerender(<StepButtons steps={{ at: 0, total: 1, onStep }} />);
  expect(container).toBeEmptyDOMElement();
});

it("takes a letter for an action, and does not type it into what opens", () => {
  const act = vi.fn();
  function Page() {
    const home = useRef<HTMLDivElement>(null);
    useLetterKeys({ a: act }, home);
    return <div ref={home}><input aria-label="Note" /></div>;
  }
  render(<Page />);
  expect(key(document.body, "a")).toBe(false);
  expect(key(screen.getByRole("textbox"), "a")).toBe(true);
  expect(key(document.body, "a", { repeat: true })).toBe(true);
  expect(act).toHaveBeenCalledTimes(1);
});
