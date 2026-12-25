import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { act, begin, changes, end, fill, menu, open, press, reads } from "../testSite";

beforeEach(() => begin());
afterEach(end);

const start = async () => {
  const sent = open("/sites/marketing");
  await menu("More for dev", "Take a picture of a page…");
  await screen.findByRole("dialog", { name: "Take a picture of a page" });
  return sent;
};

describe("a picture of a page", () => {
  it("is taken of dev at the size of a phone, with what was found on the page", async () => {
    const sent = await start();
    await act("Take the picture");
    await screen.findByRole("dialog", { name: /^Picture of \// });
    expect(changes(sent)[0]).toMatchObject({ path: "/sites/marketing/environments/dev/captures", body: { path: "/", size: "phone", accessibility: true } });
    await reads(/Accessibility/);
    expect(document.querySelector("[role=dialog] img")).toHaveAttribute("src", expect.stringContaining("/captures/"));
  });

  it("does not send what the page needs before it is given", async () => {
    const sent = await start();
    fireEvent.click(screen.getByRole("radio", { name: "Other width" }));
    await fill(/^Width/, "100");
    await act("Take the picture");
    await reads(/320/);
    expect(changes(sent)).toEqual([]);
  });
});

describe("checking a list of addresses", () => {
  const list = async () => {
    const sent = open("/sites/marketing");
    await menu("More for prod", "Check a list of addresses…");
    await screen.findByRole("dialog", { name: "Check a list of addresses" });
    return sent;
  };

  it("says what each does, and adds a redirect for one that is not found", async () => {
    const sent = await list();
    await act("Check addresses");
    await reads("Paste at least one address.");
    await fill(/^Addresses, one on each line/, "/\n/about.htm\n/nowhere-at-all");
    await act("Check addresses");
    await reads(/not found/i);
    expect(changes(sent)[0]?.path).toBe("/sites/marketing/environments/prod/addresses/check");
    await waitFor(() => expect(screen.getAllByRole("checkbox").length).toBeGreaterThan(0));
  });

  it("keeps the list when the check cannot start", async () => {
    await list();
    await fill(/^Addresses, one on each line/, "/a");
    await press("Close");
    expect(await screen.findByRole("alertdialog")).toBeInTheDocument();
    expect(screen.getByLabelText(/^Addresses, one on each line/)).toHaveValue("/a");
  });
});
