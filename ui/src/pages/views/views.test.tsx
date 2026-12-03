import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { renderViews, serveViews } from "@/test/viewsHarness";
import { ViewRoutes } from "./ViewRoutes";
import { SaveAsView } from "./SaveAsView";

// The saved views pages (#2505) against the MSW handlers: the Views tab, one
// view in each layout, the form, sharing, delete and the refusals.

const navigate = vi.fn();

function open(route: string) {
  return renderViews(<ViewRoutes route={route} onNavigate={navigate} />);
}

beforeEach(() => {
  navigate.mockClear();
  window.innerWidth = 1280;
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe("Views list", () => {
  it("lists my views with who each is shared with, and no counts", async () => {
    serveViews();
    open("/views");
    expect(await screen.findByText("Sales work")).toBeTruthy();
    expect(screen.getByRole("tab", { name: "Mine 3" }).getAttribute("aria-selected")).toBe("true");
    expect(await screen.findByText("analyst persona · can view")).toBeTruthy();
    expect(await screen.findByText("2 audiences · some can edit")).toBeTruthy();
    expect(screen.getByText("Board by status")).toBeTruthy();
    expect(screen.getByText(/No counts on this list/)).toBeTruthy();
  });

  it("lists the views shared with me with their owner and what I can do", async () => {
    serveViews();
    open("/views");
    fireEvent.click(await screen.findByRole("tab", { name: "Shared with me 2" }));
    const row = screen.getByText("Quarterly pack").closest("tr")!;
    expect(within(row).getByText("sam@example.com")).toBeTruthy();
    expect(within(row).getByText("View")).toBeTruthy();
    const editable = screen.getByText("Data quality checks").closest("tr")!;
    expect(within(editable).getByText("Edit filters")).toBeTruthy();
    fireEvent.click(screen.getByText("Quarterly pack"));
    expect(navigate).toHaveBeenCalledWith("/views/view-102");
  });

  it("says there are no views yet and points to Assets", async () => {
    serveViews(http.get("/api/v1/portal/views", () => HttpResponse.json({ views: null })));
    open("/views");
    expect(await screen.findByText("No views yet")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Go to Assets" }));
    expect(navigate).toHaveBeenCalledWith("/assets");
    fireEvent.click(screen.getByRole("tab", { name: "Shared with me 0" }));
    expect(screen.getByText("Nothing has been shared with you yet.")).toBeTruthy();
  });

  it("offers Try again when the list fails", async () => {
    let fail = true;
    serveViews(http.get("/api/v1/portal/views", () => (fail ? HttpResponse.json({ detail: "boom" }, { status: 500 }) : undefined)));
    open("/views");
    expect(await screen.findByText("Views could not be loaded.")).toBeTruthy();
    fail = false;
    fireEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Sales work")).toBeTruthy();
  });

  it("creates a new view and opens it", async () => {
    const sent = serveViews();
    open("/views");
    fireEvent.click(await screen.findByRole("button", { name: "New view" }));
    fireEvent.click(screen.getByRole("button", { name: "Save view" }));
    expect(screen.getAllByText("A view needs a name.").length).toBeGreaterThan(0);
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Verified dashboards" } });
    fireEvent.change(screen.getByLabelText("Add a tag"), { target: { value: "finance" } });
    fireEvent.keyDown(screen.getByLabelText("Add a tag"), { key: "Enter" });
    fireEvent.click(screen.getByRole("radio", { name: "Published" }));
    fireEvent.click(screen.getByLabelText("Verified only"));
    fireEvent.click(screen.getByRole("radio", { name: "Board by tag" }));
    expect(screen.getByText("Only you can see this view until you share it.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Save view" }));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith("/views/view-new-1"));
    expect(sent.find((r) => r.method === "POST" && r.path === "/api/v1/portal/views")?.body).toEqual({
      name: "Verified dashboards",
      description: "",
      filters: { tags: ["finance"], status: "published", verified: true },
      sort: "updated_at:desc",
      layout: "board_tag",
    });
  });

  it("lays the list out as rows on a phone", async () => {
    window.innerWidth = 375;
    serveViews();
    open("/views");
    const item = await screen.findByText("Sales work");
    expect(item.closest("button")).toBeTruthy();
    expect(screen.queryByRole("table")).toBeNull();
  });
});

describe("A view", () => {
  it("shows its filters, the count I can open, and its assets on a board by status", async () => {
    serveViews();
    open("/views/view-001");
    expect(await screen.findByRole("heading", { name: "Sales work" })).toBeTruthy();
    expect(screen.getByText("Tag: sales")).toBeTruthy();
    expect(await screen.findByTestId("view-count")).toHaveTextContent(/assets? you can open\. Someone else opening this view may see a different number/);
    const board = await screen.findByTestId("view-board");
    for (const col of ["Draft", "Published", "Deprecated", "No status"]) expect(within(board).getByRole("region", { name: col })).toBeTruthy();
    expect(await screen.findByText(/Yours · shared with analyst persona, can view/)).toBeTruthy();
  });

  it("switches layout and saves it for an owner", async () => {
    const sent = serveViews();
    open("/views/view-001");
    await screen.findByTestId("view-board");
    fireEvent.click(screen.getByRole("radio", { name: "Table" }));
    expect(await screen.findByRole("columnheader", { name: "Owner" })).toBeTruthy();
    await waitFor(() => expect(sent.some((r) => r.method === "PATCH" && (r.body as { layout?: string }).layout === "table")).toBe(true));
    fireEvent.click(screen.getByRole("radio", { name: "Grid" }));
    fireEvent.click(screen.getByRole("radio", { name: "Board by tag" }));
    expect(await screen.findByRole("region", { name: "sales" })).toBeTruthy();
  });

  it("says when nothing this person can open matches", async () => {
    serveViews(
      http.get("/api/v1/portal/views/:id/run", () =>
        HttpResponse.json({ data: [], total: 0, limit: 100, offset: 0, groups: { statuses: [], tags: [] } }),
      ),
    );
    open("/views/view-102");
    expect(await screen.findByText("No assets you can open match this view")).toBeTruthy();
    expect(screen.getByText("Assets you cannot open are never listed or counted here.")).toBeTruthy();
  });

  it("gives one answer for a view that is gone, mistyped or not shared", async () => {
    serveViews();
    open("/views/nope");
    expect(await screen.findByText("View not found")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Back to Views" }));
    expect(navigate).toHaveBeenCalledWith("/views");
  });

  it("offers Try again when the view cannot be run", async () => {
    serveViews(http.get("/api/v1/portal/views/:id/run", () => HttpResponse.json({ detail: "no" }, { status: 403 })));
    open("/views/view-001");
    expect(await screen.findByText("This view could not be run.")).toBeTruthy();
  });

  it("names no collection the reader cannot open", async () => {
    serveViews(
      http.get("/api/v1/portal/views/view-001", () =>
        HttpResponse.json({
          id: "view-001", owner_email: "maria@example.com", name: "Pack", description: "", filters: { collection_id: "col-secret", status: "published" },
          sort: "updated_at:desc", layout: "grid", created_at: "", updated_at: "", permission: "viewer",
        }),
      ),
      http.get("/api/v1/portal/collections/col-secret", () => HttpResponse.json({ detail: "not found" }, { status: 404 })),
    );
    open("/views/view-001");
    expect(await screen.findByText("Collection: a collection you cannot open")).toBeTruthy();
    expect(screen.getByTestId("hidden-collection")).toHaveTextContent("This view filters on a collection you cannot open");
  });

  it("shows a viewer the filters read only and duplicates them as their own view", async () => {
    serveViews();
    open("/views/view-102");
    expect(await screen.findByText(/sam@example.com’s view · you can view/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Share" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Filters" }));
    expect(screen.getByTestId("view-filters-readonly")).toHaveTextContent("Text: quarterly");
    expect(screen.getAllByText("Only editors can change the filters.").length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole("button", { name: "Duplicate as my view" }));
    expect((screen.getByLabelText("Name") as HTMLInputElement).value).toBe("Quarterly pack (copy)");
    fireEvent.click(screen.getByRole("button", { name: "Save view" }));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith("/views/view-new-1"));
  });

  it("lets an editor change the filters and warns the change reaches everyone", async () => {
    const sent = serveViews();
    open("/views/view-101");
    fireEvent.click(await screen.findByRole("button", { name: "Edit filters" }));
    expect(screen.getByText("This view is shared. Your changes apply for everyone it is shared with.")).toBeTruthy();
    fireEvent.click(screen.getByRole("radio", { name: "Deprecated" }));
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    await waitFor(() => expect(sent.some((r) => r.method === "PATCH" && r.path === "/api/v1/portal/views/view-101")).toBe(true));
    const patch = sent.find((r) => r.method === "PATCH")!.body as { filters: unknown };
    expect(patch.filters).toEqual({ tags: ["data-quality"], status: "deprecated" });
  });

  it("keeps the filters and says why when a save is refused or fails", async () => {
    let status = 403;
    serveViews(http.patch("/api/v1/portal/views/:id", () => HttpResponse.json({ detail: "no" }, { status })));
    open("/views/view-101");
    fireEvent.click(await screen.findByRole("button", { name: "Edit filters" }));
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect(await screen.findByText(/Only editors can change this view's filters. Someone changed your access/)).toBeTruthy();
    status = 500;
    fireEvent.click(screen.getByRole("button", { name: "Save changes" }));
    expect(await screen.findByText("The view could not be saved. Your filters are kept here; try again.")).toBeTruthy();
  });

  it("renames a view from the More menu", async () => {
    const sent = serveViews();
    open("/views/view-002");
    await screen.findByRole("heading", { name: "My drafts" });
    fireEvent.pointerDown(screen.getByRole("button", { name: "More" }), { button: 0, ctrlKey: false });
    fireEvent.click(await screen.findByRole("menuitem", { name: "Rename" }));
    const name = screen.getByLabelText("Name");
    fireEvent.change(name, { target: { value: "" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("A view needs a name.")).toBeTruthy();
    fireEvent.change(name, { target: { value: "Drafts to finish" } });
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(sent.some((r) => r.method === "PATCH" && (r.body as { name?: string }).name === "Drafts to finish")).toBe(true));
  });

  it("deletes a shared view after saying who loses it", async () => {
    const sent = serveViews();
    open("/views/view-003");
    await screen.findByRole("heading", { name: "Reports by tag" });
    fireEvent.pointerDown(screen.getByRole("button", { name: "More" }), { button: 0, ctrlKey: false });
    fireEvent.click(await screen.findByRole("menuitem", { name: "Delete view" }));
    expect(await screen.findByText("It disappears for everyone signed in and 1 person. No asset changes.")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Delete view" }));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith("/views"));
    expect(sent.some((r) => r.method === "DELETE" && r.path === "/api/v1/portal/views/view-003")).toBe(true);
  });

  it("puts layout, filters and share in the More menu on a phone", async () => {
    window.innerWidth = 375;
    serveViews();
    open("/views/view-001");
    await screen.findByRole("heading", { name: "Sales work" });
    expect(screen.queryByRole("radiogroup", { name: "Layout" })).toBeNull();
    fireEvent.pointerDown(screen.getByRole("button", { name: "More" }), { button: 0, ctrlKey: false });
    expect(await screen.findByRole("menuitem", { name: /Layout: Board by status ✓/ })).toBeTruthy();
    expect(screen.getByRole("menuitem", { name: "Share" })).toBeTruthy();
    fireEvent.click(screen.getByRole("menuitem", { name: /Layout: Table/ }));
    expect(await screen.findByRole("columnheader", { name: "Owner" })).toBeTruthy();
  });

  it("lays a board out as sections that open and close on a phone", async () => {
    window.innerWidth = 375;
    serveViews();
    open("/views/view-001");
    const board = await screen.findByTestId("view-board");
    const draft = within(board).getByRole("button", { name: /Draft/ });
    expect(draft.getAttribute("aria-expanded")).toBe("true");
    const published = within(board).getByRole("button", { name: /Published/ });
    fireEvent.click(published);
    expect(published.getAttribute("aria-expanded")).toBe("true");
  });
});

describe("Sharing a view", () => {
  it("says what sharing does and shares with a persona as an editor", async () => {
    const sent = serveViews();
    open("/views/view-002");
    fireEvent.click(await screen.findByRole("button", { name: "Share" }));
    expect(screen.getByTestId("view-share-notice")).toHaveTextContent("It gives no access to any asset.");
    fireEvent.change(screen.getByPlaceholderText("Name, email or persona"), { target: { value: "anal" } });
    fireEvent.mouseDown(await screen.findByRole("option", { name: /Data Analyst/ }));
    fireEvent.change(screen.getByLabelText("Permission"), { target: { value: "editor" } });
    fireEvent.click(screen.getByRole("button", { name: "Share" }));
    await waitFor(() =>
      expect(sent.find((r) => r.method === "POST" && r.path.endsWith("/shares"))?.body).toEqual({ shared_with_persona: "analyst", permission: "editor" }),
    );
    expect(await within(screen.getByTestId("view-share-list")).findByText("analyst persona")).toBeTruthy();
  });

  it("does not offer an external persona", async () => {
    serveViews();
    open("/views/view-002");
    fireEvent.click(await screen.findByRole("button", { name: "Share" }));
    fireEvent.change(screen.getByPlaceholderText("Name, email or persona"), { target: { value: "client" } });
    await new Promise((r) => setTimeout(r, 250));
    expect(screen.queryByRole("option", { name: /Client A/ })).toBeNull();
  });

  it("turns everyone signed in on and off, changes a permission, and revokes a share", async () => {
    const sent = serveViews();
    open("/views/view-003");
    fireEvent.click(await screen.findByRole("button", { name: "Share" }));
    const general = await screen.findByLabelText("General access");
    await waitFor(() => expect((general as HTMLSelectElement).value).toBe("everyone"));
    fireEvent.change(general, { target: { value: "restricted" } });
    await waitFor(() => expect(sent.some((r) => r.method === "DELETE" && r.path.endsWith("/shares/vsh-3"))).toBe(true));
    await waitFor(() => expect((screen.getByLabelText("General access") as HTMLSelectElement).value).toBe("restricted"));
    fireEvent.change(screen.getByLabelText("General access"), { target: { value: "everyone" } });
    await waitFor(() => expect(sent.some((r) => r.method === "POST" && (r.body as { everyone?: boolean }).everyone === true)).toBe(true));
    fireEvent.change(screen.getByLabelText("Permission for bob@example.com"), { target: { value: "viewer" } });
    await waitFor(() =>
      expect(sent.some((r) => r.method === "POST" && (r.body as { shared_with_email?: string }).shared_with_email === "bob@example.com")).toBe(true),
    );
    fireEvent.click(screen.getByRole("button", { name: "Remove bob@example.com" }));
    await waitFor(() => expect(sent.some((r) => r.method === "DELETE" && r.path.endsWith("/shares/vsh-2"))).toBe(true));
    fireEvent.click(screen.getByRole("button", { name: "Done" }));
  });

  it("says when a share fails", async () => {
    serveViews(http.post("/api/v1/portal/views/:id/shares", () => HttpResponse.json({ detail: "no" }, { status: 500 })));
    open("/views/view-002");
    fireEvent.click(await screen.findByRole("button", { name: "Share" }));
    fireEvent.change(screen.getByLabelText("General access"), { target: { value: "everyone" } });
    expect(await screen.findByText("This could not be shared. Try again.")).toBeTruthy();
  });
});

describe("Save as view", () => {
  const filters = {
    scope: "all" as const,
    search: "",
    contentType: "",
    tag: "finance",
    owners: [],
    status: "deprecated",
    verified: false,
    sort: { key: "name", dir: "asc" },
  };

  it("shows nothing until a filter is set", () => {
    serveViews();
    const { container } = renderViews(<SaveAsView filters={{ ...filters, tag: "", status: "" }} onNavigate={navigate} />);
    expect(container.textContent).toBe("");
  });

  it("saves the Assets page's filters as a view and opens it", async () => {
    const sent = serveViews();
    renderViews(<SaveAsView filters={filters} onNavigate={navigate} />);
    fireEvent.click(screen.getByRole("button", { name: "Save as view" }));
    expect(screen.getByRole("radio", { name: "Deprecated" }).getAttribute("aria-checked")).toBe("true");
    fireEvent.change(screen.getByLabelText("Name"), { target: { value: "Deprecated finance reports" } });
    fireEvent.click(screen.getByRole("button", { name: "Save view" }));
    await waitFor(() => expect(navigate).toHaveBeenCalledWith("/views/view-new-1"));
    expect(sent.find((r) => r.method === "POST")?.body).toMatchObject({
      name: "Deprecated finance reports",
      filters: { tags: ["finance"], status: "deprecated" },
      sort: "name:asc",
    });
  });
});
