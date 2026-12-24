import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { act, render, renderHook, cleanup, waitFor } from "@testing-library/react";
import { askToLeave, hasUnsavedChanges, useLeaveQuestion, useUnsavedChangesGuard } from "./navigationGuard";

/** The question as the frame reads it. */
let frame: { current: ReturnType<typeof useLeaveQuestion> };
const question = () => frame.current;
const answer = (leave: boolean) => {
  const q = question();
  act(() => q.answer(leave));
};

function Form({ dirty }: { dirty: boolean }) {
  useUnsavedChangesGuard(dirty);
  return null;
}

beforeEach(() => {
  frame = renderHook(() => useLeaveQuestion()).result;
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("navigationGuard (#2093)", () => {
  it("lets navigation through when no form is dirty", () => {
    const go = vi.fn();
    render(<Form dirty={false} />);
    askToLeave(go);
    expect(go).toHaveBeenCalledOnce();
    expect(question().open).toBe(false);
  });

  it("asks while a form is dirty, and stays when the answer is no", () => {
    const go = vi.fn();
    render(<Form dirty />);
    act(() => askToLeave(go));
    expect(question().open).toBe(true);
    expect(go).not.toHaveBeenCalled();
    answer(false);
    expect(question().open).toBe(false);
    expect(go).not.toHaveBeenCalled();
    expect(hasUnsavedChanges()).toBe(true);
  });

  it("leaves and forgets the edit when the answer is yes", () => {
    const go = vi.fn();
    render(<Form dirty />);
    act(() => askToLeave(go));
    answer(true);
    expect(go).toHaveBeenCalledOnce();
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
    openEditor("/collections/c1", "/collections/c1/edit");
    render(<Form dirty />);
    window.history.back();
    await waitFor(() => expect(question().open).toBe(true));
    answer(false);
    expect(window.location.pathname).toBe("/collections/c1/edit");
    expect(window.history.state).toMatchObject({ appNav: true, fromName: "Collections" });
    expect(heard).not.toHaveBeenCalled();
    expect(hasUnsavedChanges()).toBe(true);
    // The entry under the form is still the page it was opened from.
    window.history.back();
    await waitFor(() => expect(question().open).toBe(true));
    answer(true);
    await waitFor(() => expect(heard).toHaveBeenCalledTimes(1));
    expect(window.location.pathname).toBe("/collections/c1");
    expect(hasUnsavedChanges()).toBe(false);
  });

  it("is not asked when nothing is unsaved", async () => {
    openEditor("/collections/c1", "/collections/c1/edit");
    render(<Form dirty={false} />);
    window.history.back();
    await waitFor(() => expect(heard).toHaveBeenCalledTimes(1));
    expect(question().open).toBe(false);
  });

  it("closes the Expand view over the form without asking", async () => {
    openEditor("/assets/a1", "/assets/a1?view=full");
    render(<Form dirty />);
    window.history.back();
    await waitFor(() => expect(heard).toHaveBeenCalledTimes(1));
    expect(question().open).toBe(false);
    expect(hasUnsavedChanges()).toBe(true);
  });

  it("lets a form that saved leave in the same step", () => {
    let release = () => {};
    function Saves() {
      release = useUnsavedChangesGuard(true);
      return null;
    }
    render(<Saves />);
    expect(hasUnsavedChanges()).toBe(true);
    release();
    const go = vi.fn();
    askToLeave(go);
    expect(go).toHaveBeenCalledOnce();
    expect(question().open).toBe(false);
  });
});
