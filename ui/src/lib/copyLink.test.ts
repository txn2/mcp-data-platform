import { afterEach, expect, it, vi } from "vitest";

import { copyLink, copyText } from "./copyLink";
import { hushToast, useToastState } from "./toast";

const said = () => useToastState.getState().shown?.text;
afterEach(() => {
  hushToast();
  vi.unstubAllGlobals();
});

it("copies the whole address, and says so", async () => {
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  copyLink("/portal/sites?open=7");
  await vi.waitFor(() => expect(said()).toBe("Link copied"));
  expect(writeText).toHaveBeenCalledWith(`${window.location.origin}/portal/sites?open=7`);
});

it("gives the link itself where the browser does not copy", async () => {
  vi.stubGlobal("navigator", { clipboard: { writeText: vi.fn().mockRejectedValue(new Error("no")) } });
  copyLink("/a");
  await vi.waitFor(() => expect(said()).toContain(`The link is ${window.location.origin}/a`));
  hushToast();
  vi.stubGlobal("navigator", {});
  copyLink("/b");
  expect(said()).toContain("/b");
});

it("copies a text by what it is called", async () => {
  vi.stubGlobal("navigator", { clipboard: { writeText: vi.fn().mockResolvedValue(undefined) } });
  copyText("shop", "The name");
  await vi.waitFor(() => expect(said()).toBe("The name is copied"));
});
