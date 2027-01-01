import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";

import { dates } from "@/mocks/data/planStore";
import { act, button, endProjects, press, said, serveProjects, showProjects, type, undo } from "@/test/projects";

// The dates of a project, in its Details (#3592).

afterEach(endProjects);

const DETAILS = "/projects/prj_web/details";
const day = (label: string, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const held = () => (dates.get("prj_web") ?? []).map((d) => [d.name, d.first, d.last]);

describe("the dates of a project", () => {
  it("adds a range, changes it to a day, deletes it and puts it back", async () => {
    const sent = serveProjects();
    showProjects(DETAILS);
    await press("New date");
    await type("Name", "Supplier closed");
    fireEvent.click(screen.getByRole("radio", { name: "Several days" }));
    day("First day", "2027-02-20");
    day("Last day", "2027-02-10");
    await act("Add date");
    expect(await screen.findByText(/The last day is before the first day/)).toBeInTheDocument();
    expect(held()).toEqual([]);
    day("Last day", "2027-02-25");
    await act("Add date");
    await waitFor(() => expect(held()).toEqual([["Supplier closed", "2027-02-20", "2027-02-25"]]));

    await press("Change Supplier closed");
    fireEvent.click(await screen.findByRole("radio", { name: "One day" }));
    await act("Save");
    await waitFor(() => expect(held()).toEqual([["Supplier closed", "2027-02-20", undefined]]));
    expect(sent.find((r) => r.method === "PATCH")?.body).toEqual({ name: "Supplier closed", first: "2027-02-20", last: "", note: "", link: "", base_version: 1 });

    await press("Change Supplier closed");
    await act("Delete");
    await waitFor(() => expect(held()).toEqual([]));
    expect(said()).toContain("deleted");
    undo();
    await waitFor(() => expect(held()).toHaveLength(1));
  });

  it("says which project a date is of, and changes only the project's own", async () => {
    dates.set("prj_web", [{ id: "dat_1", name: "Yearly audit", first: "2027-05-01", project: "prj_other", project_name: "Store openings", version: 1 }, { id: "dat_2", name: "Opening day", first: "2027-03-01", project: "prj_web", project_name: "Northwind website", version: 1 }]);
    serveProjects();
    showProjects(DETAILS);
    const above = (await screen.findByText("Yearly audit")).closest("li")!;
    expect(within(above).getByRole("link", { name: "Store openings" })).toBeInTheDocument();
    expect(within(above).queryByRole("button")).toBeNull();
    expect(await button("Change Opening day")).toBeInTheDocument();
  });

  it("keeps what was typed when somebody else changed the date meanwhile", async () => {
    dates.set("prj_web", [{ id: "dat_2", name: "Opening day", first: "2027-03-01", project: "prj_web", project_name: "Northwind website", version: 1 }]);
    const sent = serveProjects();
    showProjects(DETAILS);
    await press("Change Opening day");
    expect(within(screen.getByRole("dialog")).queryByRole("alert")).toBeNull();
    await type("Name", "The opening");
    dates.set("prj_web", [{ ...dates.get("prj_web")![0]!, name: "Store opening", first: "2027-03-08", version: 2 }]);
    await act("Save");
    expect(await screen.findByText(/sam@example.com changed this date while you were editing/)).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("The opening");
    await waitFor(() => expect(screen.getByLabelText("Date")).toHaveValue("2027-03-08"));
    expect(screen.getByText(/Save again to overwrite their change/)).toBeInTheDocument();
    expect(held()).toEqual([["Store opening", "2027-03-08", undefined]]);

    await act("Save");
    await waitFor(() => expect(held()).toEqual([["The opening", "2027-03-08", undefined]]));
    expect(sent.filter((r) => r.method === "PATCH").map((r) => (r.body as { base_version: number }).base_version)).toEqual([1, 2]);
  });

  it("opens the newer version after a save was refused and the form was closed", async () => {
    dates.set("prj_web", [{ id: "dat_2", name: "Opening day", first: "2027-03-01", project: "prj_web", project_name: "Northwind website", version: 1 }]);
    serveProjects();
    showProjects(DETAILS);
    await press("Change Opening day");
    await type("Note", "Doors at nine.");
    dates.set("prj_web", [{ ...dates.get("prj_web")![0]!, name: "Store opening", version: 2 }]);
    await act("Save");
    await screen.findByText(/changed this date while you were editing/);
    await act("Cancel");
    await press("Change Store opening");
    await type("Note", "Doors at ten.");
    await act("Save");
    await waitFor(() => expect(dates.get("prj_web")![0]).toMatchObject({ name: "Store opening", note: "Doors at ten.", version: 3 }));
  });

  it("shows any other refusal with its reason", async () => {
    dates.set("prj_web", [{ id: "dat_2", name: "Opening day", first: "2027-03-01", project: "prj_web", project_name: "Northwind website", version: 1 }]);
    serveProjects(http.patch("*/projects/prj_web/dates/dat_2", () => HttpResponse.json({ status: 404, title: "Not Found", detail: "This date was deleted." }, { status: 404 })));
    showProjects(DETAILS);
    await press("Change Opening day");
    await type("Name", "The opening");
    await act("Save");
    expect(await screen.findByText("This date was deleted.")).toBeInTheDocument();
    expect(screen.getByRole("textbox", { name: "Name" })).toHaveValue("The opening");
  });
});
