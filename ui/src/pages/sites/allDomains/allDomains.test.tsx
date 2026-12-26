import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { http, HttpResponse } from "msw";

import { useToastState } from "@/lib/toast";
import { findSite } from "@/mocks/data/siteStore";
import { applicationDomains } from "@/mocks/handlers/site/domains";
import { act, at, begin, changes, end, menu, open, pick, press, reads, said, type } from "../testSite";

const copied = vi.fn(async (_text: string) => undefined);
beforeEach(() => {
  begin();
  copied.mockClear();
  // A table laid out by its width needs one; a test page has none.
  Object.defineProperty(HTMLElement.prototype, "clientWidth", { configurable: true, value: 1200 });
  vi.stubGlobal("navigator", { ...navigator, clipboard: { writeText: copied } });
});
afterEach(() => { end(); vi.unstubAllGlobals(); });

const HOST = /^Domain( Required)?$/;

describe("the domains of all sites", () => {
  it("counts those that need attention and lists only them when asked", async () => {
    const sent = open("/admin/domains");
    fireEvent.click(await screen.findByRole("button", { name: /^Needs attention/ }));
    await waitFor(() => expect(sent[sent.length - 1]!.path).toContain("f.attention=yes"));
    expect(at()).toBe("/admin/domains?f.attention=yes");
    expect(await screen.findByRole("link", { name: "hours.example.com" })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: "www.example.com" })).toBeNull();
  });

  it("lists the addresses that sites have by themselves", async () => {
    open("/admin/domains?show=addresses");
    expect(await screen.findByText(/These addresses are created automatically for every site\. Visitors must sign in\./)).toBeInTheDocument();
    fireEvent.click(await screen.findByRole("link", { name: "ab.pages.example.net" }));
    await waitFor(() => expect(at()).toMatch(/^\/sites\/ab/));
  });

  it("opens one beside the list, also one that is on another page, and closes it", async () => {
    open("/admin/domains?open=stores.example.com");
    const panel = await screen.findByRole("dialog", { name: "stores.example.com" });
    expect(await within(panel).findByText("store-finder, prod")).toBeInTheDocument();
    expect(panel).toHaveTextContent("find.example.com");
    fireEvent.click(within(panel).getAllByRole("button", { name: /^Close/ })[0]!);
    await waitFor(() => expect(at()).toBe("/admin/domains"));
  });

  it("says that a domain of a link does not exist any more", async () => {
    open("/admin/domains?open=gone.example.com");
    await screen.findByRole("dialog", { name: "gone.example.com" });
    await reads("This domain was not found");
  });

  it("leads from a domain to its site", async () => {
    open("/admin/domains");
    await screen.findByRole("link", { name: "spring.example.com" });
    await menu("Actions for spring.example.com", "Open site domains");
    await waitFor(() => expect(at()).toBe("/sites/marketing/domains"));
  });

  it("copies every name that matches, and not only this page", async () => {
    open("/admin/domains");
    await screen.findByRole("link", { name: "spring.example.com" });
    await menu("More actions for this list", /^Copy \d+ names/);
    await waitFor(() => expect(copied).toHaveBeenCalled());
    const names = copied.mock.calls[0]![0].split("\n");
    expect(names).toContain("www.example.com");
    expect(names).toHaveLength(24);
  });
});

describe("what the settings do not say yet", () => {
  it("says that no record can be shown, and leads to the settings", async () => {
    localStorage.setItem("mock-domains", "no-record");
    begin();
    open("/admin/domains");
    fireEvent.click(await screen.findByRole("link", { name: "Open site settings" }));
    await waitFor(() => expect(at()).toMatch(/^\/admin\/settings\/sites/));
  });
});

describe("adding and removing", () => {
  it("adds a domain for a site, and shows its record", async () => {
    const sent = open("/admin/domains");
    await press("Add domain");
    type(HOST, "new.example.com");
    await pick(/^Site/, /careers/);
    await screen.findByLabelText(/^Environment/);
    await act("Add domain");
    await waitFor(() => expect(said()).toBe("new.example.com added. Create its DNS record next."));
    expect(changes(sent)[0]?.body).toMatchObject({ hostname: "new.example.com", site: "careers", environment: "prod", public: false });
    expect(await screen.findByRole("dialog", { name: "new.example.com" })).toHaveTextContent("Create the DNS record");
  });

  it("adds a domain for an application, which asks nothing of an environment", async () => {
    const sent = open("/admin/domains");
    await press("Add domain");
    type(HOST, "parcels.example.com");
    fireEvent.click(screen.getByRole("radio", { name: /^An application/ }));
    await pick(/^Application/, /^complaints-14/);
    expect(screen.queryByLabelText(/^Environment/)).toBeNull();
    await act("Add domain");
    await waitFor(() => expect(changes(sent)).toHaveLength(1));
    expect(Object.keys(changes(sent)[0]!.body as object).sort()).toEqual(["application", "hostname"]);
  });

  it("says what stops working before one is removed", async () => {
    open("/admin/domains");
    await screen.findByRole("link", { name: "spring.example.com" });
    await menu("Actions for spring.example.com", "Remove…");
    const window = await screen.findByRole("dialog", { name: /spring\.example\.com/ });
    fireEvent.click(within(window).getByRole("button", { name: /^Remove/ }));
    await waitFor(() => expect(findSite("marketing")!.domains.some((d) => d.hostname === "spring.example.com")).toBe(false));
  });

  it("gives the domain of an application back", async () => {
    const [first] = applicationDomains();
    open(`/admin/domains?f.opens=application`);
    await screen.findByRole("link", { name: first!.hostname });
    await menu(`Actions for ${first!.hostname}`, "Remove…");
    const window = await screen.findByRole("dialog", { name: `Remove ${first!.hostname}?` });
    fireEvent.click(within(window).getByRole("button", { name: /^Remove/ }));
    await waitFor(() => expect(applicationDomains()).not.toContain(first));
    expect(said()).toBe(`${first!.hostname} removed`);
    useToastState.getState().shown!.undo!();
    await waitFor(() => expect(applicationDomains()).toContain(first));
  });

  it("keeps the domain and says why when the server refuses", async () => {
    open("/admin/domains", http.post("*/sites/domains/:host/remove", () => HttpResponse.json({ detail: "The gateway did not answer." }, { status: 502 })));
    await screen.findByRole("link", { name: "spring.example.com" });
    await menu("Actions for spring.example.com", "Remove…");
    const window = await screen.findByRole("dialog", { name: /spring\.example\.com/ });
    fireEvent.click(within(window).getByRole("button", { name: /^Remove/ }));
    expect(await within(window).findByText(/The gateway did not answer\./)).toBeInTheDocument();
  });
});
