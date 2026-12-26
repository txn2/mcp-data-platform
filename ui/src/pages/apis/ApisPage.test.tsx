import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { apiBrowseHandlers } from "@/mocks/handlers/apis";
import { apiCatalogHandlers } from "@/mocks/handlers/apiCatalogs";
import { apiChangeHandlers } from "@/mocks/handlers/apiChanges";
import { renderAt, serve } from "@/test/serve";
import { ApisPage } from "./ApisPage";

const all = [...apiBrowseHandlers, ...apiChangeHandlers, ...apiCatalogHandlers];
const open = (search = "", scope?: "admin") => renderAt(`${scope ? "/admin" : ""}/apis${search}`, (at) => <ApisPage scope={scope} {...at} />);
const search = () => screen.findByRole("searchbox", { name: "Search the operations" });
/** The list on the left. The services on the right name operations too. */
const listed = (name: RegExp) => within(screen.getByRole("region", { name: "Operations" })).queryByRole("link", { name });
const address = () => window.location.pathname + window.location.search;
const press = (name: string | RegExp, role = "button") => fireEvent.click(screen.getByRole(role, { name }));

beforeEach(() => {
  localStorage.clear();
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: () => {}, removeEventListener: () => {} }));
  vi.stubGlobal("scrollTo", () => {});
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("finding an operation", () => {
  it("opens the first service and lists what it can do by topic", async () => {
    serve(...all);
    open("?connection=shop");
    // One with four topics stands under the first only.
    await waitFor(() => expect(listed(/Accepts a return and pays the money back/)).toBeTruthy());
    expect(screen.getByRole("heading", { name: "Choose an operation" })).toBeTruthy();
    expect(screen.getByRole("button", { name: "Orders 5" }).getAttribute("aria-expanded")).toBe("true");
  });

  it("searches on the server, keeps the words in the address and says how many fit", async () => {
    const sent = serve(...all);
    open("?connection=shop");
    fireEvent.change(await search(), { target: { value: "return" } });
    await waitFor(() => expect(sent.some((r) => r.path.includes("operation-list?q=return&"))).toBe(true));
    await waitFor(() => expect(screen.getByText("3 of 18 operations")).toBeTruthy());
    await waitFor(() => expect(address().replace("/portal", "")).toBe("/apis?connection=shop&q=return"));
    fireEvent.change(await search(), { target: { value: "nothing like it" } });
    fireEvent.click(await screen.findByRole("button", { name: "Show all operations" }));
    await waitFor(() => expect(listed(/Lists customers/)).toBeTruthy());
  });

  it("shows only what changes data", async () => {
    serve(...all);
    open("?connection=shop");
    fireEvent.click(await screen.findByRole("button", { name: "Change 7" }));
    await waitFor(() => expect(listed(/Lists customers/)).toBeNull());
    expect(listed(/Deletes a customer/)).toBeTruthy();
  });

  it("reads a topic of a very long list only when it is opened, 50 at a time", async () => {
    const sent = serve(...all);
    open("?connection=warehouse");
    const topic = await screen.findByRole("button", { name: /^warehouse,\s*Customers/ }, { timeout: 5000 });
    expect(topic.getAttribute("aria-expanded")).toBe("false");
    expect(sent.some((r) => r.path.includes("f.group"))).toBe(false);
    fireEvent.click(topic);
    const list = () => within(screen.getByRole("region", { name: "Operations" })).queryAllByRole("link");
    await waitFor(() => expect(list()).toHaveLength(50));
    press("Show 50 more of 100");
    await waitFor(() => expect(list()).toHaveLength(100));
  });

  it("goes to an operation and back to the list as it was", async () => {
    serve(...all);
    open("?connection=shop&q=return");
    fireEvent.click(await screen.findByRole("link", { name: /Reads one return/ }));
    expect(await screen.findByRole("heading", { name: "Reads one return" })).toBeTruthy();
    expect(address()).toBe("/apis?connection=shop&q=return&spec=shop&op=get_return");
    window.history.back();
    await waitFor(() => expect(address().replace("/portal", "")).toBe("/apis?connection=shop&q=return"));
  });

  it.each([
    ["courier", "The operations of this service are not listed"],
    ["payroll", "You may not use any operation of this service"],
  ])("says why %s has nothing to show", async (name, title) => {
    serve(...all);
    open(`?connection=${name}`);
    expect(await screen.findByText(title)).toBeTruthy();
  });

  it("names the parts that could not be read", async () => {
    serve(...all);
    open("?connection=regional-operations-and-store-support-reporting-shop-read-only");
    expect(await screen.findByText(/Two parts|2 parts of this API are missing here: “returns”, “vouchers”/)).toBeTruthy();
  });

  it("says whom to ask when there is no connection", async () => {
    serve(http.get("/api/v1/apis/list", () => HttpResponse.json({ items: [], total: 0, all: 0, filters: {}, page: 1, per_page: 50 })));
    open();
    expect(await screen.findByText("You cannot use a connection to an API yet")).toBeTruthy();
  });
});

describe("one operation", () => {
  it("opens a link of before, and says when it is gone", async () => {
    serve(...all);
    open("?connection=shop&spec=shop&op=get_basket");
    expect(await screen.findByText("This operation is not here any more")).toBeTruthy();
    press("Show all operations");
    expect(await screen.findByRole("heading", { name: "Choose an operation" })).toBeTruthy();
  });

  it("opens a group, also one that the first answer left out", async () => {
    const sent = serve(...all);
    open("?connection=shop&op=list_products");
    fireEvent.click(await screen.findByRole("button", { name: "items" }));
    await waitFor(() => expect(sent.some((r) => r.path.includes("/operations/list_products/shapes/Category"))).toBe(true));
    fireEvent.click(await screen.findByRole("button", { name: "inside" }, { timeout: 5000 }));
    expect(screen.getAllByText("inside")).toHaveLength(2);
    expect(screen.getByText("The vendor will remove this operation.")).toBeTruthy();
  });

  it("puts the values of a saved call into the request, and takes them back", async () => {
    serve(...all);
    open("?connection=shop&op=get_order");
    fireEvent.click(await screen.findByRole("button", { name: "Put its values into the request: Read an order for a complaint" }));
    expect(screen.getByLabelText("Request", { selector: "pre" }).textContent).toContain("/orders/10482");
    expect(screen.getByText("No values were published with it.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Order from the archive/ })).toBeNull();
  });
});

describe("trying it", () => {
  it("reads with one value and shows the answer", async () => {
    const sent = serve(...all);
    open("?connection=shop&op=get_order");
    fireEvent.click(await screen.findByRole("button", { name: "Try it…" }));
    expect(screen.getByText(/It reads from/).textContent).toContain("your own access rules apply");
    press("Send");
    expect(await screen.findByText("Type a value.")).toBeTruthy();
    fireEvent.change(screen.getByRole("textbox", { name: "order_id" }), { target: { value: "10482" } });
    press("Send");
    expect((await screen.findByText(/It worked, after 212 ms/)).textContent).toContain("200");
    expect(sent.find((r) => r.method === "POST")).toMatchObject({ path: "/api/v1/apis/shop/operations/get_order/try?spec=shop", body: { path_params: { order_id: "10482" } } });
  });

  it("says before the call that it changes data", async () => {
    const sent = serve(...all);
    open("?connection=shop&op=delete_customer");
    fireEvent.click(await screen.findByRole("button", { name: "Try it…" }));
    expect(screen.getByRole("dialog").textContent).toContain("This changes real data in shop. The portal cannot undo it.");
    expect(sent.some((r) => r.method === "POST")).toBe(false);
    expect(screen.getByRole("button", { name: "Send and change data" })).toBeTruthy();
  });

  it("does not send a body with parts that were not replaced", async () => {
    const sent = serve(...all);
    open("?connection=shop&op=create_access");
    fireEvent.click(await screen.findByRole("button", { name: "Try it…" }));
    fireEvent.change(screen.getByRole("textbox", { name: "customer_id" }), { target: { value: "C-20" } });
    press("Send and change data");
    expect(await screen.findByText("Replace the parts in < > first.")).toBeTruthy();
    expect(sent.some((r) => r.method === "POST")).toBe(false);
  });

  it("sends a password and never shows it again", async () => {
    const sent = serve(...all);
    open("?connection=shop&op=create_access");
    fireEvent.click(await screen.findByRole("button", { name: "Try it…" }));
    fireEvent.change(screen.getByRole("textbox", { name: "customer_id" }), { target: { value: "C-20" } });
    fireEvent.change(screen.getByRole("textbox", { name: "Body, as JSON" }), { target: { value: '{"mail": "a@example.com", "password": "hunter-22222"}' } });
    press("Send and change data");
    await screen.findByText(/after 212 ms/);
    expect(sent.find((r) => r.method === "POST")?.body).toMatchObject({ body: { password: "hunter-22222" } });
    expect(document.body.textContent).toContain('"password": "<password>"');
    expect(document.body.innerHTML).not.toContain("hunter-22222");
    press("Try it…");
    expect(screen.getByRole<HTMLTextAreaElement>("textbox", { name: "Body, as JSON" }).value).not.toContain("hunter-22222");
  });

  it.each([
    ["404", "404 Not found, after 84 ms"],
    ["refused", "You may not make this call."],
    ["failed", "The service did not answer."],
    ["held", "This call waits for an approval."],
  ])("says how a call ended: %s", async (value, words) => {
    serve(...all);
    open("?connection=shop&op=get_order");
    fireEvent.click(await screen.findByRole("button", { name: "Try it…" }));
    fireEvent.change(screen.getByRole("textbox", { name: "order_id" }), { target: { value } });
    press("Send");
    await waitFor(() => expect(document.body.textContent).toContain(words));
  });

  it("says when the call was not sent, and keeps what was typed", async () => {
    serve(http.post("/api/v1/apis/shop/operations/get_order/try", () => HttpResponse.json({ detail: "too many calls, wait a minute" }, { status: 429 })), ...all);
    open("?connection=shop&op=get_order");
    fireEvent.click(await screen.findByRole("button", { name: "Try it…" }));
    fireEvent.change(screen.getByRole("textbox", { name: "order_id" }), { target: { value: "10482" } });
    press("Send");
    expect(await screen.findByText("The call was not sent.")).toBeTruthy();
    press("Try it…");
    expect(screen.getByRole<HTMLInputElement>("textbox", { name: "order_id" }).value).toBe("10482");
  });
});

describe("for administrators", () => {
  it("shows what an API catalog describes and what uses it, without calling it", async () => {
    serve(...all);
    open("?catalog=stripe-api-2025-01&spec=core&op=createCustomer", "admin");
    expect(await screen.findByRole("heading", { name: "Used by" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Try it…" })).toBeNull();
    expect(screen.queryByRole("heading", { name: "Request" })).toBeNull();
  });
});
