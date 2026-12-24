import { useState } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AddToProjectDialog, type Linkable } from "@/components/projects/AddToProjectDialog";
import { Button } from "@/components/ui/button";
import { serveProjects, projectHandlers } from "../projectServer";
import { LONG_NAME, type GalleryEntry } from "../types";

const WEEKLY = [{ id: "g-weekly", name: "Weekly sales by store" }];
const TWELVE = Array.from({ length: 12 }, (_x, i) => ({ id: `g-a${i}`, name: `Store ${i + 1}` }));

/** A button that opens the dialog on projects of the gallery's own. */
function Opens({ label, projects = "few", held, how, items = WEEKLY }: { label: string; projects?: string; held?: Record<string, string[]>; how?: "all" | "never" | "fails"; items?: Linkable[] }) {
  const [client, setClient] = useState<QueryClient | null>(null);
  const open = async () => {
    const { worker } = await import("@/mocks/browser");
    worker.use(...projectHandlers);
    serveProjects(projects, held, how);
    setClient(new QueryClient({ defaultOptions: { queries: { retry: false } } }));
  };
  return (
    <>
      <Button variant="outline" wrap onClick={() => void open()}>{label}</Button>
      {client && <QueryClientProvider client={client}><AddToProjectDialog kind="asset" items={items} onClose={() => setClient(null)} onNavigate={() => {}} /></QueryClientProvider>}
    </>
  );
}

const TWO = { store: ["g-weekly"], mobile: ["g-weekly"] };

export const addToProject: GalleryEntry = {
  id: "add-to-project",
  title: "Add to project",
  covers: [],
  use: "to say which projects one item, or several, are in: a tick puts it in, clearing it takes it out.",
  avoid: "who can open the item, which is Share. Adding it to a project gives nobody access.",
  specimens: [
    { name: "Choosing", show: () => <><Opens label="In no project yet" /><Opens label="Already in two" held={TWO} /><Opens label="In one you only view" held={{ fin: ["g-weekly"] }} /></> },
    { name: "Several items", show: () => <Opens label="12 assets, some in it" items={TWELVE} held={{ cp: TWELVE.slice(0, 5).map((i) => i.id) }} /> },
    { name: "How many projects", show: () => <><Opens label="No project at all" projects="none" /><Opens label="One project" projects="one" /><Opens label="201 projects, and the longest names" projects="many" held={{ l3: ["g-weekly"] }} items={[{ id: "g-weekly", name: LONG_NAME }]} /></> },
    { name: "Loading, and not loaded", show: () => <><Opens label="Loading" how="never" /><Opens label="Not loaded" how="fails" /></> },
  ],
};
