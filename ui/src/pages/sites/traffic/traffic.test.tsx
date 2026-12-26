import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import { at, begin, end, open, press, reads } from "../testSite";

beforeEach(() => begin());
afterEach(end);
const PAGE = "/sites/marketing/traffic";

describe("the traffic of a site", () => {
  it("says what is measured, and that visitors are not", async () => {
    open(PAGE);
    expect(await screen.findByText(/^Each page, image and file loaded by a browser counts as one request\.$/)).toBeInTheDocument();
    await reads(/Requests\s*[\d,]+/);
    expect(document.body).not.toHaveTextContent(/\d+ visitors|\d+ page views/i);
  });

  it("keeps the time and the environment in the address", async () => {
    const sent = open(PAGE);
    fireEvent.click(await screen.findByRole("button", { name: /^7 days/ }));
    await waitFor(() => expect(at()).toContain("7d"));
    await waitFor(() => expect(sent.some((s) => s.path.includes("traffic/figures") && s.path.includes("7d"))).toBe(true));
  });

  it("says where answers fail, since when, and which release was online then", async () => {
    localStorage.setItem("mock-traffic", "failing");
    open(PAGE);
    await reads(/[\d,]+ requests to prod failed since .*release 39/i);
  });

  it("says when answers are slow", async () => {
    localStorage.setItem("mock-traffic", "slow");
    open(PAGE);
    await reads(/slow|longer/i);
  });

  it("leads an administrator to the setting when nothing is recorded, and tells others who turned it off", async () => {
    localStorage.setItem("mock-traffic", "off");
    open(PAGE);
    await press("Open site settings");
    await waitFor(() => expect(at()).toBe("/admin/settings/sites"));
    end();
    begin(false);
    open(PAGE);
    expect(await screen.findByText("An administrator turned off traffic recording for all sites.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Open site settings" })).toBeNull();
  });

  it("explains a site that was never online", async () => {
    open("/sites/careers/traffic");
    expect(await screen.findByText("No traffic yet")).toBeInTheDocument();
  });

  it("does not show old numbers as new when they cannot be read", async () => {
    open(PAGE, http.get("*/sites/marketing/traffic/figures", () => HttpResponse.json({ detail: "The traffic data are not available now." }, { status: 503 })));
    expect(await screen.findByText("The traffic data could not be loaded")).toBeInTheDocument();
    expect(screen.queryByRole("table")).toBeNull();
  });
});
