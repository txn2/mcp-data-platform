import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";

import { FAVORITES_PANEL } from "@/lib/libraryPath";
import { renderAt } from "@/test/serve";
import { usePanel, useWayToFavorites } from "./usePanel";

afterEach(cleanup);

function Frame({ currentPath, onNavigate }: { currentPath: string; onNavigate: (path: string, opts?: { replace?: boolean }) => void }) {
  const panel = usePanel("/", undefined);
  const go = useWayToFavorites(currentPath, onNavigate, panel);
  return <><p>{panel.over ?? "none"} over {currentPath}</p><button type="button" onClick={() => go(FAVORITES_PANEL)}>All favorites</button><button type="button" onClick={() => go("/assets")}>Assets</button></>;
}

it("opens the Favorites panel over the page, from a link and from an address", async () => {
  renderAt("/", (p) => <Frame {...p} />);
  fireEvent.click(screen.getByRole("button", { name: "All favorites" }));
  expect(screen.getByText("favorites over /")).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: "Assets" }));
  await waitFor(() => expect(screen.getByText(/over \/assets$/)).toBeInTheDocument());
  cleanup();
  renderAt(FAVORITES_PANEL, (p) => <Frame {...p} />);
  await waitFor(() => expect(screen.getByText("favorites over /")).toBeInTheDocument());
});
