import { fireEvent, screen, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { findApp } from "@/mocks/data/apps";
import { mockPace } from "@/mocks/handlers/appJobs";
import type { SentRequest } from "@/test/serve";
import { at, act, begin, button, end, menu, open, press, said, type } from "../testPage";

beforeEach(() => begin());
afterEach(() => {
  vi.useRealTimers();
  end();
  vi.unstubAllGlobals();
});

const sheet = () => screen.findByRole("dialog");
const starts = (sent: SentRequest[]) => sent.filter((s) => s.method === "POST" && s.path.includes("/applications/"));
const runningIn = (app: string, name: string) => findApp(app)!.application.environments.find((e) => e.name === name)!.release;
const breakSite = () => { const app = findApp("shop")!; app.application.contract_version = 4; app.sites = app.sites.map((s) => ({ ...s, contract: "3", compatible: false })); };

describe("a promotion that left a site", () => {
  it("says what runs, and finishes it from there", async () => {
    findApp("shop")!.leaves = "order-pages/prod";
    open("/applications/app-shop/overview");
    await press(/^Promote release 15 to prod/);
    await act("Promote to prod");
    expect(await screen.findByText("prod runs release 15, but a site was not updated")).toBeInTheDocument();
    expect(await sheet()).not.toHaveTextContent(/Nothing was promoted|still runs/);
    await act("Try again");
    await act("Promote to prod");
    expect(await screen.findByText("prod runs release 15")).toBeInTheDocument();
  });

  it("can be promoted again from the menu once both run the same release", async () => {
    findApp("shop")!.leaves = "order-pages/prod";
    const sent = open("/applications/app-shop/overview");
    await press(/^Promote release 15 to prod/);
    await act("Promote to prod");
    await screen.findByText("prod runs release 15, but a site was not updated");
    fireEvent.click(within(await sheet()).getAllByRole("button", { name: "Close" })[0]!);
    await menu("More actions for prod", /^Promote release 15 again/);
    expect(await screen.findByText("prod runs release 15 already. Promoting it again updates the sites of that release that were not updated.")).toBeInTheDocument();
    await act("Promote to prod");
    expect(await screen.findByText("prod runs release 15")).toBeInTheDocument();
    expect(starts(sent)).toHaveLength(2);
  });
});

describe("a release", () => {
  it("says what changes and where before it runs, and then what runs", async () => {
    const sent = open("/applications/app-shop/overview");
    await press("Release…");
    const asked = await screen.findByRole("dialog", { name: "Release 16" });
    expect(asked).toHaveTextContent("It goes to dev. prod does not change");
    expect(within(asked).getByRole("list", { name: "Changes" })).toHaveTextContent("Migration 48, “add the reason of a cancellation”");
    expect(asked).toHaveTextContent("A rollback reverses a migration only where that is possible");
    expect(starts(sent)).toEqual([]);
    type(/^Note/, "Orders can be canceled");
    await act("Release");
    expect(await screen.findByText("Release 16 runs in dev")).toBeInTheDocument();
    expect(starts(sent)[0]?.body).toMatchObject({ note: "Orders can be canceled" });
    expect([runningIn("shop", "dev"), runningIn("shop", "prod")]).toEqual([16, 14]);
    await act("Promote to prod…");
    expect(await screen.findByRole("dialog", { name: "Promote release 16 to prod?" })).toBeInTheDocument();
  });

  it("names a site that does not work with it, and releases anyway only when asked again", async () => {
    breakSite();
    const sent = open("/applications/app-shop/overview");
    await press("Release…");
    await screen.findByLabelText(/^Note/);
    type(/^Note/, "Cancel orders");
    await act("Release");
    expect(await screen.findByText("A site does not work with this release")).toBeInTheDocument();
    expect(await sheet()).toHaveTextContent("dev still runs release 15.");
    expect(runningIn("shop", "dev")).toBe(15);
    await act("Release anyway…");
    expect(await screen.findByText(/parts of the site may stop working until/)).toBeInTheDocument();
    expect(screen.getByLabelText(/^Note/)).toHaveValue("Cancel orders");
    await act("Release anyway");
    expect(await screen.findByText("Release 16 runs in dev")).toBeInTheDocument();
    expect(starts(sent).map((s) => (s.body as { force?: boolean }).force ?? false)).toEqual([false, true]);
  });

  it("goes on when its window is closed, and a message says how it ended", async () => {
    mockPace.looks = 1;
    open("/applications/app-shop/overview");
    await press("Release…");
    await act("Release");
    expect(await screen.findByText("Releasing 16 to dev")).toBeInTheDocument();
    const window = await sheet();
    vi.useFakeTimers();
    fireEvent.click(within(window).getAllByRole("button", { name: "Close" })[0]!);
    expect(screen.queryByRole("dialog")).toBeNull();
    mockPace.looks = 0;
    await vi.advanceTimersByTimeAsync(5_000);
    expect(said()).toBe("Release 16 runs in dev");
  });

  it("is refused for a problem that stops it, and says which", async () => {
    open("/applications/app-loyalty/overview");
    expect(await button("Release…")).toHaveAttribute("aria-disabled", "true");
  });
});

describe("a promotion", () => {
  it("says what changes in the next environment, and that no data is copied", async () => {
    open("/applications/app-shop/overview");
    await press("Promote release 15 to prod…");
    const asked = await screen.findByRole("dialog", { name: "Promote release 15 to prod?" });
    expect(asked).toHaveTextContent("prod runs release 14 now");
    expect(within(asked).getByRole("list", { name: "What changes in prod" })).toHaveTextContent("Migration 47");
    expect(asked).toHaveTextContent("No data is copied. prod keeps its variables and its data.");
    await act("Promote to prod");
    expect(await screen.findByText("prod runs release 15")).toBeInTheDocument();
    expect(runningIn("shop", "prod")).toBe(15);
    expect(within(await sheet()).getByRole("button", { name: "Roll back to release 14…" })).toBeInTheDocument();
  });

  it("says what the database refused, what still runs and what to do", async () => {
    open("/applications/app-stock/overview");
    fireEvent.click((await screen.findAllByRole("button", { name: /^Promote release 18 to prod/ }))[0]!);
    await act("Promote to prod");
    expect(await screen.findByText("Migration 9 failed")).toBeInTheDocument();
    const window = await sheet();
    expect(window).toHaveTextContent('Column "shelf" of relation "stock" already exists.');
    expect(window).toHaveTextContent("ALTER TABLE stock ADD COLUMN shelf text");
    expect(window).toHaveTextContent("prod still runs release 17.");
    expect(window).toHaveTextContent("Correct the migration, make a new release, and promote that one.");
  });
});

/** Another person releases the application while the promotion is asked about or runs. */
function releaseByAnother(migration = 47) {
  const app = findApp("shop")!;
  const newest = app.releases[0]!;
  app.releases.unshift({ ...newest, number: 16, note: "Faster search", created_by: "lisa.chang@example.com", created_at: new Date().toISOString(), migration_version: migration });
  app.application.environments[0]!.release = 16;
}

describe("a promotion of a release that is not the newest any more", () => {
  const asked = (release: number) => screen.findByRole("dialog", { name: `Promote release ${release} to prod?` });

  it("sends the release it asked about, and asks again about the one that is there now", async () => {
    const sent = open("/applications/app-shop/overview");
    await press("Promote release 15 to prod…");
    await asked(15);
    releaseByAnother();
    await act("Promote to prod");
    const again = await asked(16);
    expect(again).toHaveTextContent("dev has release 16 now. Nothing was promoted.");
    expect(again).toHaveTextContent("This window was about release 15. Release 16 was created by Lisa Chang");
    expect(within(again).getByRole("list", { name: "What changes in prod" })).toHaveTextContent("Migration 47");
    expect(runningIn("shop", "prod")).toBe(14);
    expect(starts(sent).map((s) => s.body)).toEqual([{ release: 15 }]);
    await act("Promote to prod");
    expect(await screen.findByText("prod runs release 16")).toBeInTheDocument();
    expect(starts(sent).map((s) => s.body)).toEqual([{ release: 15 }, { release: 16 }]);
  });

  it("says that the migrations stay applied when the release changed while they ran", async () => {
    mockPace.looks = 1;
    open("/applications/app-shop/overview");
    await press("Promote release 15 to prod…");
    await asked(15);
    await act("Promote to prod");
    await screen.findByText("Promoting release 15 to prod");
    releaseByAnother();
    const again = await screen.findByRole("dialog", { name: "Promote release 16 to prod?" }, { timeout: 8_000 });
    expect(again).toHaveTextContent("dev got release 16 while the migrations of release 15 were applied.");
    expect(again).toHaveTextContent("Migration 47 is applied to prod and stays applied. Nothing else changed. prod still runs release 14.");
    expect(within(again).getByRole("list", { name: "What changes in prod" })).not.toHaveTextContent("Migration 47");
    expect(runningIn("shop", "prod")).toBe(14);
  }, 12_000);

  it("keeps the question as it is while another release is made", async () => {
    open("/applications/app-shop/overview");
    await press("Promote release 15 to prod…");
    await asked(15);
    releaseByAnother();
    fireEvent(window, new Event("focus"));
    await new Promise((r) => setTimeout(r, 50));
    expect(screen.queryByRole("dialog", { name: /release 16/ })).toBeNull();
  });
});

describe("a rollback", () => {
  it("says which data is lost, and puts the earlier release back", async () => {
    open("/applications/app-shop/overview");
    await menu("More actions for prod", "Roll back…");
    const asked = await screen.findByRole("dialog", { name: "Roll back prod" });
    expect(await within(asked).findByText(/Rolling back changes prod only\./)).toBeInTheDocument();
    expect(asked).toHaveTextContent("People get it at once. It is recorded as release 16, with the content of release 13.");
    fireEvent.click(await within(asked).findByRole("button", { name: "Roll back to release 13" }));
    expect(await screen.findByText("prod is back to release 13")).toBeInTheDocument();
    expect(runningIn("shop", "prod")).toBe(16);
  });

  it("sends what it showed, and asks again when another release runs by then", async () => {
    const sent = open("/applications/app-shop/overview");
    await menu("More actions for prod", "Roll back…");
    const first = await sheet();
    fireEvent.click(await within(first).findByRole("radio", { name: /^Release 13/ }));
    const shown = within(await within(first).findByRole("list", { name: "What changes in prod" })).getAllByRole("listitem").map((e) => /^Migration (\d+)/.exec(e.textContent!)?.[1]).filter(Boolean).map(Number);
    const app = findApp("shop")!;
    app.application.environments.find((e) => e.name === "prod")!.release = 15;
    await act("Roll back to release 13");
    expect(await within(await sheet()).findByText("prod runs release 15 now. Nothing was rolled back.")).toBeInTheDocument();
    expect(starts(sent)[0]!.body).toEqual({ to_release: 13, running: 14, reverts: shown });
    expect(runningIn("shop", "prod")).toBe(15);
    fireEvent.click(await within(await sheet()).findByRole("button", { name: "Roll back to release 13" }));
    expect(await screen.findByText("prod is back to release 13")).toBeInTheDocument();
    expect(starts(sent)[1]!.body).toMatchObject({ to_release: 13, running: 15 });
  });

  it("is refused while a migration of no release is applied there, and names it", async () => {
    findApp("shop")!.applied.prod = 47;
    open("/applications/app-shop/overview");
    await menu("More actions for prod", "Roll back…");
    const asked = await sheet();
    expect(await within(asked).findByText("prod cannot be rolled back now.")).toBeInTheDocument();
    expect(asked).toHaveTextContent(/Migration 47, “[^”]+” was applied to prod, but by none of the releases/);
    expect(within(asked).getByRole("button", { name: "Roll back to release 13" })).toHaveAttribute("aria-disabled", "true");
  });

  it("offers the releases before the one a rollback restored, and not the one just taken back", async () => {
    open("/applications/app-shop/overview");
    await menu("More actions for prod", "Roll back…");
    await screen.findByText(/Rolling back changes prod only\./);
    await act("Roll back to release 13");
    expect(await screen.findByText("prod is back to release 13")).toBeInTheDocument();
    fireEvent.click(within(await sheet()).getAllByRole("button", { name: "Close" })[0]!);
    await menu("More actions for prod", "Roll back…");
    const asked = await sheet();
    expect(await within(asked).findByRole("radio", { name: /^Release 12/ })).toBeChecked();
    expect(within(asked).queryByRole("radio", { name: /^Release 1[3-5]/ })).toBeNull();
  });

  it("says that a site was left when the rollback was made, and where it is rolled back", async () => {
    findApp("shop")!.leaves = "order-pages/prod";
    open("/applications/app-shop/overview");
    await menu("More actions for prod", "Roll back…");
    await screen.findByText(/Rolling back changes prod only\./);
    await act("Roll back to release 13");
    expect(await screen.findByText("prod is back to release 13, but a site was not updated")).toBeInTheDocument();
    const window = await sheet();
    expect(window).toHaveTextContent("Open the site and roll it back there.");
    expect(window).not.toHaveTextContent("Nothing was rolled back");
    expect(within(window).queryByRole("button", { name: /Try again|Select another/ })).toBeNull();
  });

  it("says which migrations a release needs that are not applied", async () => {
    findApp("shop")!.missing = [{ version: 45, name: "add delivery notes", reversible: true }];
    open("/applications/app-shop/overview");
    await menu("More actions for prod", "Roll back…");
    const asked = await sheet();
    expect(await within(asked).findByText("prod cannot go to release 13 now.")).toBeInTheDocument();
    expect(asked).toHaveTextContent("It needs migration 45, “add delivery notes”, which is not applied to prod");
    expect(within(asked).getByRole("button", { name: "Roll back to release 13" })).toHaveAttribute("aria-disabled", "true");
  });

  it("opens from the history with the release that was chosen", async () => {
    open("/applications/app-shop/releases?q=11");
    await menu("More actions for release 11", /^Roll back prod/);
    const asked = await sheet();
    expect(await within(asked).findByRole("button", { name: "Roll back to release 11" })).toBeInTheDocument();
    expect(within(asked).getByRole("radio", { name: /^Release 11/ })).toBeChecked();
  });
});

it("shows no one but administrators what puts versions into the only environment, and its owner how to add one", async () => {
  begin("jennifer.martinez@example.com", false);
  open("/applications/app-intake/overview");
  expect(await screen.findByRole("heading", { level: 1, name: "intake" })).toBeInTheDocument();
  expect(await screen.findByRole("button", { name: "Add environment…" })).toBeInTheDocument();
  expect(screen.queryByRole("button", { name: /^(Release|Promote)/ })).toBeNull();
  expect(at()).toBe("/applications/app-intake/overview");
  expect(said()).toBeUndefined();
});
