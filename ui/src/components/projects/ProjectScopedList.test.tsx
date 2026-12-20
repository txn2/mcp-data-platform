import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { renderWithQuery, signIn } from "@/test/applicationHarness";
import { serveAttributes } from "@/test/attributeHarness";
import { ListFilters, useProjectListing } from "./ProjectListing";
import { ProjectScopedList } from "./ProjectScopedList";

// A list filtered to a project, by attributes, or by both (#2990, #3157).

const wide = window.innerWidth;
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  window.history.replaceState(null, "", "/");
  Object.defineProperty(window, "innerWidth", { configurable: true, value: wide });
});

const onNavigate = vi.fn();

function Sites() {
  const listing = useProjectListing("site", []);
  return (
    <>
      <ListFilters kind="site" listing={listing} />
      {listing.scoped && <ProjectScopedList kind="site" listing={listing} noun="sites" onNavigate={onNavigate} />}
    </>
  );
}

function Resources() {
  const listing = useProjectListing("resource", []);
  return <ProjectScopedList kind="resource" also="resource_folder" listing={listing} noun="resources" onNavigate={onNavigate} />;
}

const at = (search: string, ui = <Sites />) => {
  window.history.replaceState(null, "", `/portal/sites${search}`);
  const sent = serveAttributes();
  signIn("admin@example.com", false);
  renderWithQuery(ui);
  return sent;
};

describe("ProjectScopedList", () => {
  it("lists what holds a value, with its columns, and opens the item, the value and the project", async () => {
    at("?attr=client-deliverable.billing-code:is:ACME-2041");
    const row = (await screen.findByRole("button", { name: "northwind-www" })).closest("tr")!;
    expect(screen.getByRole("columnheader", { name: "Billing code" })).toBeInTheDocument();
    fireEvent.click(await within(row).findByRole("button", { name: "ACME-2041" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/attributes/client-deliverable/billing-code/ACME-2041");
    fireEvent.click(within(row).getByRole("button", { name: "northwind-www" }));
    expect(onNavigate).toHaveBeenLastCalledWith("/sites/northwind-www");
    expect(screen.getByText("Billing code is ACME-2041")).toBeInTheDocument();
  });

  it("says which project a value is held through", async () => {
    at("?attr=client-project.service-level:is:standard");
    const row = (await screen.findByRole("button", { name: "northwind-www" })).closest("tr")!;
    expect(await within(row).findByText("Through Northwind website")).toBeInTheDocument();
  });

  it("keeps only what is in the project when both are chosen", async () => {
    at("?project=prj_report&attr=client-deliverable.billing-code:is:ACME-2041");
    expect(await screen.findByText("No site matches these filters.")).toBeInTheDocument();
    cleanup();
    at("?project=prj_web&attr=client-deliverable.billing-code:is:ACME-2041");
    expect(await screen.findByRole("button", { name: "northwind-www" })).toBeInTheDocument();
    expect(screen.getByText(/1 sites linked to/)).toBeInTheDocument();
  });

  it("keeps only what is in no project", async () => {
    at("?project=none&attr=client-deliverable.billing-code:is:ACME-2041");
    expect(await screen.findByRole("button", { name: "marketing" })).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "northwind-www" })).toBeNull();
  });

  it("clears the filters from a list they leave empty", async () => {
    at("?attr=client-deliverable.billing-code:is:NOTHING");
    fireEvent.click(await screen.findByRole("button", { name: "Clear filters" }));
    expect(window.location.search).toBe("");
  });

  it("shows why a filter is refused in place of the list", async () => {
    at("?attr=client-deliverable.gone:set");
    expect(await screen.findByText("This filter can't be used")).toBeInTheDocument();
    expect(screen.getByText('"client-deliverable.gone" is not an attribute you can filter by')).toBeInTheDocument();
    expect(screen.queryByRole("table")).toBeNull();
  });

  it("lists folders beside files, and says which is one", async () => {
    at("?attr=client-deliverable.billing-code:is:ACME-2041", <Resources />);
    const row = (await screen.findByText("documentation")).closest("tr")!;
    expect(row).toHaveTextContent("Folder");
  });

  it("is cards on a phone, each value beside its label", async () => {
    Object.defineProperty(window, "innerWidth", { configurable: true, value: 390 });
    at("?attr=client-deliverable.billing-code:is:ACME-2041");
    const card = (await screen.findByRole("button", { name: "northwind-www" })).closest("li")!;
    expect(screen.queryByRole("table")).toBeNull();
    expect(await within(card).findByText("Billing code")).toBeInTheDocument();
    expect(within(card).getByText("Delivered on")).toBeInTheDocument();
  });
});
