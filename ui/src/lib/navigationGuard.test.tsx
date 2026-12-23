import { describe, it, expect, vi, afterEach } from "vitest";
import { render, cleanup, waitFor } from "@testing-library/react";
import { confirmLeave, hasUnsavedChanges, useUnsavedChangesGuard, DISCARD_PROMPT } from "./navigationGuard";

function Form({ dirty }: { dirty: boolean }) {
  useUnsavedChangesGuard(dirty);
  return null;
}

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("navigationGuard (#2093)", () => {
  it("lets navigation through when no form is dirty", () => {
    const confirm = vi.spyOn(window, "confirm");
    render(<Form dirty={false} />);
    expect(confirmLeave()).toBe(true);
    expect(confirm).not.toHaveBeenCalled();
  });

  it("asks while a form is dirty, and stays when the answer is no", () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    render(<Form dirty />);
    expect(hasUnsavedChanges()).toBe(true);
    expect(confirmLeave()).toBe(false);
    expect(confirm).toHaveBeenCalledWith(DISCARD_PROMPT);
    expect(hasUnsavedChanges()).toBe(true);
  });

  it("leaves and forgets the edit when the answer is yes", () => {
    vi.spyOn(window, "confirm").mockReturnValue(true);
    render(<Form dirty />);
    expect(confirmLeave()).toBe(true);
    expect(hasUnsavedChanges()).toBe(false);
  });

  it("releases a form that saves or unmounts, and asks the browser on unload while dirty", () => {
    const { rerender, unmount } = render(<Form dirty />);
    const ev = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(ev);
    expect(ev.defaultPrevented).toBe(true);
    rerender(<Form dirty={false} />);
    expect(hasUnsavedChanges()).toBe(false);
    rerender(<Form dirty />);
    unmount();
    expect(hasUnsavedChanges()).toBe(false);
    const after = new Event("beforeunload", { cancelable: true });
    window.dispatchEvent(after);
    expect(after.defaultPrevented).toBe(false);
  });
});

// Back and Forward are heard after the address changed, so staying has to put
// the form's own entry back and keep the shell from hearing of the move (#3552).
describe("Back with unsaved changes (#3552)", () => {
  const heard = vi.fn();

  function openEditor(from: string, at: string) {
    window.history.replaceState({ appNav: true }, "", from);
    window.history.pushState({ appNav: true, fromName: "Collections" }, "", at);
    heard.mockClear();
    window.addEventListener("popstate", heard);
  }

  afterEach(() => {
    window.removeEventListener("popstate", heard);
    window.history.replaceState(null, "", "/");
  });

  it("stays on the form, at its own address, when the answer is no", async () => {
    const confirm = vi.spyOn(window, "confirm").mockReturnValue(false);
    openEditor("/collections/c1", "/collections/c1/edit");
    render(<Form dirty />);
    window.history.back();
    await waitFor(() => expect(confirm).toHaveBeenCalledWith(DISCARD_PROMPT));
    expect(window.location.pathname).toBe("/collections/c1/edit");
    expect(window.history.state).toMatchObject({ appNav: true, fromName: "Collections" });
    expect(heard).not.toHaveBeenCalled();
    expect(hasUnsavedChanges()).toBe(true);
    // The entry under the form is still the page it was opened from.
    confirm.mockReturnValue(true);
    window.history.back();
    await waitFor(() => expect(heard).toHaveBeenCalledTimes(1));
    expect(window.location.pathname).toBe("/collections/c1");
    expect(hasUnsavedChanges()).toBe(false);
  });

  it("is not asked when nothing is unsaved", async () => {
    const confirm = vi.spyOn(window, "confirm");
    openEditor("/collections/c1", "/collections/c1/edit");
    render(<Form dirty={false} />);
    window.history.back();
    await waitFor(() => expect(heard).toHaveBeenCalledTimes(1));
    expect(confirm).not.toHaveBeenCalled();
  });

  it("closes the Expand view over the form without asking", async () => {
    const confirm = vi.spyOn(window, "confirm");
    openEditor("/assets/a1", "/assets/a1?view=full");
    render(<Form dirty />);
    window.history.back();
    await waitFor(() => expect(heard).toHaveBeenCalledTimes(1));
    expect(confirm).not.toHaveBeenCalled();
    expect(hasUnsavedChanges()).toBe(true);
  });

  it("lets a form that saved leave in the same step", () => {
    const confirm = vi.spyOn(window, "confirm");
    let release = () => {};
    function Saves() {
      release = useUnsavedChangesGuard(true);
      return null;
    }
    render(<Saves />);
    expect(hasUnsavedChanges()).toBe(true);
    release();
    expect(confirmLeave()).toBe(true);
    expect(confirm).not.toHaveBeenCalled();
  });
});
