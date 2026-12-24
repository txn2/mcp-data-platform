import "@testing-library/jest-dom";
import { afterEach, beforeEach } from "vitest";
import { cleanup, configure } from "@testing-library/react";
import { installMemoryStorage } from "./localStorage";

// How long findBy and waitFor look before they give up. The default of one
// second is shorter than two answers of a mock server take on a machine that
// runs several suites at once. A test that passes never waits this long.
configure({ asyncUtilTimeout: 10_000 });

// Every test opens on an empty localStorage and sessionStorage of its own, the
// same under every Node the suite runs on (#1976). See ./localStorage.ts.
beforeEach(() => {
  installMemoryStorage();
});

// A Radix focus scope schedules its "focus moved away on unmount" event on a
// zero-delay timer *during* unmount, and builds the event when the timer fires.
// Left pending when a test file finishes, it fires against a torn-down jsdom
// realm and vitest reports an unhandled "parameter 1 is not of type 'Event'"
// against whichever file happened to render a dialog last. Unmount and let
// those timers run while the realm the elements belong to is still alive.
afterEach(async () => {
  cleanup();
  await new Promise((resolve) => setTimeout(resolve, 0));
});

// jsdom has no ResizeObserver, which recharts' ResponsiveContainer
// requires. Stub it so components that render charts can be tested.
class ResizeObserverStub {
  observe(): void {}
  unobserve(): void {}
  disconnect(): void {}
}
globalThis.ResizeObserver =
  globalThis.ResizeObserver ?? (ResizeObserverStub as unknown as typeof ResizeObserver);

// Radix listboxes (ui/select) capture the pointer while a menu is open and
// scroll the active item into view. jsdom implements neither, so opening a
// Select in a test throws before the options render.
HTMLElement.prototype.hasPointerCapture ??= () => false;
HTMLElement.prototype.setPointerCapture ??= () => {};
HTMLElement.prototype.releasePointerCapture ??= () => {};
HTMLElement.prototype.scrollIntoView ??= () => {};
