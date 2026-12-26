import type { ReactNode } from "react";

import { PageHeader } from "@/components/patterns/PageHeader";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { tabPath, TABS, type CatalogTab } from "./address";

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What each part of the page is given. */
export interface CatalogPartProps {
  currentPath: string;
  onNavigate: Navigate;
}

/** The title and the tabs that every part of the page stands under. */
export function CatalogTabs({ tab, onNavigate, children }: { tab: CatalogTab; onNavigate: Navigate; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] content-start gap-4">
      <PageHeader title="Catalog" />
      <Tabs value={tab} onValueChange={(id) => onNavigate(tabPath(id as CatalogTab))}>
        <TabsList aria-label="Parts of the catalog">
          {TABS.map((t) => <TabsTrigger key={t.id} value={t.id}>{t.label}</TabsTrigger>)}
        </TabsList>
      </Tabs>
      {children}
    </div>
  );
}
