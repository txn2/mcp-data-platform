import { cleanup, screen, waitFor, within } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { FavoritesPanel } from "@/components/layout/nav/panels";
import { MOCK_ME as ME } from "@/mocks/data/accessPeople";
import { handlers } from "@/mocks/handlers";
import { signIn } from "@/test/applicationHarness";
import { menu } from "@/test/projects";
import { renderAt, serve } from "@/test/serve";
import { favorites } from "./favorites";
import { asked, settingsOf, show } from "./testSections";

beforeEach(() => signIn(ME, false));
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const LISA = "lisa.chang@example.com";
const at = new Date().toISOString();
const only = (...items: object[]) => http.get("*/favorites", () => HttpResponse.json({ items: items.map((it, i) => ({ id: `i${i}`, name: `Item ${i}`, at, ...it })) }));

it("asks for the chosen kinds, the order and no more than the chosen number", async () => {
  const sent = show("favorites", favorites, { kinds: ["project", "asset"], sort: "name", n: 3 });
  await screen.findAllByRole("listitem");
  expect(asked(sent, "/favorites")).toEqual(["limit=3&kind=project&kind=asset&sort=name"]);
  expect(settingsOf("favorites").kinds).not.toContain("file");
});

it("says what each is and whose, without a time", async () => {
  show("favorites", favorites, {}, only(
    { kind: "asset", owner_email: ME }, { kind: "asset", owner_email: LISA }, { kind: "project", lead_email: ME }, { kind: "project", lead_email: LISA }, { kind: "project", lead_persona: "Analyst" }, { kind: "project" },
    { kind: "page", changed_by: LISA }, { kind: "prompt", available_to: "everyone", owner_email: ME }, { kind: "prompt", available_to: "personas", personas: ["Store managers"] },
    { kind: "prompt", available_to: "shared", owner_email: LISA }, { kind: "prompt", available_to: "owner", owner_email: ME }, { kind: "site", owner_email: ME, address: "https://stores.example.com" },
  ));
  expect(await screen.findByText("Asset · Lisa Chang")).toBeInTheDocument();
  expect(screen.getAllByRole("listitem").map((r, i) => r.textContent!.replace(`Item ${i}`, ""))).toEqual([
    "Asset · yours", "Asset · Lisa Chang", "Project · Lead: you", "Project · Lead: Lisa Chang", "Project · Lead: Analyst", "Project · No lead",
    "Knowledge page · Lisa Chang", "Prompt · available to everyone", "Prompt · available to Store managers", "Prompt · shared with you", "Prompt · yours", "Site · yours",
  ]);
});

it("says what belongs in it while there is none, and leads to the Favorites panel", async () => {
  show("favorites", favorites, {}, only());
  expect(await screen.findByText("No favorites yet. Select the star next to an item to add it here.")).toBeInTheDocument();
  expect(favorites.link).toEqual({ label: "All favorites", to: "/#favorites" });
});

it("loses an item whose star is taken off in the Favorites panel, without loading again", async () => {
  function Both() {
    const { data } = favorites.useRead(settingsOf("favorites"), true);
    return <><section aria-label="Home">{data && <favorites.Show data={data} settings={settingsOf("favorites")} onNavigate={() => undefined} />}</section><section aria-label="Panel"><FavoritesPanel at="/" onGo={() => undefined} /></section></>;
  }
  serve(...handlers);
  renderAt("/", () => <Both />);
  const [home, panel] = [screen.getByRole("region", { name: "Home" }), screen.getByRole("region", { name: "Panel" })];
  expect(await within(home).findByText("Northwind website")).toBeInTheDocument();
  await menu("More actions for Northwind website", "Remove from favorites");
  await waitFor(() => expect(within(home).queryByText("Northwind website")).toBeNull());
  expect(within(panel).queryByText("Northwind website")).toBeNull();
});
