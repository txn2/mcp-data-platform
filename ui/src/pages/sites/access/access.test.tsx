import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { http, HttpResponse } from "msw";

import { findSite, PRIYA } from "@/mocks/data/siteStore";
import { act, at, begin, button, changes, end, menu, open, pick, press, reads, said, type } from "../testSite";

beforeEach(() => begin());
afterEach(end);

const grants = () => findSite("marketing")!.grants.map((g) => g.id);
const list = () => screen.findByRole("list", { name: /^Everyone with access/ });

describe("who has access", () => {
  it("says for each environment who opens it, and why somebody has access", async () => {
    open("/sites/marketing/access");
    expect(await screen.findByText(/^Anyone, without signing in, at www\.example\.com and spring\.example\.com\./)).toBeInTheDocument();
    const priya = within(await list()).getByText("Priya Patel").closest("li")!;
    expect(priya).toHaveTextContent("Can manage");
    expect(priya).toHaveTextContent("Also has access because this person: is a Member in the project");
    expect(within(await list()).getByText("new.colleague@example.com").closest("li")).toHaveTextContent("Has not signed in yet");
  });

  it("shows the people of a team only when they are asked for", async () => {
    const sent = open("/sites/marketing/access");
    await list();
    expect(sent.some((s) => s.path.includes("/access/team"))).toBe(false);
    await press("Show people");
    expect(await screen.findByRole("list", { name: "Team members" })).toHaveTextContent("Lead");
    await press("Hide people");
    expect(screen.queryByRole("list", { name: "Team members" })).toBeNull();
  });

  it("takes the access of a team away whose project the reader cannot open", async () => {
    findSite("marketing")!.projects = [];
    const sent = open("/sites/marketing/access");
    const team = within(await list()).getByText("The team of a project you do not have access to").closest("li")!;
    expect(within(team).queryByRole("button", { name: "Show people" })).toBeNull();
    fireEvent.keyDown(within(team).getByRole("button", { name: /^More actions for/ }), { key: "Enter" });
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Remove access/ }));
    await act("Remove access");
    await waitFor(() => expect(changes(sent)).toEqual([expect.objectContaining({ path: "/sites/marketing/access/remove", body: { project: "prj_acme" } })]));
  });

  it("leads to the closed accounts, and says when nobody matches", async () => {
    open("/sites/marketing/access");
    await press("Show the entry");
    await waitFor(() => expect(within(screen.getByRole("list", { name: /^Everyone with access/ })).getAllByRole("listitem")).toHaveLength(1));
    expect(at()).toContain("f.state=closed");
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "nobody at all" } });
    expect(await screen.findByText(/^No results\. People can also have access through a team or a persona\. Use “Check access” to look up a person\./)).toBeInTheDocument();
  });

  it("lets a manager who is not the owner change viewers, and not who manages", async () => {
    begin(false);
    findSite("opening-hours")!.grants.push({ ...findSite("marketing")!.grants[1]! });
    open("/sites/opening-hours/access");
    await reads("Only the owner, Priya Patel, or an administrator can change who manages this site.");
    await menu(/^More actions for You$/);
    expect(await screen.findByRole("menuitem", { name: /^Remove my access/ })).toHaveAttribute("aria-disabled", "true");
  });

  it("says that it did not load", async () => {
    open("/sites/marketing/access", http.get("*/sites/marketing/access/list", () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    expect(await screen.findByText("The access list could not be loaded")).toBeInTheDocument();
  });
});

describe("checking one person", () => {
  it("says what the person can do and each reason for it", async () => {
    open("/sites/marketing/access");
    await press("Check access…");
    fireEvent.change(screen.getByRole("combobox", { name: /^Person/ }), { target: { value: "priya" } });
    fireEvent.click(await screen.findByRole("option", { name: /Priya Patel/ }));
    const window = screen.getByRole("dialog", { name: "Check access" });
    expect(await within(window).findByText("Priya Patel can manage this site, and open all environments.")).toBeInTheDocument();
    expect(within(window).getByRole("region", { name: "Reasons" })).toHaveTextContent("Can manage");
  });
});

describe("changing access", () => {
  it("changes what a person can open", async () => {
    open("/sites/marketing/access");
    await menu("More actions for Amanda Lee", "Change access…");
    const window = await screen.findByRole("dialog");
    fireEvent.click(within(window).getByRole("checkbox", { name: /^prod/ }));
    await act("Save");
    await waitFor(() => expect(findSite("marketing")!.grants.find((g) => g.id === "amanda.lee@example.com")!.environments).toEqual(["dev", "stage", "prod"]));
  });

  it("says before removing what is lost and what stays, and gives it back", async () => {
    open("/sites/marketing/access");
    await menu("More actions for Priya Patel", "Remove access…");
    await screen.findByRole("dialog", { name: "Remove access for Priya Patel?" });
    await reads("Priya Patel will no longer be able to manage this site, but can still open dev and stage, because this person is a Member in the project");
    await act("Remove access");
    await waitFor(() => expect(said()).toBe("Access for Priya Patel removed"));
    expect(grants()).not.toContain(PRIYA);
  });

  it("closes the site to the organization in its own words", async () => {
    open("/sites/marketing/access");
    await menu("More actions for Everyone in the organization", "Remove access…");
    await screen.findByRole("dialog", { name: "Remove access for the organization?" });
    await reads(/204 people will no longer be able to open stage\..*3 other people keep access/);
    await act("Remove access");
    await waitFor(() => expect(findSite("marketing")!.environments[1]!.internal).toBe(false));
  });

  it("can remove access also when nobody knows who loses it", async () => {
    open("/sites/marketing/access", http.get("*/sites/marketing/access/without", () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    await menu("More actions for finance-team", "Remove access…");
    expect(await screen.findByText(/You can still remove the access\./)).toBeInTheDocument();
    await act("Remove access");
    await waitFor(() => expect(grants()).not.toContain("finance-team"));
  });
});

describe("sharing", () => {
  it("shares one environment with a person, and says that an email was sent", async () => {
    const sent = open("/sites/marketing/access");
    await press("Share…");
    await pick(/^People and personas/, /Marcus Johnson/);
    type("Message in the email", " Have a look ");
    await act("Share");
    await waitFor(() => expect(said()).toBe("Shared with Marcus Johnson. An email was sent"));
    expect(changes(sent)[0]?.body).toMatchObject({ emails: ["marcus.johnson@example.com"], personas: [], level: "view", environments: ["dev"], notify: true, message: "Have a look" });
  });

  it("shares with the team of a project, without an email", async () => {
    const sent = open("/sites/marketing/access");
    await press("Share…");
    fireEvent.click(await screen.findByRole("radio", { name: "Team of a project" }));
    expect(await screen.findByText(/gets access, including people added later\. People who leave the team lose access\.$/)).toBeInTheDocument();
    expect(screen.queryByRole("checkbox", { name: "Send an email with the link" })).toBeNull();
    await act("Share");
    await waitFor(() => expect(said()).toMatch(/^Shared with the team of/));
    expect(changes(sent)[0]?.body).toMatchObject({ emails: [], notify: false, message: "" });
  });

  it("offers a project first where the site is in none", async () => {
    open("/sites/careers/access");
    await press("Share…");
    fireEvent.click(await screen.findByRole("radio", { name: "Team of a project" }));
    await act("Add to project…");
    expect(await screen.findByRole("dialog", { name: /project/i })).toBeInTheDocument();
  });

  it("names whom no email reached", async () => {
    const item = (id: string, told: boolean) => ({ kind: "person", id, ok: true, level: "view", told });
    open("/sites/marketing/access", http.post("*/sites/marketing/access/share", () => HttpResponse.json({ items: [item("marcus.johnson@example.com", true), item("rachel.thompson@example.com", false)] })));
    await press("Share…");
    await pick(/^People and personas/, /Marcus Johnson/);
    fireEvent.change(screen.getByRole("combobox", { name: /^People and personas/ }), { target: { value: "rachel" } });
    fireEvent.click(await screen.findByRole("option", { name: /Rachel Thompson/ }));
    await act("Share with 2");
    await reads("An email with the link was sent. No email could be sent to Rachel Thompson. Copy the link and send it yourself.");
  });

  it("names those who got no access, and tries only them again", async () => {
    let first = true;
    const sent = open("/sites/marketing/access", http.post("*/sites/marketing/access/share", () => {
      const refused = first;
      first = false;
      return refused ? HttpResponse.json({ items: [{ kind: "person", id: "marcus.johnson@example.com", ok: false, error: "The directory did not answer." }] }) : undefined;
    }));
    await press("Share…");
    await pick(/^People and personas/, /Marcus Johnson/);
    await act("Share");
    const window = await screen.findByRole("dialog", { name: "Shared with 0 of 1" });
    expect(window).toHaveTextContent("The directory did not answer.");
    await act("Try again");
    expect(await screen.findByRole("dialog", { name: "Shared with Marcus Johnson" })).toHaveTextContent("Marcus Johnson can open dev.");
    expect(changes(sent)).toHaveLength(2);
    expect(await button("Copy link")).toBeInTheDocument();
  });
});
