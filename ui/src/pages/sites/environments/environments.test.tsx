import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import { findSite, type MockEnvironment } from "@/mocks/data/siteStore";
import { act, begin, button, changes, end, fill, menu, open, press, reads, said, type } from "../testSite";

beforeEach(() => begin());
afterEach(end);

const env = (name: string, site = "marketing"): MockEnvironment => findSite(site)!.environments.find((e) => e.name === name)!;
const card = async (name: string) => (await screen.findByRole("heading", { level: 3, name })).closest("li")!;

describe("what is online", () => {
  it("says of each environment what it has, since when, and what is not there yet", async () => {
    open("/sites/marketing");
    expect(await card("stage")).toHaveTextContent(/Release 41\s*1 release behind dev/);
    expect(await card("prod")).toHaveTextContent(/Release 39\s*2 releases behind stage/);
    expect(await card("prod")).toHaveTextContent(/Since .*[23] days ago/);
    expect(await card("prod")).toHaveTextContent("Anyone, at www.example.com");
  });

  it("says that the site did not load, and tries again", async () => {
    let failing = true;
    open("/sites/marketing", http.get("*/api/v1/portal/sites/marketing", () => (failing ? HttpResponse.json({ detail: "no" }, { status: 500 }) : undefined)));
    await screen.findByRole("button", { name: "Try again" });
    failing = false;
    await press("Try again");
    expect(await card("prod")).toBeInTheDocument();
  });

  it("offers somebody who may only open it nothing to change", async () => {
    begin(false);
    open("/sites/staff-handbook");
    await card("prod");
    expect(screen.queryByRole("button", { name: /^Promote|^Publish files|^Share/ })).toBeNull();
    expect(screen.queryByRole("heading", { level: 3, name: "dev" })).toBeNull();
  });
});

describe("promoting", () => {
  it("says who will see it and what changes, before; and gives it back, after", async () => {
    const sent = open("/sites/marketing");
    await press("Promote release 41 to prod…");
    await screen.findByRole("dialog", { name: "Promote release 41 to prod?" });
    await reads("Anyone can open prod at www.example.com and 1 more. They will see the new release immediately.");
    const window = screen.getByRole("dialog");
    expect(within(window).getByAltText("Current home page")).toBeInTheDocument();
    expect(within(window).getByAltText("New home page")).toBeInTheDocument();
    await reads(/\d+ files? (is|are) different/);
    await act("Promote to prod");
    await waitFor(() => expect(said()).toBe("prod now has release 41"));
    expect(changes(sent)[0]?.body).toMatchObject({ from: "stage", to: "prod", release: 41 });
    expect(await card("prod")).toHaveTextContent("Release 41");
  });

  it("keeps the window and says why when it is refused", async () => {
    open("/sites/marketing", http.post("*/sites/marketing/promote", () => HttpResponse.json({ detail: "stage has another release by now." }, { status: 409 })));
    await press("Promote release 41 to prod…");
    await act("Promote to prod");
    await reads(/The release could not be promoted.*Stage has another release by now\./i);
    expect(env("prod").release).toBe(39);
  });

  it("asks an administrator where that is the rule, with a reason", async () => {
    begin(false);
    findSite("supplier-portal")!.requests = [];
    const sent = open("/sites/supplier-portal");
    await press("Promote release 9 to prod…");
    await reads("They will see the new release after it is approved and promoted.");
    await fill("Reason", "Corrects the form");
    await act("Request approval");
    await waitFor(() => expect(said()).toBe("Approval requested"));
    expect(changes(sent)[0]?.body).toMatchObject({ release: 9, reason: "Corrects the form" });
    expect(env("prod", "supplier-portal").release).toBe(8);
    await reads("Release 9 is waiting for approval for prod.");
  });

  it("tells an administrator that this approves it too", async () => {
    findSite("supplier-portal")!.requests = [];
    open("/sites/supplier-portal");
    await press("Promote release 9 to prod…");
    await reads("As an administrator, you approve the release when you promote it.");
  });
});

describe("the preview", () => {
  const NONE = "No preview available";
  const lose = (site?: string) => Object.assign(env("prod", site), { drawFailure: "It did not load." });
  // The browser says that a picture did not load; jsdom loads none.
  const lost = async () => {
    const prod = await card("prod");
    fireEvent.error(await within(prod).findByAltText("Preview of the home page in prod"));
    await within(prod).findByText(NONE);
    return prod;
  };

  it("is created again from a card that has none, and shown without a reload", async () => {
    lose();
    const sent = open("/sites/marketing");
    const prod = await lost();
    await press("Create preview");
    await waitFor(() => expect(said()).toBe("Creating a new preview of prod"));
    expect(changes(sent)[0]?.path).toMatch(/environments\/prod\/tile$/);
    await within(prod).findByText("Creating preview");
    await within(prod).findByAltText("Preview of the home page in prod", undefined, { timeout: 8000 });
  }, 12_000);

  it("is created again from the menu of a card that has one", async () => {
    const sent = open("/sites/marketing");
    await within(await card("prod")).findByAltText("Preview of the home page in prod");
    await menu("More actions for prod", "Create preview again");
    await waitFor(() => expect(said()).toBe("Creating a new preview of prod"));
    expect(changes(sent)).toHaveLength(1);
  });

  it("says why it was not", async () => {
    lose();
    open("/sites/marketing", http.post("*/environments/prod/tile", () => HttpResponse.json({ detail: "This platform has no renderer running." }, { status: 422 })));
    await lost();
    await press("Create preview");
    await waitFor(() => expect(said()).toMatch(/could not be created.*no renderer running/i));
  });

  it("is not offered to somebody who may only open the site", async () => {
    begin(false);
    lose("staff-handbook");
    open("/sites/staff-handbook");
    const prod = await lost();
    expect(within(prod).queryByRole("button", { name: "Create preview" })).toBeNull();
  });
});

describe("an application that is behind", () => {
  const SAYS = "Application shop has no release in prod, so its endpoints answer 404 there. dev runs release 2. Promote the application to prod as well.";

  it("is said before the promote, which stays possible", async () => {
    env("prod").behind = SAYS;
    open("/sites/marketing");
    await press("Promote release 41 to prod…");
    const sheet = await screen.findByRole("dialog");
    await within(sheet).findByText("The application is behind");
    expect(sheet).toHaveTextContent(SAYS);
    expect(within(sheet).getByRole("button", { name: "Promote to prod" })).toBeEnabled();
  });

  it("is not said where nothing is", async () => {
    open("/sites/marketing");
    await press("Promote release 41 to prod…");
    await screen.findByRole("dialog");
    expect(screen.queryByText("The application is behind")).toBeNull();
  });
});

describe("going back", () => {
  it("advises the release before, shows both pictures, and moves back at once", async () => {
    const sent = open("/sites/marketing");
    await menu("More actions for prod", "Roll back…");
    const window = await screen.findByRole("dialog", { name: "Roll back prod" });
    const advised = await within(window).findByRole("radio", { checked: true });
    expect(advised).toHaveAccessibleName(/^Release \d+/);
    const to = Number(/\d+/.exec(within(window).getByRole("button", { name: /^Roll back to release/ }).textContent!)![0]);
    await reads("Visitors will see the earlier release immediately. No files are deleted.");
    await act(/^Roll back to release/);
    await waitFor(() => expect(said()).toBe(`prod rolled back to release ${to}`));
    expect(changes(sent)[0]?.body).toMatchObject({ environment: "prod", release: to });
    expect(env("prod").release).toBe(to);
  });

  it("cannot go back where there is nothing earlier", async () => {
    open("/sites/careers");
    await menu("More actions for dev");
    expect(await screen.findByRole("menuitem", { name: /^Roll back/ })).toHaveAttribute("aria-disabled", "true");
  });
});

describe("what visitors get", () => {
  it("takes prod offline with a message, shown as visitors see it, and brings it back", async () => {
    open("/sites/marketing");
    await menu("More actions for prod", "Take offline…");
    await screen.findByRole("dialog", { name: "Take prod offline" });
    type("Message for visitors", "<b>Back soon</b>");
    expect(screen.getByRole("group", { name: "Preview for visitors" })).toHaveTextContent("<b>Back soon</b>");
    await act("Take offline");
    await waitFor(() => expect(env("prod").status).toBe("offline"));
    await menu("More actions for prod", "Bring online");
    await waitFor(() => expect(env("prod").status).toBe("online"));
    expect(said()).toBe("prod is online with release 39");
  });

  it("redirects only to a web address", async () => {
    const sent = open("/sites/marketing");
    await menu("More actions for prod", "Redirect to another website…");
    await screen.findByRole("dialog", { name: "Redirect prod" });
    type(/^Redirect to/, "javascript:alert(1)");
    await act("Redirect");
    expect(changes(sent)).toEqual([]);
    type(/^Redirect to/, "https://status.example.com");
    await act("Redirect");
    await waitFor(() => expect(env("prod")).toMatchObject({ status: "redirect", redirectTo: "https://status.example.com" }));
  });
});

describe("the environments themselves", () => {
  it("adds one between dev and prod", async () => {
    open("/sites/careers");
    await press("Add environment…");
    await fill(/^Name/, "prod");
    await act("Add environment");
    expect(findSite("careers")!.environments).toHaveLength(2);
    type(/^Name/, "test");
    await act("Add environment");
    await waitFor(() => expect(findSite("careers")!.environments.map((e) => e.name)).toEqual(["dev", "test", "prod"]));
  });

  it("warns that a new name ends the old address", async () => {
    const sent = open("/sites/marketing");
    await menu("More actions for stage", "Rename…");
    await fill(/^New name/, "review");
    expect(await screen.findByText("The old address will stop working immediately")).toBeInTheDocument();
    await act("Rename");
    await waitFor(() => expect(changes(sent)[0]?.body).toMatchObject({ rename_to: "review" }));
    expect(await card("review")).toBeInTheDocument();
  });

  it("removes one that nothing needs, and says why another cannot go yet", async () => {
    open("/sites/marketing");
    await menu("More actions for stage", "Remove…");
    expect(await screen.findByRole("dialog", { name: "stage cannot be removed yet" })).toHaveTextContent("preview.example.com");
    end();
    begin();
    findSite("marketing")!.domains = findSite("marketing")!.domains.filter((d) => d.environment !== "stage");
    open("/sites/marketing");
    await menu("More actions for stage", "Remove…");
    await act("Remove environment");
    await waitFor(() => expect(findSite("marketing")!.environments.map((e) => e.name)).toEqual(["dev", "prod"]));
  });

  it("keeps dev and prod", async () => {
    open("/sites/marketing");
    await menu("More actions for prod");
    expect(await screen.findByRole("menuitem", { name: /^Remove/ })).toHaveAttribute("aria-disabled", "true");
    expect(screen.getByRole("menuitem", { name: /^Rename/ })).toHaveAttribute("aria-disabled", "true");
  });

  it("changes which environment the main address opens", async () => {
    open("/sites/marketing");
    await press("Change main address");
    fireEvent.click(await screen.findByRole("radio", { name: /^stage/ }));
    await act("Save");
    await waitFor(() => expect(findSite("marketing")!.main).toBe("stage"));
  });
});

describe("requests for approval", () => {
  it("carries out what was approved, and says it when that fails", async () => {
    let fails = true;
    const r = findSite("marketing")!.requests[0]!;
    Object.assign(r, { status: "approved" });
    open("/sites/marketing", http.post("*/sites/marketing/requests/*", () => (fails ? HttpResponse.json({ detail: "The files changed since." }, { status: 409 }) : undefined)));
    await press("Activate redirect");
    expect(await screen.findByText("The files changed since.")).toHaveAttribute("role", "alert");
    fails = false;
    await press("Activate redirect");
    await waitFor(() => expect(said()).toBe("stage now redirects"));
    expect(env("stage").status).toBe("redirect");
  });

  it("hides one that was declined", async () => {
    open("/sites/marketing");
    await press("Hide request");
    await waitFor(() => expect(screen.queryByText("The redirect of stage was declined.")).toBeNull());
    expect(await button("Add environment…")).toBeInTheDocument();
  });
});

describe("settings of an environment", () => {
  const settings = async (name: string, which: string | RegExp) => {
    open("/sites/marketing");
    await menu(`More actions for ${name}`, "Settings…");
    await press(which);
  };

  it("opens one to the organization", async () => {
    await settings("prod", /Visible to$/);
    fireEvent.click(await screen.findByRole("radio", { name: /^Everyone in the organization/ }));
    await act("Save");
    await waitFor(() => expect(env("prod").internal).toBe(true));
  });

  it("says how many releases are deleted before fewer are kept", async () => {
    await settings("prod", /Releases to keep$/);
    fireEvent.click(await screen.findByRole("radio", { name: /^Custom number/ }));
    type(/^Number of releases/, "2");
    await reads(/releases? will be deleted permanently/);
    await act("Save");
    await waitFor(() => expect(env("prod").keep).toBe(2));
  });

  it("warns how long an earlier page can be seen where copies are kept", async () => {
    await settings("stage", /CDN cache$/);
    const [, second] = await screen.findAllByRole("radio");
    fireEvent.click(second!);
    await reads(/A change can take .* to appear\./);
    await act("Save");
    await waitFor(() => expect(env("stage").cache).toBeGreaterThan(0));
  });

  it("lets assistants release only after a warning", async () => {
    await settings("prod", /Releases by$/);
    fireEvent.click(await screen.findByRole("radio", { name: /^People and assistants/ }));
    await reads("Assistants of all people who can manage this site will be able to change prod.");
  });
});
