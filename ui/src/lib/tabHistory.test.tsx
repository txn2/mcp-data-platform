import { afterEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { recordVisit, useBackLabel, visitKind } from "./goBack";

// Back on a tabbed page (#3000): switching tabs rewrites the history entry
// rather than adding one, so one Back leaves the page for where the reader
// came from. navigate below records each visit the way the shell's does
// (AppShell's navigate calls these two with the same arguments).

const sources = import.meta.glob(["/src/**/*.{ts,tsx}", "!/src/**/*.test.{ts,tsx}"], { query: "?raw", import: "default", eager: true }) as Record<string, string>;

function navigate(path: string) {
  const from = window.location.pathname;
  recordVisit(path, from, visitKind(), () => (from === "/sites" ? "Sites" : undefined));
}

afterEach(() => window.history.replaceState(null, "", "/"));

/** TabbedPage is a page whose tabs change the address: plain role="tab" buttons, as the project page draws them. */
function TabbedPage() {
  const tabs = ["files", "releases", "history"];
  return (
    <div role="tablist" aria-label="Site">
      {tabs.map((t) => (
        <button key={t} type="button" role="tab" aria-selected={window.location.pathname.endsWith(t)} onClick={() => navigate(`/sites/acme/${t}`)}>
          {t}
        </button>
      ))}
      <button type="button" onClick={() => navigate("/sites/acme/settings")}>
        Settings
      </button>
    </div>
  );
}

/** RadixPage is the same page drawn with the portal's Tabs, whose triggers change the tab on press. */
function RadixPage() {
  return (
    <Tabs value="overview" onValueChange={(t) => navigate(`/sites/acme/${t}`)}>
      <TabsList>
        <TabsTrigger value="overview">Overview</TabsTrigger>
        <TabsTrigger value="files">Files</TabsTrigger>
        <TabsTrigger value="releases">Releases</TabsTrigger>
        <TabsTrigger value="history">History</TabsTrigger>
      </TabsList>
    </Tabs>
  );
}

/** open lands on the Sites list and opens a site from it, as a reader does. */
function open() {
  window.history.replaceState({ appNav: true }, "", "/sites?env=prod");
  navigate("/sites/acme");
}

async function back() {
  window.history.back();
  await waitFor(() => expect(window.location.pathname).toBe("/sites"));
}

describe("Back on a tabbed page (#3000)", () => {
  it("leaves the page in one Back after three tab switches", async () => {
    open();
    const depth = window.history.length;
    render(<TabbedPage />);
    for (const t of ["files", "releases", "history"]) fireEvent.click(screen.getByRole("tab", { name: t }));
    expect(window.location.pathname).toBe("/sites/acme/history");
    expect(window.history.length).toBe(depth);
    // The page's own arrow still says where it goes.
    expect(window.history.state).toMatchObject({ appNav: true, fromName: "Sites" });
    expect(render(<BackLabel />).getByText("Back to Sites")).toBeInTheDocument();
    await back();
    expect(window.location.search).toBe("?env=prod");
  });

  it("does the same for the portal's Tabs", async () => {
    open();
    const depth = window.history.length;
    render(<RadixPage />);
    for (const t of ["Files", "Releases", "History"]) fireEvent.mouseDown(screen.getByRole("tab", { name: t }));
    expect(window.location.pathname).toBe("/sites/acme/history");
    expect(window.history.length).toBe(depth);
    await back();
  });

  it("keeps the page's own name for the page opened from it", () => {
    open();
    window.history.replaceState({ ...(window.history.state as object), placeName: "acme" }, "", window.location.href);
    render(<TabbedPage />);
    fireEvent.click(screen.getByRole("tab", { name: "files" }));
    expect(window.history.state).toMatchObject({ placeName: "acme", fromName: "Sites" });
  });

  it("adds an entry for anything that is not a tab", () => {
    open();
    const depth = window.history.length;
    render(<TabbedPage />);
    fireEvent.click(screen.getByRole("button", { name: "Settings" }));
    expect(window.history.length).toBe(depth + 1);
  });

  it("leaves a page opened cold as cold", () => {
    window.history.replaceState(null, "", "/sites/acme");
    render(<TabbedPage />);
    fireEvent.click(screen.getByRole("tab", { name: "files" }));
    expect((window.history.state as { appNav?: boolean }).appNav).toBeUndefined();
  });

  it("writes history entries in one place", () => {
    // Every tabbed page reaches the address through the shell's navigate, so
    // a page writing its own entry would step around the rule above. The
    // asset viewer's expanded view is its own entry by design.
    const allowed = ["/src/lib/goBack.ts", "/src/components/assetviewer/useExpandedView.ts"];
    const offenders = Object.entries(sources)
      .filter(([path, text]) => text.includes("history.pushState(") && !allowed.includes(path))
      .map(([path]) => path);
    expect(Object.keys(sources).length).toBeGreaterThan(100);
    expect(offenders).toEqual([]);
  });
});

function BackLabel() {
  return <span>{useBackLabel("Sites")}</span>;
}
