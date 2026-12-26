import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { describe, expect, it } from "vitest";

import { findAutomation } from "@/mocks/data/automations/store";
import { press, said, sentTo, type, undo } from "@/test/doing";
import { dialog, here, open, row, startWithMocks } from "../testAutomations";

// The addresses where automations answer, for administrators (#3403, #3404).

startWithMocks();

const LIST = "/admin/automations/endpoints";
const LEVELS = `${LIST}/check-stock-levels`;

describe("the list of endpoints", () => {
  it("says who can call each one, and opens it by its address", async () => {
    open(`${LIST}?q=stock-levels`);
    const levels = await row("/endpoints/check-stock-levels");
    expect(levels).toHaveTextContent("Signed in or with an API key");
    fireEvent.click(within(levels).getByRole("link", { name: "/endpoints/check-stock-levels" }));
    await waitFor(() => expect(here()).toBe(LEVELS));
  });

  it("makes one, for those who are chosen", async () => {
    const sent = open(LIST);
    await press("New endpoint");
    // The first of many are listed. This one is searched.
    fireEvent.change(await screen.findByRole("combobox", { name: /^Automation/ }), { target: { value: "margin" } });
    fireEvent.click(await screen.findByRole("option", { name: /My Margin Check/ }));
    await type(/^Address/, "Margin of the day");
    await press("Create endpoint");
    await waitFor(() => expect(said()).toBe("/endpoints/margin-of-the-day answers requests now"));
    expect(sentTo(sent, "POST", /\/scripts\/script-004\//)[0]!.body).toMatchObject({ endpoint: "margin-of-the-day", auth_mode: "authenticated", methods: ["GET"] });
  });

  it("warns before everyone on the internet can call one", async () => {
    open(LIST);
    await press("New endpoint");
    fireEvent.click(await screen.findByRole("radio", { name: /^Anyone, without a check/ }));
    expect(await screen.findByText("Everyone on the internet can call this automation")).toBeInTheDocument();
  });
});

describe("one endpoint", () => {
  it("is turned off after saying what callers get, with the id of its handler, and on again", async () => {
    const sent = open(LEVELS);
    await press("Turn off…");
    const asked = await dialog("Turn off /endpoints/check-stock-levels?");
    expect(asked).toHaveTextContent("its address answers “404 Not found”");
    fireEvent.click(within(asked).getByRole("button", { name: "Turn off" }));
    await waitFor(() => expect(said()).toBe("/endpoints/check-stock-levels is off"));
    expect(sentTo(sent, "POST", /bulk/)[0]!.body).toMatchObject({ ids: ["au-levels-h1"] });
    expect(await screen.findByText("This endpoint is off")).toBeInTheDocument();
    undo();
    await waitFor(() => expect(findAutomation("au-levels")!.handlers[0]!.enabled).toBe(true));
  });

  it("says first that every request fails, and why", async () => {
    open(`${LIST}/label-for-a-return`);
    expect(await screen.findByText("All 64 requests failed")).toBeInTheDocument();
    await press("Show the failed requests");
    expect(await screen.findAllByText(/the field “email” is missing in the request/)).not.toHaveLength(0);
  });

  it("says that it is not there", async () => {
    open(`${LIST}/nothing-here`);
    expect(await screen.findByText("This endpoint does not exist")).toBeInTheDocument();
  });

  it("does not say that it is gone when only its numbers could not be read", async () => {
    open(LEVELS, http.get("/api/v1/admin/script-endpoints/:name/numbers", () => HttpResponse.json({ detail: "No database." }, { status: 503 })));
    expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
    expect(screen.queryByText("This endpoint does not exist")).not.toBeInTheDocument();
  });
});
