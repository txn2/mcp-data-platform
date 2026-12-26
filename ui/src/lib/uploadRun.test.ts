import { describe, expect, it, vi } from "vitest";

import type { UploadRules } from "./upload";
import { UploadRun, roomFor, type SendOptions } from "./uploadRun";

const RULES: UploadRules = { maxSize: 100, maxCount: 50, there: ["here.txt"], taken: ["new", "both", "skip"] };
const files = (...names: string[]) => names.map((name) => ({ name, size: 10 }));

/** Holds every file until the test lets it go. */
function held(rules = RULES) {
  const open = new Map<string, { done: () => void; fail: (why: Error) => void; options: SendOptions }>();
  const onEnd = vi.fn();
  const run = new UploadRun({ rules, onEnd, atOnce: 2, send: (f, options) => new Promise((done, fail) => {
    open.set(f.name, { done, fail, options });
    options.signal.addEventListener("abort", () => fail(new Error("aborted")));
  }) });
  const states = () => Object.fromEntries(run.get().files.map((f) => [f.name, f.state]));
  return { run, open, onEnd, states };
}
const tick = () => new Promise((r) => setTimeout(r));

describe("UploadRun", () => {
  it("sends a few at a time and one that fails does not stop the others", async () => {
    const { run, open, onEnd, states } = held();
    run.add(files("a", "b", "c"));
    run.start();
    expect(states()).toEqual({ a: "sending", b: "sending", c: "waiting" });
    open.get("a")!.fail(new TypeError("Failed to fetch"));
    await tick();
    expect(states()).toEqual({ a: "failed", b: "sending", c: "sending" });
    expect(run.get().files[0]!.why).toBe("The connection was lost");
    open.get("b")!.done();
    open.get("c")!.done();
    await tick();
    expect(run.get()).toMatchObject({ running: false, ended: true });
    expect(onEnd).toHaveBeenCalledOnce();
  });

  it("sends again only what is asked for", async () => {
    const { run, open, states } = held();
    run.add(files("a", "b"));
    run.start();
    open.get("a")!.done();
    open.get("b")!.fail(new Error("The disk is full."));
    await tick();
    expect(run.get().files[1]!.why).toBe("The disk is full");
    open.clear();
    run.retry();
    expect([...open.keys()]).toEqual(["b"]);
    expect(states()).toEqual({ a: "done", b: "sending" });
  });

  it("cuts off what is under way when it is stopped, and says so once", async () => {
    const { run, open, onEnd, states } = held();
    run.add(files("a", "b", "c"));
    run.start();
    open.get("a")!.done();
    await tick();
    run.stopAll();
    await tick();
    expect(states()).toEqual({ a: "done", b: "stopped", c: "stopped" });
    expect(open.get("b")!.options.signal.aborted).toBe(true);
    expect(onEnd).toHaveBeenCalledOnce();
  });

  it("waits while there is no connection, and goes on by itself", async () => {
    const { run, open, states } = held();
    run.add(files("a", "b", "c"));
    run.start();
    run.setOffline(true);
    open.get("a")!.fail(new TypeError("Failed to fetch"));
    await tick();
    expect(states()["a"]).toBe("waiting");
    expect(run.get().running).toBe(true);
    open.get("b")!.done();
    await tick();
    run.setOffline(false);
    expect(states()).toEqual({ a: "sending", b: "done", c: "sending" });
  });

  it("adds to a run what needs no answer", () => {
    const { run, states } = held();
    run.add(files("a"));
    run.start();
    run.add(files("b", "here.txt"));
    expect(states()).toEqual({ a: "sending", b: "sending", "here.txt": "ready" });
  });

  it("sends under the name that was chosen", () => {
    const { run, open } = held();
    run.add(files("here.txt"));
    run.choose([run.get().files[0]!.id], "both");
    run.start();
    expect(open.get("here.txt")!.options).toMatchObject({ as: "here (2).txt", take: "both" });
  });

  it("puts back what was taken off", () => {
    const { run } = held();
    run.add(files("a", "b"));
    const back = run.clear();
    expect(run.get().files).toEqual([]);
    back();
    expect(run.get().files).toHaveLength(2);
  });

  it("keeps the first of several where one fits", () => {
    const { run } = held({ ...RULES, maxCount: 1 });
    run.add(files("a", "b"));
    expect(run.get()).toMatchObject({ over: 1, files: [{ name: "a" }] });
  });

  it("does not draw again for rules that say the same", () => {
    const { run } = held();
    run.add(files("a"));
    const hear = vi.fn();
    run.subscribe(hear);
    run.setUp({ rules: { ...RULES }, send: async () => {} });
    expect(hear).not.toHaveBeenCalled();
    run.setUp({ rules: { ...RULES, there: ["a"] }, send: async () => {} });
    expect(hear).toHaveBeenCalledOnce();
  });
});

it("says when there is no room", () => {
  const { run } = held();
  run.add(files("a", "b"));
  expect(roomFor(run.get().files, { ...RULES, room: 15 })).toEqual({ need: 20, full: true });
  expect(roomFor(run.get().files, RULES).full).toBe(false);
});
