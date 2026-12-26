import type { ComponentType } from "react";

import { tabPath, TABS, type CatalogTab } from "./address";
import type { CatalogPartProps } from "./CatalogTabs";
import { DescriptionsPage } from "./descriptions/DescriptionsPage";
import { ImportsPage } from "./imports/ImportsPage";
import { ScansPage } from "./scans/ScansPage";
import { ScanSettingsPage } from "./settings/ScanSettingsPage";

const PARTS: Record<CatalogTab, ComponentType<CatalogPartProps>> = { scans: ScansPage, settings: ScanSettingsPage, descriptions: DescriptionsPage, import: ImportsPage };

/** The data catalog for administrators: how it is filled, from which connections and from DataHub. */
export function CatalogPages({ route, ...props }: CatalogPartProps & { route: string }) {
  const tab = TABS.find((t) => tabPath(t.id) === route)?.id ?? "scans";
  const Part = PARTS[tab];
  return <Part {...props} />;
}
