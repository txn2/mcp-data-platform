import { fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it } from "vitest";

import { at, endProjects, press, serveProjects } from "@/test/projects";
import { renderAt } from "@/test/serve";
import { ValuePage } from "./ValuePage";

afterEach(endProjects);

const show = (address: string) => renderAt(address, ({ currentPath, onNavigate }) => <ValuePage route={currentPath.split(/[?#]/)[0]!} location={currentPath} onNavigate={onNavigate} />);
const CODE = "/attributes/client-project/billing-code/ACME-2042";

describe("everything with one value of an attribute", () => {
  it("names the attribute and the value, and lists what has it", async () => {
    serveProjects();
    show(CODE);
    expect(await screen.findByRole("heading", { level: 1 })).toHaveTextContent("ACME-2042");
    expect((await screen.findAllByRole("link", { name: /^Northwind website/ }))[0]).toBeInTheDocument();
  });

  it("finds by name, and gives everything back", async () => {
    serveProjects();
    show(`${CODE}?q=zebra`);
    expect(await screen.findByRole("heading", { level: 1 })).toHaveTextContent("ACME-2042");
    await waitFor(() => expect(screen.queryByRole("link", { name: /^Northwind website/ })).toBeNull());
    fireEvent.change(screen.getByRole("searchbox"), { target: { value: "" } });
    expect((await screen.findAllByRole("link", { name: /^Northwind website/ }))[0]).toBeInTheDocument();
    expect(at()).toBe(CODE);
  });

  it("says that it was not loaded, and tries again", async () => {
    let up = false;
    const down = () => (up ? undefined : HttpResponse.json({ detail: "it is busy" }, { status: 503 }));
    serveProjects(http.get("*/attribute-work*", down));
    show(CODE);
    const again = await screen.findAllByRole("button", { name: "Try again" });
    expect(again.length).toBeGreaterThan(0);
    up = true;
    await press("Try again");
    expect((await screen.findAllByRole("link", { name: /^Northwind website/ }))[0]).toBeInTheDocument();
  });
});
