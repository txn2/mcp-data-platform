import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { choose, openPage, signIn } from "../testLibrary";
import { ViewPage } from "./ViewPage";
import { ViewsPage } from "./ViewsPage";
import { saysFilters, whoHas } from "./viewWords";

beforeEach(() => signIn(true));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("Views", () => {
  it("lists the views, and opens one under its own address", async () => {
    openPage("/views", (at) => <ViewsPage {...at} />);
    const links = await screen.findAllByRole("link");
    expect(links.some((l) => /\/views\/view-/.test(l.getAttribute("href") ?? ""))).toBe(true);
  });

  it("needs a name before a view is saved", async () => {
    const sent = openPage("/views", (at) => <ViewsPage {...at} />);
    fireEvent.click(await screen.findByRole("button", { name: "New view" }));
    await screen.findByRole("textbox", { name: /^Name/ });
    const [save] = screen.getAllByRole("button", { name: /^(Save|Create)/ });
    fireEvent.click(save!);
    await waitFor(() => expect(sent.filter((r) => r.method === "POST" && r.path === "/api/v1/portal/views")).toEqual([]));
    expect(screen.getByRole("textbox", { name: /^Name/ })).toBeTruthy();
  });

  it("asks before a view goes to Trash, and says that its assets stay", async () => {
    openPage("/views", (at) => <ViewsPage {...at} />);
    await choose(/^Actions for /, /Trash|Delete/);
    expect((await screen.findByRole("dialog")).textContent).toMatch(/asset/);
  });

  it("asks the server for the assets that match the view", async () => {
    const sent = openPage("/views/view-001", (at) => <ViewPage id="view-001" {...at} />);
    await screen.findByRole("heading", { level: 1 });
    await waitFor(() => expect(sent.some((r) => r.path.startsWith("/api/v1/portal/assets/list?"))).toBe(true));
  });
});

describe("What a view says", () => {
  it("tells who has it", () => {
    expect(whoHas({ mine: true, permission: "owner" } as never)).toBe("Only you");
    expect(whoHas({ mine: true, permission: "owner", shared_with: { people: 2, personas: 1, everyone: false } } as never)).toBe("2 people and 1 persona");
    expect(whoHas({ mine: false, permission: "viewer" } as never)).toBe("You can view");
  });

  it("does not name a collection that the reader cannot open", () => {
    const say = (names: Record<string, string>) => saysFilters({ collection: ["c1"] }, { names } as never).map((f) => f.text);
    expect(say({})).toEqual(["In a collection you cannot open"]);
    expect(say({ c1: "Store photos" })[0]).toContain("Store photos");
  });
});
