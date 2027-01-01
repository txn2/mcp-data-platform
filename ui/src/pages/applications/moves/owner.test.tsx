import { fireEvent, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { findApp } from "@/mocks/data/apps";
import type { SentRequest } from "@/test/serve";
import { act, begin, button, end, menu, open, OWNER, press, said, type } from "../testPage";

// What the owner of an application does in it who is not an administrator
// (#3753), on "store-visits" with dev, test and prod.

const start = (state: string, email = OWNER) => { localStorage.setItem("mock-apps", state); begin(email, false); };
afterEach(() => { end(); localStorage.removeItem("mock-apps"); });

const PAGE = "/applications/app-visits/overview";
const card = (name: string) => screen.findByRole("region", { name });
const runs = (name: string) => findApp("store-visits")!.application.environments.find((e) => e.name === name)!.release;
const starts = (sent: SentRequest[]) => sent.filter((s) => s.method === "POST" && s.path.includes("/applications/"));
const close = async () => fireEvent.click(within(await screen.findByRole("dialog")).getAllByRole("button", { name: "Close" })[0]!);
const closed = () => expect(screen.queryByRole("menuitem", { name: /Settings|Remove…/ })).not.toBeInTheDocument();

describe("the owner's first environment", () => {
  beforeEach(() => start("visits"));

  it("takes a release and goes back, and prod offers neither", async () => {
    const sent = open(PAGE);
    await press("Release…");
    await screen.findByRole("dialog", { name: "Release 6" });
    await act("Release");
    expect(await screen.findByText("Release 6 runs in dev")).toBeInTheDocument();
    expect([runs("dev"), runs("test"), runs("prod")]).toEqual([6, 4, 4]);
    expect(starts(sent)).toHaveLength(1);
    await close();
    await menu("More actions for dev", /^Roll back/);
    await screen.findByText(/Rolling back changes dev only\./);
    await act("Roll back to release 5");
    expect(await screen.findByText("dev is back to release 5")).toBeInTheDocument();
    expect([runs("test"), runs("prod")]).toEqual([4, 4]);
  });

  it("offers no administrator's action, there or later", async () => {
    open(PAGE);
    expect(within(await card("prod")).queryByRole("button", { name: /promote/i })).not.toBeInTheDocument();
    await menu("More actions for dev");
    expect(await screen.findByRole("menuitem", { name: /^Roll back/ })).toBeInTheDocument();
    closed();
    fireEvent.keyDown(screen.getByRole("menu"), { key: "Escape" });
    await menu("More actions for prod");
    expect(await screen.findByRole("menuitem", { name: /sign-in service/ })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: /^Roll back/ })).not.toBeInTheDocument();
    closed();
  });
});

describe("the owner's promotion", () => {
  it("is a request, and nothing moves", async () => {
    start("visits");
    const sent = open(PAGE);
    await press("Ask to promote release 5 to test…");
    const asked = await screen.findByRole("dialog", { name: "Ask to promote release 5 to test?" });
    expect(asked).toHaveTextContent("An administrator approves the promotion. Until then, test keeps release 4.");
    type(/^Reason/, "Photos are checked");
    await act("Request approval");
    expect(await within(await card("test")).findByText("Waiting for approval")).toBeInTheDocument();
    expect(said()).toBe("Approval requested");
    expect(starts(sent).map((s) => s.body)).toEqual([{ release: 5, reason: "Photos are checked", ask: true }]);
    expect(runs("test")).toBe(4);
    expect(await button("Ask to promote release 5 to test…")).toHaveAttribute("aria-disabled", "true");
  });

  it("is made with the approval, which is used by it", async () => {
    start("visits-approved");
    const sent = open(PAGE);
    await press("Promote release 5 to test…");
    await act("Promote to test");
    expect(await screen.findByText("test runs release 5")).toBeInTheDocument();
    expect(starts(sent).map((s) => s.body)).toEqual([{ release: 5 }]);
    expect(runs("test")).toBe(5);
    await close();
    expect(within(await card("test")).queryByText("Approved")).not.toBeInTheDocument();
  });

  it("names the release that was approved when a newer one runs, and asks for that one apart", async () => {
    start("visits-approved");
    const app = findApp("store-visits")!;
    app.releases = [{ ...app.releases[0]!, number: 6, note: "Later" }, ...app.releases];
    app.application.environments[0]!.release = 6;
    open(PAGE);
    await menu("More actions for test", "Ask to promote release 6…");
    expect(await screen.findByRole("dialog", { name: "Ask to promote release 6 to test?" })).toBeInTheDocument();
    await act("Cancel");
    await press("Promote release 5 to test…");
    expect(await screen.findByRole("dialog", { name: "Promote release 5 to test?" })).toBeInTheDocument();
    await act("Promote to test");
    expect(await screen.findByText("test runs release 5")).toBeInTheDocument();
    expect([runs("dev"), runs("test")]).toEqual([6, 5]);
  });
});

describe("the release that was just made", () => {
  it("is the one its owner asks for, although an older one is approved", async () => {
    start("visits-approved");
    const sent = open(PAGE);
    await press("Release…");
    await screen.findByRole("dialog", { name: "Release 6" });
    await act("Release");
    await screen.findByText("Release 6 runs in dev");
    await press("Ask to promote to test…");
    expect(await screen.findByRole("dialog", { name: "Ask to promote release 6 to test?" })).toBeInTheDocument();
    await act("Request approval");
    expect(await within(await card("test")).findByText("Waiting for approval")).toBeInTheDocument();
    expect(starts(sent).pop()?.body).toEqual({ release: 6, reason: "", ask: true });
    expect([runs("dev"), runs("test")]).toEqual([6, 4]);
    expect(within(await card("test")).getByText("Approved")).toBeInTheDocument();
  });
});

describe("an application with one environment", () => {
  it("gets a first one from its owner, who then releases there", async () => {
    start("visits");
    const app = findApp("store-visits")!;
    app.application.environments = [app.application.environments[2]!];
    const sent = open(PAGE);
    expect(await card("prod")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Release…" })).not.toBeInTheDocument();
    await press("Add environment…");
    const asked = await screen.findByRole("dialog", { name: "Add environment" });
    expect(within(asked).queryByText("Who can release here")).not.toBeInTheDocument();
    expect(within(asked).queryByLabelText(/^Position/)).not.toBeInTheDocument();
    type(/^Name/, "dev");
    await act("Add environment");
    expect(await card("dev")).toBeInTheDocument();
    expect(starts(sent)[0]?.body).toMatchObject({ name: "dev", after: "", who_may_release: "anyone", released_only: false });
    expect(await button("Release…")).toBeInTheDocument();
  });
});

describe("another person", () => {
  it("is offered none of it", async () => {
    start("visits", "kim@example.com");
    open(PAGE);
    await card("dev");
    expect(screen.queryByRole("button", { name: /promote|^Release…/i })).not.toBeInTheDocument();
  });
});
