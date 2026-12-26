import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { hushToast, useToastState } from "@/lib/toast";
import { factsOf, pageAt, pagesNow } from "@/mocks/data/pages";
import { knowledgePageHandlers } from "@/mocks/handlers/knowledgePages";
import { useAuthStore } from "@/stores/auth";
import { signIn } from "@/test/applicationHarness";
import { openKnowledge } from "@/test/knowledge";
import { headingsOf } from "./headings";
import { withoutLink } from "./refLinks";

const PATH = "/api/v1/portal/knowledge-pages";

let restore: () => void;
beforeEach(() => {
  signIn("sarah.chen@example.com", true);
  localStorage.clear();
  restore = pagesNow();
});
afterEach(() => {
  cleanup();
  hushToast();
  restore();
  vi.unstubAllGlobals();
});

const open = (address: string, ...first: HttpHandler[]) => openKnowledge(`/knowledge${address}`, ...first, ...knowledgePageHandlers);
const press = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("button", { name }));
const menu = async (name: string | RegExp) => fireEvent.pointerDown(await screen.findByRole("button", { name }), { button: 0, ctrlKey: false });
const item = async (name: string | RegExp) => fireEvent.click(await screen.findByRole("menuitem", { name }));
const said = () => useToastState.getState().shown;
const says = (text: string | RegExp) => waitFor(() => expect(said()?.text).toMatch(text));
const title = (name: string) => screen.findByRole("heading", { level: 1, name });
const at = () => window.location.pathname.replace(/^\/portal/, "") + window.location.search;
const refuses = (method: "get" | "post" | "put" | "delete", path: string, status = 500) => http[method](`${PATH}/${path}`, () => HttpResponse.json({ status, detail: "the database did not answer" }, { status }));
const reader = () => {
  localStorage.setItem("mock-persona", "analyst");
  useAuthStore.setState({ user: { user_id: "d", email: "d@example.com", roles: [], is_admin: false, portal: { knowledge: "read" } } });
};

describe("the list of pages", () => {
  it("deletes a page after asking, and brings it back", async () => {
    open("/pages?q=opening");
    await screen.findByRole("row", { name: /The list for opening day/ });
    await menu(/^Actions for The list for opening day/);
    await item("Delete…");
    const asks = await screen.findByRole("dialog");
    expect(asks).toHaveTextContent("It is kept in Trash for 30 days and can be restored.");
    fireEvent.click(within(asks).getByRole("button", { name: "Delete page" }));
    await says(/was moved to Trash/);
    expect(pageAt("kp-long")?.deleted_at).toBeDefined();
    said()!.undo!();
    await says("Page restored");
    expect(pageAt("kp-long")?.deleted_at).toBeUndefined();
  });

  it("says in the question when deleting did not work", async () => {
    open("/pages?q=opening", refuses("delete", ":id"));
    await screen.findByRole("row", { name: /The list for opening day/ });
    await menu(/^Actions for The list for opening day/);
    await item("Delete…");
    await press("Delete page");
    expect(await within(screen.getByRole("dialog")).findByText(/The page could not be deleted.*The database did not answer/)).toBeInTheDocument();
    expect(pageAt("kp-long")?.deleted_at).toBeUndefined();
  });

  it("offers a reader nothing that would be refused", async () => {
    reader();
    open("/pages?q=opening");
    await screen.findByRole("row", { name: /The list for opening day/ });
    expect(screen.queryByRole("button", { name: "New page" })).toBeNull();
    await menu(/^Actions for The list for opening day/);
    expect(await screen.findByRole("menuitem", { name: "View in graph" })).toBeInTheDocument();
    expect(screen.queryByRole("menuitem", { name: /Edit|Delete/ })).toBeNull();
  });

  it("goes on from words that no page has", async () => {
    open("/pages?q=zebra");
    await press("Create a page");
    await waitFor(() => expect(at()).toBe("/knowledge/new?title=zebra"));
  });

  it("brings back built-in pages, and says what came of it", async () => {
    open("/pages");
    await screen.findAllByRole("row");
    await menu("More actions for this list");
    await item(/Restore built-in pages/);
    expect(await screen.findByText(/No built-in pages are hidden|built-in pages? restored/)).toBeInTheDocument();
    cleanup();
    open("/pages", refuses("post", "restore-builtin"));
    await screen.findAllByRole("row");
    await menu("More actions for this list");
    await item(/Restore built-in pages/);
    expect(await screen.findByText("The built-in pages could not be restored.")).toBeInTheDocument();
  });

  it("says what did not load", async () => {
    open("/pages", refuses("get", "list"));
    expect(await screen.findByText("The pages could not be loaded")).toBeInTheDocument();
  });

  it("says once that an attribute is gone", async () => {
    open("/pages", http.get(`${PATH}/list`, () => HttpResponse.json({ items: [], total: 0, all: 0, filters: {}, page: 1, per_page: 50, removed_filters: ["a.b"] })));
    expect(await screen.findByText("One filter was removed")).toBeInTheDocument();
    expect(await screen.findByText("No pages yet")).toBeInTheDocument();
  });
});

describe("Trash", () => {
  it("restores a page, and says when it did not", async () => {
    pageAt("kp-old")!.deleted_at = new Date().toISOString();
    open("/trash");
    expect(await screen.findByRole("row", { name: /Prices in spring/ })).toHaveTextContent("30 days");
    await menu(/^Actions for Prices in spring/);
    await item("Restore");
    await says("Page restored");
    expect(pageAt("kp-old")?.deleted_at).toBeUndefined();
    said()!.undo!();
    await waitFor(() => expect(pageAt("kp-old")?.deleted_at).toBeDefined());
    cleanup();
    open("/trash", refuses("post", ":id/restore"));
    await screen.findByRole("row", { name: /Prices in spring/ });
    await menu(/^Actions for Prices in spring/);
    await item("Restore");
    await says(/could not be restored: /);
  });

  it("is empty until something is deleted", async () => {
    open("/trash", http.get(`${PATH}/trash/list`, () => HttpResponse.json({ items: [], total: 0, all: 0, filters: {}, page: 1, per_page: 50, retention_days: 0 })));
    expect(await screen.findByText("The trash is empty")).toBeInTheDocument();
    expect(screen.getByText("Deleted pages are kept until they are restored.")).toBeInTheDocument();
  });
});

describe("a page", () => {
  it("shows the text, where it comes from and who changed it", async () => {
    open("/pages/kp-returns");
    expect(await title("Returns without a receipt")).toBeInTheDocument();
    expect(await screen.findByText("Marcus Johnson")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Version 12" })).toBeInTheDocument();
    expect(screen.getByText("Your organization")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Edit" })).toBeInTheDocument();
    expect(await screen.findByRole("list", { name: "Insights" })).toBeInTheDocument();
  });

  it("names the vendor of a page from an API, and offers no editing", async () => {
    open("/pages/kp-vendor-stripe-overview");
    expect((await screen.findByText(/^Updated/)).parentElement).toHaveTextContent(/^StripeUpdated/);
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    expect(document.body.textContent).not.toContain("catalog:");
  });

  it("opens by its name in the address as well", async () => {
    open("/pages/returns");
    expect(await title("Returns without a receipt")).toBeInTheDocument();
  });

  it("never runs what somebody wrote into the text", async () => {
    pageAt("kp-old")!.body = 'Hello <img src="x" onerror="alert(1)"> [press](javascript:alert(1)) <script>bad()</script>';
    open("/pages/kp-old");
    await title("Prices in spring");
    await screen.findByText(/Hello/);
    expect(document.querySelector("[onerror], script, a[href^='javascript']")).toBeNull();
  });

  it("lets a writer say that an old page is still right, and take it back", async () => {
    open("/pages/kp-old");
    await press("Mark as up to date");
    await says("Page confirmed as up to date");
    expect(await screen.findByText(/confirmed .* that it is up to date/)).toBeInTheDocument();
    expect(screen.queryByText(/This page has not been updated since/)).toBeNull();
    cleanup();
    restore();
    restore = pagesNow();
    open("/pages/kp-old", refuses("post", ":id/confirm"));
    await press("Mark as up to date");
    await says(/^The page could not be confirmed: /);
    expect(await screen.findByRole("button", { name: "Mark as up to date" })).toBeEnabled();
  });

  it("does not say so about a version that nobody saw, and shows the new one", async () => {
    const sent = open("/pages/kp-old");
    await screen.findByRole("button", { name: "Mark as up to date" });
    const page = pageAt("kp-old")!;
    const read = page.current_version;
    Object.assign(page, { current_version: read + 1, body: "The prices changed in May." });
    await press("Mark as up to date");
    await says("This page was changed while you were reading it. The latest text is shown.");
    expect(await screen.findByText("The prices changed in May.")).toBeInTheDocument();
    expect(screen.queryByText(/confirmed .* that it is up to date/)).toBeNull();
    expect(sent.filter((s) => s.path.endsWith("/confirm"))).toHaveLength(1);
  });

  it("does not repeat a title that the text begins with", async () => {
    open("/pages/kp-seed-1");
    await title("Fiscal Calendar");
    await screen.findByText(/February - April/);
    expect(screen.getAllByRole("heading", { name: "Fiscal Calendar" })).toHaveLength(1);
  });

  it("shows a reader the age and no way to change it", async () => {
    reader();
    open("/pages/kp-old");
    expect(await screen.findByText(/This page has not been updated since/)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /still right|^Edit/ })).toBeNull();
    expect(screen.queryByText("Based on insights")).toBeNull();
  });

  it("offers to write an empty page", async () => {
    open("/pages/kp-empty");
    await press("Add text");
    await waitFor(() => expect(at()).toBe("/knowledge/pages/kp-empty/edit"));
  });

  it("folds a long summary", async () => {
    open("/pages/kp-long");
    await press("Show full summary");
    expect(screen.getByRole("button", { name: "Show less" })).toHaveAttribute("aria-expanded", "true");
  });

  it("leads to the headings", async () => {
    open("/pages/kp-returns");
    fireEvent.click(await screen.findByRole("button", { name: "Who to ask" }));
    expect(document.activeElement).toHaveTextContent("Who to ask");
    expect(document.activeElement?.tagName).toMatch(/^H/);
  });

  it("is deleted from its menu, and leads back to the list", async () => {
    open("/pages/kp-returns?f.tag=stores");
    await menu("More actions");
    await item("Delete…");
    await press("Delete page");
    await waitFor(() => expect(at()).toBe("/knowledge/pages?f.tag=stores"));
  });
});

describe("a page that is not shown", () => {
  it("in Trash is restored from its address", async () => {
    pageAt("kp-old")!.deleted_at = new Date().toISOString();
    open("/pages/kp-old");
    expect(await screen.findByText("“Prices in spring” is in Trash")).toBeInTheDocument();
    await press("Restore page");
    expect(await screen.findByRole("button", { name: "Edit" })).toBeInTheDocument();
  });

  it("says when it could not be brought back", async () => {
    pageAt("kp-old")!.deleted_at = new Date().toISOString();
    open("/pages/kp-old", refuses("post", ":id/restore"));
    await press("Restore page");
    expect(await screen.findByText("The page could not be restored.")).toBeInTheDocument();
  });

  it("says who can help when it is closed, and what to do when there is none", async () => {
    open("/pages/kp-closed");
    expect(await screen.findByText("You do not have access to this page")).toBeInTheDocument();
    expect(screen.getByText(/[Vv]isible only to people who can use Northwind/)).toBeInTheDocument();
    cleanup();
    open("/pages/kp-nope");
    expect(await screen.findByText("Page not found")).toBeInTheDocument();
  });

  it("offers to try again when it did not load", async () => {
    open("/pages/kp-returns", refuses("get", ":id"));
    expect(await screen.findByRole("button", { name: "Try again" })).toBeInTheDocument();
  });
});

describe("what a page refers to", () => {
  const card = async () => (await screen.findByRole("heading", { name: /Related items/ })).closest<HTMLElement>("[data-slot=card]")!;

  it("takes off what somebody added, and puts it back", async () => {
    open("/pages/kp-returns");
    fireEvent.click(await within(await card()).findByRole("button", { name: /^Remove “Regional review deck”/ }));
    await says("“Regional review deck” removed");
    await waitFor(async () => expect(within(await card()).queryByText("Regional review deck")).toBeNull());
    said()!.undo!();
    await waitFor(async () => expect(within(await card()).getByText("Regional review deck")).toBeInTheDocument());
  });

  it("takes the link to something deleted out of the text, and puts it back", async () => {
    open("/pages/kp-returns");
    fireEvent.click(await within(await card()).findByRole("button", { name: "Remove link" }));
    await says("Link removed from the text");
    expect(pageAt("kp-returns")!.body).toContain("was in the returns workbook.");
    said()!.undo!();
    await waitFor(() => expect(pageAt("kp-returns")!.body).toContain("(mcp:asset:ast-gone)"));
  });

  it("says when neither worked", async () => {
    open("/pages/kp-returns", refuses("post", ":id/refs"), refuses("put", ":id"));
    fireEvent.click(await within(await card()).findByRole("button", { name: /^Remove “Regional review deck”/ }));
    await says(/could not be removed: /);
    fireEvent.click(await within(await card()).findByRole("button", { name: "Remove link" }));
    await says(/could not be removed: /);
  });

  it("adds what is chosen, and explains what cannot be", async () => {
    open("/pages/kp-returns");
    fireEvent.click(await within(await card()).findByRole("button", { name: "Add" }));
    const field = await screen.findByRole("combobox", { name: /Related items/ });
    fireEvent.focus(field);
    fireEvent.change(field, { target: { value: "returns" } });
    expect(await screen.findByRole("option", { name: /Returns without a receipt/ })).toHaveTextContent("This page");
    fireEvent.click(await screen.findByRole("option", { name: /Returns Reason Codes/ }));
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Add" }));
    await says("1 reference added");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    await waitFor(async () => expect(within(await card()).getByText("Returns Reason Codes")).toBeInTheDocument());
    said()!.undo!();
    await waitFor(async () => expect(within(await card()).queryByText("Returns Reason Codes")).toBeNull());
  });

  it("keeps the page when the references did not load", async () => {
    open("/pages/kp-returns", refuses("get", ":id/refs"));
    expect(await title("Returns without a receipt")).toBeInTheDocument();
    expect(await within(await card()).findByText("Try again in a moment.")).toBeInTheDocument();
  });

  it("offers a reader no change", async () => {
    reader();
    open("/pages/kp-returns");
    await within(await card()).findByText("Regional review deck");
    expect(within(await card()).queryByRole("button", { name: /Take|Add/ })).toBeNull();
  });
});

describe("the versions of a page", () => {
  it("shows what changed, goes back to one, and can be undone", async () => {
    open("/pages/kp-returns");
    const body = pageAt("kp-returns")!.body;
    await press("Version 12");
    await press("Open version 10");
    expect(await screen.findByRole("heading", { name: "Changes since this version" })).toBeInTheDocument();
    await press("Restore version 10");
    await says("Version 10 was restored as version 13");
    expect(pageAt("kp-returns")!.body).not.toBe(body);
    said()!.undo!();
    await waitFor(() => expect(pageAt("kp-returns")!.body).toBe(body));
  });

  it("does not write over what somebody else wrote meanwhile", async () => {
    open("/pages/kp-returns");
    await press("Version 12");
    await press("Open version 10");
    await screen.findByRole("button", { name: "Restore version 10" });
    pageAt("kp-returns")!.current_version = 13;
    await press("Restore version 10");
    expect(await screen.findByText(/Someone else changed the page\. Close this window to see the latest version\./)).toBeInTheDocument();
  });

  it("reads fifty at a time", async () => {
    open("/pages/kp-long");
    await press("Version 82");
    expect(await screen.findByText("1 to 50 of 82")).toBeInTheDocument();
    await press("Older");
    expect(await screen.findByText("51 to 82 of 82")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Older" })).toBeDisabled();
    await press("Newer");
    expect(await screen.findByText("1 to 50 of 82")).toBeInTheDocument();
  });

  it("says what the only version is, and offers a reader no way back", async () => {
    open("/pages/kp-empty");
    await press("Version 1");
    expect(await screen.findByText(/This is the first version/)).toBeInTheDocument();
    await press("Open version 1");
    expect(await screen.findByText("This is the current version.")).toBeInTheDocument();
    cleanup();
    reader();
    open("/pages/kp-returns");
    await press("Version 12");
    await press("Open version 10");
    await screen.findByRole("heading", { name: "Changes since this version" });
    expect(screen.queryByRole("button", { name: /Restore version/ })).toBeNull();
    await press("All versions");
    expect(await screen.findByRole("list", { name: "Versions" })).toBeInTheDocument();
  });

  it("says when they did not load", async () => {
    open("/pages/kp-returns", refuses("get", ":id/versions/list"));
    await press("Version 12");
    expect(await within(await screen.findByRole("dialog")).findByText("Try again in a moment.")).toBeInTheDocument();
  });
});

describe("the text", () => {
  it("lists the headings a reader sees", () => {
    expect(headingsOf("# One\n```\n# not this\n```\n## [Two](mcp:asset:a) and `three`\n#### deeper")).toEqual(["One", "Two and three"]);
  });

  it("loses only the link to one thing", () => {
    const urn = "mcp:dataset:(trino,acme,a.b)";
    expect(withoutLink(`See [the list](${urn}), [it](<${urn}>) and ${urn}. [Other](mcp:asset:x)`, { urn, label: "b" })).toBe("See the list, it and b. [Other](mcp:asset:x)");
  });
});

it("a page that the server says may not be edited has no Edit", async () => {
  open("/pages/kp-returns", http.get(`${PATH}/:id/facts`, () => HttpResponse.json({ ...factsOf(pageAt("kp-returns")!, false), may_edit: false })));
  await title("Returns without a receipt");
  await waitFor(() => expect(screen.queryByRole("button", { name: "Edit" })).toBeNull());
});
