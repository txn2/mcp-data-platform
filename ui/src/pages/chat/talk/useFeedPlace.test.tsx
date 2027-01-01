import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { useFeedPlace } from "./useFeedPlace";

const BOX = 500;

/**
 * A chat of a height that the test sets, which scrolls no further than a browser lets
 * it. What is new begins at `line`.
 */
function chatOf(height: number, line?: number) {
  const now = { height, y: 0, line };
  function Chat({ messages }: { messages: string[] }) {
    const place = useFeedPlace(messages);
    return (
      <>
        <div ref={place.box} role="log" onScroll={place.onScroll}>
          <div ref={place.inner}>{line !== undefined && <hr data-new />}{messages.map((m) => <p key={m} data-message={m}>{m}</p>)}</div>
        </div>
        <button type="button" onClick={line === undefined ? place.toEnd : place.open}>Open</button>
        <output>{String(place.atEnd)}</output>
      </>
    );
  }
  const { rerender } = render(<Chat messages={["m1"]} />);
  const log = screen.getByRole("log");
  Object.defineProperties(log, {
    clientHeight: { get: () => BOX },
    scrollHeight: { get: () => now.height },
    scrollTop: { get: () => now.y, set: (to: number) => { now.y = Math.max(0, Math.min(to, now.height - BOX)); } },
  });
  const mark = log.querySelector("hr");
  if (mark) mark.getBoundingClientRect = () => ({ top: (now.line ?? 0) - now.y }) as DOMRect;
  act(() => screen.getByRole("button").click());
  return {
    now,
    wrote: (more: number) => { now.height += more; rerender(<Chat messages={["m1", "m2"]} />); },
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
    chat.now.y = 480;
    chat.scrolled();
    chat.now.y = 490;
    chat.scrolled();
    expect([chat.now.y, chat.atEnd()[1]]).toEqual([490, "true"]);
  });
});

describe("a chat that opens", () => {
  it("is at its first new message where the new ones do not fit", () => {
    const chat = chatOf(3000, 2000);
    expect([chat.now.y, chat.atEnd()[1]]).toEqual([2000, "false"]);
  });

  it("is not at its end while its last message is below the screen", () => {
    const chat = chatOf(3000, 2440);
    expect([chat.now.y, chat.atEnd()[1]]).toEqual([2440, "false"]);
  });

  it("is at its end where they fit", () => {
    expect(chatOf(3000, 2600).atEnd()).toEqual([true, "true"]);
  });

  it("goes to the first new one when a picture pushes that off the screen", () => {
    const chat = chatOf(3000, 2600);
    chat.now.height = 3400;
    chat.scrolled();
    expect([chat.now.y, chat.atEnd()[1]]).toEqual([2600, "false"]);
  });

  it("stays at the first new one when what is above it grows", () => {
    const chat = chatOf(3000, 2000);
    Object.assign(chat.now, { height: 3200, line: 2200 });
    chat.scrolled();
    expect(chat.now.y).toBe(2200);
  });

  it("finds it again when the browser moved it because something got shorter", () => {
    const chat = chatOf(3000, 2480);
    Object.assign(chat.now, { height: 2900, y: 2400, line: 2380 });
    chat.scrolled();
    Object.assign(chat.now, { height: 3100, line: 2480 });
    chat.scrolled();
    expect(chat.now.y).toBe(2480);
  });

  it("is the reader's once they scroll, in either direction", () => {
    for (const y of [1500, 2300]) {
      const chat = chatOf(3000, 2000);
      chat.now.y = y;
      chat.scrolled();
      chat.now.height = 3200;
      chat.scrolled();
      expect(chat.now.y).toBe(y);
      cleanup();
    }
  });

  it("goes along with what is written from then on", () => {
    const chat = chatOf(3000, 2600);
    chat.wrote(300);
    chat.scrolled();
    expect(chat.atEnd()).toEqual([true, "true"]);
  });
});
