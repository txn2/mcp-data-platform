import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import { findSite } from "@/mocks/data/siteStore";
import { at, begin, end, open, press, reads } from "../testSite";

beforeEach(() => begin());
afterEach(end);
const PAGE = "/sites/marketing/history";
// Shortly after midnight the newest changes are of yesterday.
const LAST_DAY = /^(Today|Yesterday)$/;

describe("the history of a site", () => {
  it("says who did what, by day, and leads to the release", async () => {
    open(PAGE);
    expect((await screen.findAllByRole("region", { name: LAST_DAY })).length).toBeGreaterThan(0);
    await reads(/Priya Patel shared\s*stage with\s*Dana Reyes/);
    await reads(/An assistant did this for\s*you\./);
    const [release] = screen.getAllByRole("link", { name: /release 42/ });
    expect(release).toHaveAttribute("href", expect.stringContaining("/sites/marketing/releases/42"));
  });

  it("shows one kind of change, and keeps that in the address", async () => {
    open(PAGE);
    await screen.findAllByRole("region", { name: LAST_DAY });
    await press(/^Kind of change/);
    fireEvent.click(await screen.findByRole("checkbox", { name: /^Domains/ }));
    await waitFor(() => expect(at()).toContain("f.kind=domains"));
    expect(await screen.findByText(/^\d+ of \d+ changes$/)).toBeInTheDocument();
    expect(document.body).not.toHaveTextContent("published release");
  });

  it("shows what a person wrote as text", async () => {
    findSite("marketing")!.events.push({ ...findSite("marketing")!.events[2]!, detail: "<img src=x onerror=alert(1)>" });
    open(PAGE);
    await reads("<img src=x onerror=alert(1)>");
    expect(document.querySelector('img[src="x"]')).toBeNull();
  });

  it("says that it did not load", async () => {
    open(PAGE, http.get("*/sites/marketing/history/list", () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByText("The history could not be loaded")).toBeInTheDocument();
  });
});
