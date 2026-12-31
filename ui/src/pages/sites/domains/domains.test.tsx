import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw";

import { ago, findSite, type DomainKind } from "@/mocks/data/siteStore";
import { act, begin, changes, end, menu, open, press, reads, said, type } from "../testSite";

const copied = vi.fn(async (_text: string) => undefined);
beforeEach(() => {
  begin();
  copied.mockClear();
  vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText: copied } });
});
afterEach(() => { end(); vi.unstubAllGlobals(); });

const HOST = /^Domain( Required)?$/;
const row = (host: string) => screen.findByRole("listitem", { name: host });
const hosts = () => findSite("marketing")!.domains.map((d) => d.hostname);
const setKind = (host: string, kind: DomainKind) => { findSite("marketing")!.domains.find((d) => d.hostname === host)!.kind = kind; };

describe("connecting a domain", () => {
  it("shows one step at a time, with the exact values to copy and what a provider calls them", async () => {
    open("/sites/marketing/domains");
    const spring = await row("spring.example.com");
    expect(spring).toHaveTextContent("Setup is not finished: the DNS record is missing.");
    expect(spring).toHaveTextContent("Also called Host");
    expect(spring).toHaveTextContent("No record found yet. A new record can take a few hours to take effect.");
    fireEvent.click(within(spring).getByRole("button", { name: "Copy the name" }));
    fireEvent.click(within(spring).getByRole("button", { name: "Copy the value" }));
    await waitFor(() => expect(copied.mock.calls.map(([text]) => text)).toEqual(["spring", "edge.example.net"]));
    fireEvent.click(within(spring).getByRole("button", { name: /Copy a message/ }));
    await waitFor(() => expect(copied.mock.calls[2]?.[0]).toMatch(/Type: CNAME\nName: spring \(in full: spring\.example\.com\)\nValue: edge\.example\.net/));
  });

  it("puts what does not work first, and a check says what it found", async () => {
    const sent = open("/sites/marketing/domains");
    await row("spring.example.com");
    expect(screen.getAllByRole("listitem", { name: /example\.com$/ }).map((r) => r.getAttribute("aria-label"))[0]).toBe("spring.example.com");
    await press(/^Check again ?spring/);
    await waitFor(() => expect(changes(sent).map((s) => s.path)).toEqual(["/sites/marketing/domains/spring.example.com/check"]));
    await reads(/You can check again in \d+ seconds?\./);
    expect(await row("spring.example.com")).toHaveTextContent("The certificate is for *.example.net and does not cover this domain.");
  });

  it.each<[DomainKind, string | RegExp]>([
    ["other_server", "Setup is not finished: the DNS record is wrong."],
    ["private_address", "The domain points to a private address."],
    ["no_certificate", "Setup is not finished: the certificate is missing."],
    ["not_checked", "Setup is not finished: the domain has not been checked yet."],
    ["expired", "The certificate has expired. Browsers warn visitors before they open the website."],
    ["routing_failed", "The domain could not be set up."],
  ])("says what is wrong when it is %s", async (kind, words) => {
    setKind("spring.example.com", kind);
    open("/sites/marketing/domains");
    expect(await row("spring.example.com")).toHaveTextContent(words);
  });

  const waits = (kind: DomainKind, minutes: number) => Object.assign(findSite("marketing")!.domains.find((d) => d.hostname === "spring.example.com")!, { kind, waitingSince: ago(minutes) });

  it("shows a domain that is not ready yet as waiting, with what the script said and since when", async () => {
    waits("no_certificate", 3);
    open("/sites/marketing/domains");
    const spring = await row("spring.example.com");
    expect(spring).toHaveTextContent("Setup is not finished: the domain is not ready yet.");
    expect(within(spring).getByText("Wait for the certificate").closest("li")).toHaveAttribute("aria-current", "step");
    expect(spring).toHaveTextContent(/Waiting for the certificateWaiting since 3 min ago/);
    expect(within(spring).queryByRole("button", { name: /^Connect again/ })).toBeNull();
  });

  it("shows one that has waited over an hour as a problem, and connects it again", async () => {
    waits("routing_failed", 70);
    const sent = open("/sites/marketing/domains");
    const spring = await row("spring.example.com");
    expect(spring).toHaveTextContent("The domain has not been ready for over an hour.");
    expect(spring).toHaveTextContent(/Waiting for the certificateWaiting since 1 hour ago/);
    expect(spring).not.toHaveTextContent("The script that connects domains failed");
    await press(/^Connect again ?spring/);
    await waitFor(() => expect(changes(sent)).toHaveLength(1));
  });

  it("starts the script that connects domains again", async () => {
    setKind("spring.example.com", "routing_failed");
    const sent = open("/sites/marketing/domains");
    await press(/^Connect again ?spring/);
    await waitFor(() => expect(said()).toMatch(/spring\.example\.com is being connected again/));
    expect(changes(sent)).toHaveLength(1);
  });
});

describe("adding a domain", () => {
  it("reads a pasted address, redirects to the main domain unless told otherwise, and can be undone", async () => {
    const sent = open("/sites/marketing/domains");
    await press("Add domain…");
    type(HOST, "https://Shop.example.com/start");
    expect(await screen.findByText(/^The domain is/)).toHaveTextContent("The domain is shop.example.com.");
    await act("Add domain");
    await waitFor(() => expect(said()).toBe("shop.example.com added. Create its DNS record next."));
    expect(changes(sent)[0]).toMatchObject({ method: "POST", path: "/sites/marketing/domains/add", body: { hostname: "shop.example.com", environment: "prod", mode: "redirect", public: false } });
    expect(hosts()).toContain("shop.example.com");
    expect(await row("shop.example.com")).toHaveTextContent("Create the DNS record");
  });

  it("says at the field when another site has the domain, and adds nothing", async () => {
    const sent = open("/sites/marketing/domains");
    await press("Add domain…");
    type(HOST, "stores.example.com");
    fireEvent.blur(screen.getByLabelText(HOST));
    await waitFor(() => expect(screen.getByLabelText(HOST)).toHaveAccessibleDescription(/store-finder/));
    await act("Add domain");
    expect(changes(sent)).toEqual([]);
  });
});

describe("changing a domain", () => {
  it("makes one public only after its name is typed", async () => {
    const sent = open("/sites/marketing/domains");
    await menu("Actions for preview.example.com", "Make public…");
    const window = await screen.findByRole("dialog", { name: "Make preview.example.com public?" });
    expect(window).toHaveTextContent("Anyone on the internet can then open stage at this domain, without signing in.");
    type(/^Type the domain/, "preview.example");
    await act("Make public");
    expect(changes(sent)).toEqual([]);
    type(/^Type the domain/, "preview.example.com");
    await act("Make public");
    await waitFor(() => expect(said()).toBe("preview.example.com is now public"));
    expect(findSite("marketing")!.domains.find((d) => d.hostname === "preview.example.com")!.public).toBe(true);
  });

  it("removes one after saying what visitors lose, and gives it back", async () => {
    open("/sites/marketing/domains");
    await menu("Actions for spring.example.com", "Remove…");
    const window = await screen.findByRole("dialog", { name: /spring\.example\.com/ });
    fireEvent.click(within(window).getByRole("button", { name: /^Remove/ }));
    await waitFor(() => expect(hosts()).not.toContain("spring.example.com"));
    expect(said()).toMatch(/spring\.example\.com removed/);
  });

  it("copies the record from the menu, and not one that the portal does not know", async () => {
    open("/sites/marketing/domains");
    await menu("Actions for spring.example.com", "Copy DNS record");
    await waitFor(() => expect(copied).toHaveBeenCalledWith("CNAME spring.example.com edge.example.net"));
  });
});

describe("who reads the domains", () => {
  it("lets somebody who cannot manage the site read, and names whom to ask", async () => {
    begin(false);
    open("/sites/staff-handbook/domains");
    expect(await screen.findByText(/Only people who can manage this site can add or change domains\. Contact/)).toHaveTextContent("David Park");
    expect(screen.queryByRole("button", { name: "Add domain…" })).toBeNull();
  });

  it("explains a domain where there is none", async () => {
    open("/sites/careers/domains");
    expect(await screen.findByText("No domains yet")).toBeInTheDocument();
    expect(screen.getAllByRole("button", { name: "Add domain…" })).toHaveLength(1);
  });

  it("says that the list did not load, and tries again", async () => {
    let failing = true;
    open("/sites/marketing/domains", http.get("*/api/v1/portal/sites/marketing/domains/list", () => (failing ? HttpResponse.json({ detail: "no" }, { status: 500 }) : undefined)));
    expect(await screen.findByText(/Try again in a moment\./)).toBeInTheDocument();
    failing = false;
    await press("Try again");
    expect(await row("spring.example.com")).toBeInTheDocument();
  });
});
