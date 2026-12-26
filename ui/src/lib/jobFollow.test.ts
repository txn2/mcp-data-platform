import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { followJob, jobOnScreen, type JobEnd } from "./jobFollow";
import { holdToast, hushToast, releaseToast, toast, useToastState } from "./toast";

const shown = () => useToastState.getState().shown?.text;
const END: JobEnd = { text: "Version 15 is on staging", openLabel: "Open staging", open: () => {} };

beforeEach(() => vi.useFakeTimers());
afterEach(() => {
  hushToast();
  vi.useRealTimers();
});

describe("work that ends after the person left", () => {
  it("is asked about until it ends, also after a refusal, and then said once", async () => {
    const check = vi.fn<() => Promise<JobEnd | null>>().mockResolvedValueOnce(null).mockRejectedValueOnce(new Error("offline")).mockResolvedValue(END);
    followJob({ id: "a", check, every: 100 });
    followJob({ id: "a", check, every: 100 });
    await vi.advanceTimersByTimeAsync(250);
    expect(shown()).toBeUndefined();
    await vi.advanceTimersByTimeAsync(1000);
    expect(check).toHaveBeenCalledTimes(3);
    expect(shown()).toBe("Version 15 is on staging");
  });

  it("says nothing where the page shows it already", async () => {
    const gone = jobOnScreen("b");
    followJob({ id: "b", check: async () => END, every: 100 });
    await vi.advanceTimersByTimeAsync(200);
    expect(shown()).toBeUndefined();
    gone();
    followJob({ id: "b", check: async () => END, every: 100 });
    await vi.advanceTimersByTimeAsync(200);
    expect(shown()).toBe("Version 15 is on staging");
  });

  it("does not say an end again that the page has shown, though the person went on since", async () => {
    toast({ text: "stage has release 43", undo: () => {} });
    followJob({ id: "d", check: async () => END, every: 100 });
    const running = jobOnScreen("d");
    running();
    jobOnScreen("d", true)();
    await vi.advanceTimersByTimeAsync(200);
    expect(shown()).toBe("stage has release 43");
  });

  it("is given up when asked", async () => {
    const check = vi.fn(async () => END);
    followJob({ id: "c", check, every: 100 })();
    await vi.advanceTimersByTimeAsync(500);
    expect(check).not.toHaveBeenCalled();
  });
});

describe("the message at the bottom", () => {
  it("goes by itself, later when there is something to press", () => {
    toast({ text: "Saved" });
    vi.advanceTimersByTime(6_000);
    expect(shown()).toBeUndefined();
    toast({ text: "Deleted", undo: () => {} });
    vi.advanceTimersByTime(6_000);
    expect(shown()).toBe("Deleted");
    vi.advanceTimersByTime(4_000);
    expect(shown()).toBeUndefined();
  });

  it("stays while somebody is on it", () => {
    toast({ text: "Saved" });
    holdToast();
    vi.advanceTimersByTime(60_000);
    expect(shown()).toBe("Saved");
    releaseToast();
    vi.advanceTimersByTime(6_000);
    expect(shown()).toBeUndefined();
  });
});
