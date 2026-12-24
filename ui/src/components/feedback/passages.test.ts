import { afterEach, describe, expect, it, vi } from "vitest";
import { choosePassage, findPassage, passages, placeOf, quoteFrom, showsWholeText } from "./passages";

const page = (html: string) => {
  document.body.innerHTML = `<div data-feedback-anchorable class="prose">${html}</div><p>outside</p>`;
  return document.querySelector("[data-feedback-anchorable]")!;
};

afterEach(() => {
  document.body.innerHTML = "";
});

describe("a passage", () => {
  it("is found again across formatting, and not when it is gone", () => {
    page("<p>Sales were <b>4.2% higher</b> than before.</p>");
    const range = findPassage({ type: "text_quote", exact: "were 4.2% higher than" });
    expect(range?.toString()).toBe("were 4.2% higher than");
    expect(findPassage({ type: "text_quote", exact: "4.9%" })).toBeNull();
    expect(showsWholeText()).toBe(true);
  });

  it("is the one with the same words around it, when it is there twice", () => {
    const full = "North rose. South rose.";
    expect(placeOf(full, { type: "text_quote", exact: "rose", prefix: "South " })).toBe(18);
    expect(placeOf(full, { type: "text_quote", exact: "rose", prefix: "East " })).toBe(6);
  });

  it("is kept with what stands around it, and never longer than can be quoted", () => {
    const text = page("<p>One. Two. Three.</p>");
    expect(quoteFrom(text, " Two. ")).toEqual({ type: "text_quote", exact: "Two.", prefix: "One. ", suffix: " Three." });
    expect(quoteFrom(text, "x".repeat(900))?.exact).toHaveLength(400);
    expect(quoteFrom(text, "  ")).toBeNull();
  });
});

describe("choosing a passage by pressing it", () => {
  it("offers each passage of the item once, and none outside it", () => {
    page("<p>One</p><ul><li><p>Two</p></li></ul><p> </p>");
    expect(passages().map((p) => p.textContent)).toEqual(["One", "Two"]);
  });

  it("takes a press or a key, follows no link, and leaves the page as it was", () => {
    page('<p>One</p><p style="color: red">See <a href="#x">the rule</a></p>');
    const before = document.body.innerHTML;
    const chosen = vi.fn();
    const stop = choosePassage(chosen, vi.fn());
    expect(document.activeElement?.textContent).toBe("One");
    const press = new MouseEvent("click", { bubbles: true, cancelable: true });
    document.querySelector("a")!.dispatchEvent(press);
    expect(press.defaultPrevented).toBe(true);
    expect(chosen).toHaveBeenCalledWith(expect.objectContaining({ exact: "See the rule" }));
    document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true, cancelable: true }));
    expect(chosen).toHaveBeenLastCalledWith(expect.objectContaining({ exact: "One" }));
    stop();
    expect(document.body.innerHTML).toBe(before);
  });

  it("is given up with Escape", () => {
    page("<p>One</p>");
    const cancel = vi.fn();
    const stop = choosePassage(vi.fn(), cancel);
    document.activeElement!.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(cancel).toHaveBeenCalled();
    stop();
  });
});
