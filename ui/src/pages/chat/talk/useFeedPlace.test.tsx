import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { useFeedPlace } from "./useFeedPlace";

const BOX = 500;

/** A chat of a height that the test sets, which scrolls no further than a browser lets it. */
function chatOf(height: number) {
  const now = { height, y: 0 };
  function Chat() {
    const place = useFeedPlace(undefined);
    return (
      <>
        <div ref={place.box} role="log" onScroll={place.onScroll}><div ref={place.inner}><p data-message="m1">Hello</p></div></div>
        <button type="button" onClick={place.toEnd}>Open</button>
        <output>{String(place.atEnd)}</output>
      </>
    );
  }
  render(<Chat />);
  const log = screen.getByRole("log");
  Object.defineProperties(log, {
    clientHeight: { get: () => BOX },
    scrollHeight: { get: () => now.height },
    scrollTop: { get: () => now.y, set: (to: number) => { now.y = Math.max(0, Math.min(to, now.height - BOX)); } },
  });
  act(() => screen.getByRole("button").click());
  return {
    now,
    scrolled: () => fireEvent.scroll(log),
    atEnd: () => [now.y === now.height - BOX, screen.getByRole("status").textContent],
  };
}

describe("a chat that is at its end", () => {
  it("stays there when a picture takes its space before the chat hears of its own scrolling", () => {
    const chat = chatOf(1000);
    chat.now.height = 1229;
    chat.scrolled();
    expect(chat.atEnd()).toEqual([true, "true"]);
  });

  it("is left by a reader who scrolls up, also while it grows", () => {
    const chat = chatOf(1000);
    chat.now.y = 300;
    chat.now.height = 1229;
    chat.scrolled();
    expect([chat.now.y, ...chat.atEnd()]).toEqual([300, false, "false"]);
  });

  it("does not jump for a reader who is close to it", () => {
    const chat = chatOf(1000);
    chat.now.y = 440;
    chat.scrolled();
    chat.now.y = 460;
    chat.scrolled();
    expect([chat.now.y, chat.atEnd()[1]]).toEqual([460, "true"]);
  });
});
