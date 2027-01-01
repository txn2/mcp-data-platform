import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { isInFront } from "./front";

const at = (address: string) => window.history.replaceState({}, "", address);

beforeEach(() => void vi.spyOn(document, "hasFocus").mockReturnValue(true));
afterEach(() => {
  vi.restoreAllMocks();
  at("/");
});

it.each([
  // Another conversation of the Inbox is another item, however either address names it.
  ["/portal/feedback#thread-t1", "/portal/feedback?thread=t2#recent", false],
  ["/portal/feedback#thread-t1", "/portal/feedback#thread-t2", false],
  ["/portal/feedback#thread-t1", "/portal/feedback?thread=t1#recent", true],
  ["/portal/feedback#thread-t1", "/portal/feedback#thread-t1", true],
  ["/portal/feedback?open=access_request-1#waiting", "/portal/feedback?open=access_request-2#waiting", false],
  ["/portal/feedback?open=access_request-1#waiting", "/portal/feedback?open=access_request-1&q=x#waiting", true],
  // The list alone shows none of them.
  ["/portal/feedback#thread-t1", "/portal/feedback#recent", false],
  ["/portal/feedback#notifications", "/portal/feedback#notifications", false],
  // A comment is on the page of its item.
  ["/portal/projects/p1/work/WEB-12#thread-t1", "/portal/projects/p1/work/WEB-12", true],
  ["/portal/projects/p1/work/WEB-12#thread-t1", "/portal/projects/p1/work/WEB-12?x=1#comment-9", true],
  ["/portal/projects/p1/work/WEB-12", "/portal/projects/p1/work/WEB-13", false],
  ["/portal/projects/p1/discussions/t1#thread-t1", "/portal/projects/p1/discussions/t2", false],
])("an alert to %s, with %s open: %s", (alert, open, front) => {
  at(open);
  expect(isInFront(alert)).toBe(front);
});

it("is in front of nobody while the window is not", () => {
  at("/portal/assets/a1");
  expect(isInFront("/portal/assets/a1")).toBe(true);
  vi.mocked(document.hasFocus).mockReturnValue(false);
  expect(isInFront("/portal/assets/a1")).toBe(false);
});
