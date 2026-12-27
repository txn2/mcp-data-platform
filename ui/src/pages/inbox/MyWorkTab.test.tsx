import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, describe, expect, it } from "vitest";

import { useNavBadges } from "@/components/layout/nav/useNavBadges";
import { items } from "@/mocks/data/workStore";
import { useAuthStore } from "@/stores/auth";
import { act, endProjects, menu, serveProjects, wasChanged } from "@/test/projects";
import { renderAt } from "@/test/serve";
import { InboxPage } from "./InboxPage";

// My work is a tab of the Inbox (#3639).

afterEach(endProjects);

const LATE = "Ask for the figures of November";
const FOOTER = "Fix the footer links";
const one = (title: string) => items.find((x) => x.title === title)!;
const tab = (name: RegExp) => screen.findByRole("tab", { name });
const oneWaits = http.get("*/portal/waiting", () => HttpResponse.json({ data: [], total: 1, unavailable: [], limit: 50, offset: 0 }));

function Bar() {
  const external = useAuthStore((s) => s.user?.portal?.external ?? false);
  return <p data-testid="bar">{useNavBadges(!external)["/feedback"]!.label}</p>;
}

function open(address: string, ...first: HttpHandler[]) {
  const sent = serveProjects(...first);
  return { sent, show: () => renderAt(address, (at) => <><Bar /><InboxPage {...at} /></>) };
}

describe("My work in the Inbox", () => {
  it("puts what is late first, and closes an item where it is listed, which changes both numbers", async () => {
    open("/feedback#work", oneWaits).show();
    const late = await screen.findByRole("region", { name: "Overdue" });
    expect(within(late).getByRole("link", { name: LATE })).toBeInTheDocument();
    const due = () => Number(/(\d+) work item/.exec(screen.getByTestId("bar").textContent)?.[1] ?? 0);
    await waitFor(() => expect(due()).toBeGreaterThan(0));
    const before = due();
    expect(screen.getByTestId("bar")).toHaveTextContent(/^1 item needs your attention, /);
    expect(await tab(new RegExp(`^My work ?${before}$`))).toHaveAttribute("aria-selected", "true");
    await menu(`Status of ${LATE}: ${one(LATE).state === "blocked" ? "Blocked" : "To Do"}`, /^Closed/);
    await act("Move to Closed");
    await waitFor(() => expect(one(LATE)).toMatchObject({ state: "closed", outcome: "done" }));
    await waitFor(() => expect(due()).toBe(before - 1));
    expect(await tab(before === 1 ? /^My work$/ : new RegExp(`^My work ?${before - 1}$`))).toBeInTheDocument();
  });

  it("says by name who changed an item first, where the page has not read that name yet", async () => {
    open("/feedback#work", http.patch("*/projects/:id/work/:ref", () => wasChanged("priya.patel@example.com"))).show();
    await menu(`Status of ${FOOTER}: To Do`, /^Move to Backlog|^Backlog/);
    expect((await screen.findAllByText(/Priya Patel just changed this item/)).length).toBeGreaterThan(0);
  });

  it("finds by word, keeps it in the address of the tab, and the tabs stay in their order", async () => {
    open("/feedback?q=figures#work").show();
    expect(await screen.findByRole("link", { name: LATE })).toBeInTheDocument();
    expect(screen.queryByRole("link", { name: FOOTER })).toBeNull();
    fireEvent.change(screen.getByRole("searchbox", { name: "Search your work items" }), { target: { value: "footer" } });
    expect(await screen.findByRole("link", { name: FOOTER })).toBeInTheDocument();
    expect(window.location.search + window.location.hash).toBe("?q=footer#work");
    expect(screen.getAllByRole("tab").map((t) => t.textContent!.replace(/\d+\+?$/, ""))).toEqual(["Waiting for you", "My work", "Recent", "General", "Notifications"]);
  });

  it("is not there for a person from outside the organization, and not asked for", async () => {
    const { sent, show } = open("/feedback#work", oneWaits);
    useAuthStore.setState((s) => ({ user: { ...s.user!, portal: { external: true } } }));
    show();
    expect(await tab(/^Waiting for you/)).toHaveAttribute("aria-selected", "true");
    await waitFor(() => expect(screen.getByTestId("bar")).toHaveTextContent(/^1 item needs your attention$/));
    expect(screen.queryByRole("tab", { name: /^My work/ })).toBeNull();
    expect(sent.filter((r) => /my-work|work\/list/.test(r.path))).toEqual([]);
  });
});
