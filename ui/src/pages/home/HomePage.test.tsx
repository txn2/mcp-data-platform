import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler } from "msw";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { homeHandlers } from "@/mocks/handlers/home";
import { hasUnsavedChanges } from "@/lib/navigationGuard";
import { hushToast, useToastState } from "@/lib/toast";
import type { PortalAccess } from "@/lib/portalAccess";
import { useAuthStore } from "@/stores/auth";
import { Toasts } from "@/components/ui/toast";
import { renderAt, serve, type SentRequest } from "@/test/serve";
import { HomePage } from "./HomePage";
import type { Placed, Settings, Widget } from "./widgets/contract";

// The page itself: the arrangement, editing, the settings and Add widget. What
// each widget reads and shows has its own tests, so here every widget holds
// as many items as `holds` says and draws the settings it was given.
const { holds, reads } = vi.hoisted(() => ({ holds: {} as Record<string, number | "fails" | "loads">, reads: [] as string[] }));
vi.mock("./widgets/registry", async () => {
  const { WIDGETS } = await vi.importActual<typeof import("./widgets/contract")>("./widgets/contract");
  const fake = (kind: string): Widget<number> => ({
    useRead: (_: Settings, on: boolean) => {
      if (on) reads.push(kind);
      const has = holds[kind] ?? 3;
      return { data: typeof has === "number" && on ? has : undefined, isError: has === "fails", refetch: vi.fn() };
    },
    count: (n) => n,
    none: `No ${kind} yet.`,
    Show: ({ data, settings }) => <p>{kind} holds {data}, shows {String(settings.n ?? "days")}{settings.show ? ` of ${String(settings.show)}` : ""}</p>,
  });
  return { REGISTRY: Object.fromEntries(WIDGETS.map((w) => [w.kind, fake(w.kind)])) };
});

const API = "/api/v1/portal";
const PROJECTS = http.get(`${API}/projects`, () => HttpResponse.json({ projects: [{ id: "prj_1", name: "Harbor Street", status: "active", role: "lead" }] }));

function signIn(portal: PortalAccess = {}) {
  useAuthStore.setState({ user: { user_id: "sarah", email: "sarah.chen@example.com", roles: [], is_admin: false, portal }, authMethod: "cookie", apiKey: "" });
}

beforeEach(() => {
  signIn();
  for (const kind of Object.keys(holds)) delete holds[kind];
  reads.length = 0;
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(() => {
  hushToast();
  vi.unstubAllGlobals();
});

async function open(...first: HttpHandler[]): Promise<SentRequest[]> {
  const sent = serve(...first, PROJECTS, ...homeHandlers);
  renderAt("/", (at) => <><HomePage onNavigate={at.onNavigate} /><Toasts /></>);
  await screen.findByRole("heading", { level: 1, name: "Home" });
  await waitFor(() => expect(document.querySelector("section, [data-slot=say]")).toBeTruthy());
  return sent;
}
const store = (widgets: Placed[] | null, version = 7) => localStorage.setItem("mock-home", JSON.stringify({ version, widgets, last: version }));
const stored = () => (JSON.parse(localStorage.getItem("mock-home") ?? "null") as { version: number; widgets: Placed[] | null } | null)?.widgets;
const titles = () => screen.queryAllByRole("region").filter((r) => r.tagName === "SECTION").map((r) => within(r).getByRole("heading", { level: 2 }).textContent);
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole("button", { name }));
const writes = (sent: SentRequest[]) => sent.filter((r) => r.method !== "GET");
const settings = (name: string) => {
  press(`Settings of ${name}`);
  return screen.getByRole("dialog", { name: `Settings of ${name}` });
};
const MEMBER = ["Waiting for you", "Calendar", "My work", "Recently opened", "Projects", "Shared with you", "Favorites", "Drafts", "Sites shared with you"];

describe("what stands on Home", () => {
  it("is the default for a person who changed nothing", async () => {
    await open();
    await waitFor(() => expect(titles()).toEqual(MEMBER));
  });

  it("is another default for a person from outside", async () => {
    signIn({ external: true, assets: "shared", resources: "none", knowledge: "none", prompts: false, automations: false, sites: false });
    const sent = await open();
    await waitFor(() => expect(titles()).toEqual(["Shared with you", "Sites shared with you", "Recently opened", "Favorites"]));
    expect(sent.map((r) => r.path)).not.toContain(`${API}/projects?status=any`);
  });

  it("leaves out what is empty and hidden, and shows it once it has something", async () => {
    holds.drafts = 0;
    holds.shared = 0;
    holds.work = 0;
    await open();
    await waitFor(() => expect(titles()).toEqual(MEMBER.filter((t) => t !== "Drafts" && t !== "Shared with you")));
    expect(screen.getByText("No work yet.")).toBeVisible();
    expect(reads).toContain("drafts");
  });

  it("does not show a widget whose section the person lost, and keeps its place", async () => {
    store([{ kind: "automations", column: 0, width: 4 }, { kind: "work", column: 4, width: 2 }]);
    signIn({ automations: false });
    await open();
    await waitFor(() => expect(titles()).toEqual(["My work"]));
    const panel = settings("My work");
    fireEvent.click(within(panel).getByRole("button", { name: "10" }));
    await waitFor(() => expect(stored()).toEqual([{ kind: "automations", column: 0, width: 4 }, { kind: "work", column: 4, width: 2, settings: { n: 10 } }]));
  });

  it("does not name a project that the person can no longer open", async () => {
    store([{ kind: "work", column: 0, width: 4, settings: { project: "prj_gone" } }, { kind: "work", column: 0, width: 4, settings: { project: "prj_1" } }]);
    await open();
    expect(await screen.findByText(/^This project is no longer available/)).toBeVisible();
    expect(await screen.findByText("· Harbor Street")).toBeVisible();
    expect(document.body.textContent).not.toContain("prj_gone");
  });

  it("welcomes a person who has nothing anywhere, and nobody else", async () => {
    for (const t of ["waiting", "calendar", "work", "recent", "projects", "shared", "favorites", "drafts", "shared_sites"]) holds[t] = 0;
    await open();
    expect(await screen.findByText("Welcome")).toBeVisible();
    press("Edit");
    expect(titles()).toEqual(MEMBER);
  });

  it("leaves the others when one could not be read", async () => {
    holds.projects = "fails";
    await open();
    const failed = await screen.findByRole("region", { name: "Projects" });
    expect(within(failed).getByRole("button", { name: "Try again" })).toBeVisible();
    expect(titles()).toHaveLength(9);
  });

  it("is the default, and cannot be changed, while the arrangement cannot be read", async () => {
    await open(http.get(`${API}/me/home`, () => new HttpResponse(null, { status: 500 })));
    expect(await screen.findByText("Your arrangement of Home could not be loaded")).toBeVisible();
    expect(titles()).toEqual(MEMBER);
    expect(screen.queryByRole("button", { name: "Edit" })).toBeNull();
    expect(screen.queryByRole("button", { name: /^Settings of/ })).toBeNull();
  });
});

describe("the settings of a widget", () => {
  it("change what it shows at once, are saved, and go when they are the default again", async () => {
    const sent = await open();
    const panel = settings("Projects");
    expect(panel.contains(document.activeElement)).toBe(true);
    fireEvent.click(within(panel).getByRole("button", { name: "8" }));
    expect(await screen.findByText("projects holds 3, shows 8 of mine")).toBeVisible();
    await waitFor(() => expect(stored()?.find((w) => w.kind === "projects")?.settings).toEqual({ n: 8 }));
    fireEvent.click(within(panel).getByRole("button", { name: "5" }));
    await waitFor(() => expect(stored()).toBeNull());
    expect(writes(sent).map((r) => r.method)).toEqual(["PUT", "DELETE"]);
    fireEvent.keyDown(panel, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(screen.getByRole("button", { name: "Settings of Projects" })).toHaveFocus();
  });

  it("close on Escape while the hint of a button used before is still fading, which takes the key first", async () => {
    await open();
    const panel = settings("Projects");
    const hint = (e: KeyboardEvent) => e.preventDefault();
    document.addEventListener("keydown", hint, { capture: true });
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    document.removeEventListener("keydown", hint, { capture: true });
    expect(panel).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Settings of Projects" })).toHaveFocus();
  });

  it("sends each change over the version the one before it made", async () => {
    const sent = await open();
    const panel = settings("Projects");
    for (const n of ["8", "10", "15"]) fireEvent.click(within(panel).getByRole("button", { name: n }));
    await waitFor(() => expect(stored()?.find((w) => w.kind === "projects")?.settings).toEqual({ n: 15 }));
    expect(useToastState.getState().shown).toBeNull();
    expect(writes(sent).length).toBeLessThanOrEqual(3);
  });

  it("keep at least one kind", async () => {
    store([{ kind: "shared", column: 0, width: 4, settings: { kinds: ["asset"] } }]);
    const sent = await open();
    const panel = settings("Shared with you");
    fireEvent.click(within(panel).getByRole("checkbox", { name: "Assets" }));
    expect(within(panel).getByRole("checkbox", { name: "Assets" })).toBeChecked();
    expect(screen.getByText("At least one kind stays selected.")).toBeVisible();
    expect(writes(sent)).toEqual([]);
  });

  it("are reset with Undo, and the reset is off while nothing was changed", async () => {
    store([{ kind: "projects", column: 0, width: 6, settings: { show: "lead" } }]);
    await open();
    expect(screen.getByText("· You lead")).toBeVisible();
    const panel = settings("Projects");
    fireEvent.click(within(panel).getByRole("button", { name: "Reset this widget" }));
    await waitFor(() => expect(stored()).toEqual([{ kind: "projects", column: 0, width: 2 }]));
    expect(within(panel).getByRole("button", { name: /^Reset this widget/ })).toHaveAttribute("aria-disabled", "true");
    expect(within(panel).getByText("Has its default settings")).toBeVisible();
    press("Undo");
    await waitFor(() => expect(stored()).toEqual([{ kind: "projects", column: 0, width: 6, settings: { show: "lead" } }]));
  });

  it("remove a widget, with Undo", async () => {
    await open();
    fireEvent.click(within(settings("My work")).getByRole("button", { name: "Remove from Home" }));
    await waitFor(() => expect(stored()).toHaveLength(8));
    expect(titles()).not.toContain("My work");
    press("Undo");
    await waitFor(() => expect(stored()).toBeNull());
    expect(titles()).toEqual(MEMBER);
  });

  it("say that another window was first, and show its Home", async () => {
    store([{ kind: "projects", column: 0, width: 2 }]);
    await open();
    store([{ kind: "work", column: 0, width: 2 }], 9);
    fireEvent.click(within(settings("Projects")).getByRole("button", { name: "8" }));
    expect(await screen.findByText("Home was changed in another window. This is how it is now.")).toBeVisible();
    await waitFor(() => expect(titles()).toEqual(["My work"]));
    expect(stored()).toEqual([{ kind: "work", column: 0, width: 2 }]);
  });
});

describe("editing", () => {
  const edit = async (...first: HttpHandler[]) => {
    const sent = await open(...first);
    await waitFor(() => expect(titles().length).toBeGreaterThan(0));
    press("Edit");
    expect(screen.getByRole("heading", { level: 1, name: "Edit Home" })).toHaveFocus();
    return sent;
  };
  const grip = (name: string) => screen.getByRole("button", { name: `Move ${name}` });

  it("keeps nothing until Done, and then everything in one request", async () => {
    const sent = await edit();
    fireEvent.keyDown(grip("My work"), { key: "ArrowLeft" });
    fireEvent.click(within(settings("Projects")).getByRole("button", { name: "Full" }));
    expect(hasUnsavedChanges()).toBe(true);
    expect(writes(sent)).toEqual([]);
    press("Done");
    await screen.findByRole("heading", { level: 1, name: "Home" });
    expect(writes(sent)).toHaveLength(1);
    expect(stored()).toHaveLength(9);
    expect(stored()?.find((w) => w.kind === "work")?.column).toBe(3);
    expect(stored()?.find((w) => w.kind === "projects")).toEqual({ kind: "projects", column: 0, width: 6 });
    expect(hasUnsavedChanges()).toBe(false);
    await waitFor(() => expect(screen.getByRole("button", { name: "Edit" })).toHaveFocus());
    press("Undo");
    await waitFor(() => expect(stored()).toBeNull());
  });

  it("goes back a step at a time, a reset included", async () => {
    const own: Placed[] = [{ kind: "projects", column: 1, width: 3, settings: { sort: "late" } }];
    store(own);
    const sent = await edit();
    press("Reset to default");
    expect(titles()).toEqual(MEMBER);
    expect(screen.getByRole("button", { name: "Reset to default" })).toHaveAttribute("aria-disabled", "true");
    fireEvent.click(within(screen.getByRole("heading", { level: 1 }).parentElement!).getByRole("button", { name: "Undo" }));
    expect(titles()).toEqual(["Projects"]);
    press("Done");
    await screen.findByRole("heading", { level: 1, name: "Home" });
    expect(writes(sent)).toEqual([]);
    expect(stored()).toEqual(own);
  });

  it("leaves nothing stored after a reset that is kept", async () => {
    store([{ kind: "projects", column: 1, width: 3 }]);
    await edit();
    press("Reset to default");
    press("Done");
    await waitFor(() => expect(stored()).toBeNull());
  });

  it("can be cancelled, and taken up again", async () => {
    const sent = await edit();
    fireEvent.click(within(settings("Drafts")).getByRole("button", { name: "Remove from Home" }));
    press("Cancel");
    expect(titles()).toEqual(MEMBER);
    press("Undo");
    expect(titles()).toEqual(MEMBER.filter((t) => t !== "Drafts"));
    expect(writes(sent)).toEqual([]);
  });

  it("stays open with every change when saving fails, and says why", async () => {
    await edit(http.put(`${API}/me/home`, () => HttpResponse.json({ detail: "x" }, { status: 503 })));
    fireEvent.click(within(settings("Drafts")).getByRole("button", { name: "Remove from Home" }));
    press("Done");
    expect(await screen.findByRole("alert")).toHaveTextContent("Home could not be saved. Try again in a moment. Your changes are still here.");
    expect(titles()).not.toContain("Drafts");
    expect(screen.getByRole("heading", { level: 1, name: "Edit Home" })).toBeVisible();
  });

  it("does not overwrite another window, and offers the changes again", async () => {
    store([{ kind: "projects", column: 0, width: 2 }]);
    await edit();
    fireEvent.click(within(settings("Projects")).getByRole("button", { name: "Full" }));
    store([{ kind: "work", column: 0, width: 2 }], 9);
    press("Done");
    await waitFor(() => expect(titles()).toEqual(["My work"]));
    expect(stored()).toEqual([{ kind: "work", column: 0, width: 2 }]);
    press("Edit your version");
    expect(titles()).toEqual(["Projects"]);
    press("Done");
    await waitFor(() => expect(stored()).toEqual([{ kind: "projects", column: 0, width: 6 }]));
  });

  it("says so with every widget removed", async () => {
    store([{ kind: "projects", column: 0, width: 2 }]);
    await edit();
    fireEvent.click(within(settings("Projects")).getByRole("button", { name: "Remove from Home" }));
    expect(screen.getByText("Your Home has no widgets")).toBeVisible();
    expect(screen.getAllByRole("button", { name: "Add widget" })).toHaveLength(2);
  });

  it("shows a widget that is hidden while empty, and says that it is", async () => {
    holds.drafts = 0;
    await edit();
    expect(screen.getByRole("region", { name: "Drafts" })).toHaveTextContent("Not shown on Home while it is empty");
  });

  it("moves with Move up and Move down, and says where it is", async () => {
    await edit();
    const panel = settings("Calendar");
    fireEvent.click(within(panel).getByRole("button", { name: "Move up" }));
    expect(titles().slice(0, 2)).toEqual(["Calendar", "Waiting for you"]);
    expect(within(panel).getByRole("button", { name: "Move up" })).toHaveAttribute("aria-disabled", "true");
    expect(await screen.findByText("Calendar is number 1 of 9")).toBeInTheDocument();
  });
});

describe("Add widget", () => {
  const add = async () => {
    await open();
    await waitFor(() => expect(titles().length).toBeGreaterThan(0));
    press("Edit");
    reads.length = 0;
    press("Add widget");
    return screen.findByRole("dialog", { name: "Add widget" });
  };

  it("offers every widget, reads only the one in the preview, and adds the same one twice", async () => {
    store([{ kind: "projects", column: 0, width: 2 }]);
    const window = await add();
    expect(within(window).getAllByRole("button", { name: /^Add / })).toHaveLength(16);
    expect(new Set(reads)).toEqual(new Set(["projects", "waiting"]));
    fireEvent.click(within(window).getByRole("button", { name: "Add Projects" }));
    fireEvent.click(within(window).getByRole("button", { name: "Add Projects" }));
    expect(within(window).getByText("On Home 3 times")).toBeVisible();
    fireEvent.click(within(window).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(titles()).toEqual(["Projects", "Projects", "Projects"]);
    fireEvent.click(screen.getAllByRole("button", { name: "Settings of Projects" })[2]!);
    fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "20" }));
    press("Done");
    await waitFor(() => expect(stored()?.map((w) => w.settings?.n)).toEqual([undefined, undefined, 20]));
  });

  it("offers a person from outside only what they can have", async () => {
    signIn({ external: true, assets: "shared", resources: "none", knowledge: "none", prompts: false, automations: false, sites: false });
    const window = await add();
    expect(within(window).getAllByRole("button", { name: /^Add / }).map((b) => b.getAttribute("aria-label"))).toEqual(["Add Waiting for you", "Add Recently opened", "Add Favorites", "Add Shared with you", "Add Sites shared with you"]);
  });

  it("stops at 24, and says why", async () => {
    store(Array.from({ length: 24 }, () => ({ kind: "work", column: 0, width: 2 as const })));
    const window = await add();
    expect(within(window).getAllByRole("status")[0]).toHaveTextContent("Home has 24 widgets. Remove one to add another.");
    fireEvent.click(within(window).getByRole("button", { name: /^Add Projects/ }));
    fireEvent.click(within(window).getByRole("button", { name: "Close" }));
    await waitFor(() => expect(titles()).toHaveLength(24));
  });
});
