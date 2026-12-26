import { render } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { When } from "./values";

afterEach(() => { vi.useRealTimers(); });

it("measures a new moment from now, and not from when it was first shown", () => {
  vi.useFakeTimers({ now: new Date("2026-03-02T10:00:00Z") });
  const page = render(<When at="2026-03-02T09:00:00Z" />);
  const said = () => page.container.querySelector("time")!.textContent;
  expect(said()).toBe("1 hour ago");
  vi.setSystemTime(new Date("2026-03-02T10:00:50Z"));
  page.rerender(<When at="2026-03-02T10:00:48Z" />);
  expect(said()).toBe("just now");
});
