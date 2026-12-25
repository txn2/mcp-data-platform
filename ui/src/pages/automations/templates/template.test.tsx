import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { choose, press, said, sentTo, type } from "@/test/doing";
import { dialog, here, open, startWithMocks } from "../testAutomations";

// A finished script of a vendor and a copy of one's own (#3423).

startWithMocks();

const AT = "/automations/templates";

describe("a template", () => {
  it("says what works outside of the vendor before it is used", async () => {
    open(`${AT}/stripe-api-2025-01/refund_report`);
    expect(await screen.findByText(/^2 steps work outside Stripe, with “warehouse”\.$/)).toBeInTheDocument();
    expect(screen.getByText("Check that this data may go there.")).toBeInTheDocument();
  });

  it("is copied with one of the reader's connections, which must be chosen", async () => {
    const sent = open(`${AT}/stripe-api-2025-01/refund_report`);
    await press("Use this template…");
    await type(/^Name(?! in)/, "Refunds of our shop");
    const sheet = await dialog("Use this template");
    fireEvent.click(within(sheet).getByRole("button", { name: "Create the automation" }));
    expect(await within(sheet).findByText("Choose a connection.")).toBeInTheDocument();
    expect(sentTo(sent, "POST", /use$/)).toHaveLength(0);
    await choose(/^Connection to Stripe/, /acme-billing-test/);
    fireEvent.click(within(sheet).getByRole("button", { name: "Create the automation" }));
    await waitFor(() => expect(said()).toBe("“Refunds of our shop” is created"));
    expect(sentTo(sent, "POST", /use$/)[0]!.body).toMatchObject({ display_name: "Refunds of our shop", connection: "acme-billing-test" });
    expect(here()).toMatch(/^\/automations\/[^/]+$/);
  });

  it("says that its steps are not known, instead of saying nothing", async () => {
    open(`${AT}/small-tools/unreadable`);
    expect(await screen.findByText("The steps could not be read from the code.")).toBeInTheDocument();
  });

  it("may be gone", async () => {
    open(`${AT}/small-tools/nothing`);
    expect(await screen.findByText("You cannot open this template")).toBeInTheDocument();
  });
});
