import { lazy, type ComponentType } from "react";

import type { SitePageProps } from "./dialogs";
import type { SiteTab } from "./siteTabs";

const from = <M,>(read: () => Promise<M>, pick: (m: M) => ComponentType<SitePageProps>) => lazy(() => read().then((m) => ({ default: pick(m) })));

/** What each part of a site shows. Each is read when it is opened. */
export const TABS: Record<SiteTab, ComponentType<SitePageProps>> = {
  environments: from(() => import("../environments/EnvironmentsPage"), (m) => m.EnvironmentsPage),
  files: from(() => import("../files/FilesPage"), (m) => m.FilesPage),
  media: from(() => import("../content/ContentPage"), (m) => m.ContentPage),
  releases: from(() => import("../releases/ReleasesPage"), (m) => m.ReleasesPage),
  branches: from(() => import("../branches/BranchesPage"), (m) => m.BranchesPage),
  release: from(() => import("../branches/ReleaseBranchPage"), (m) => m.ReleaseBranchPage),
  access: from(() => import("../access/AccessPage"), (m) => m.AccessPage),
  domains: from(() => import("../domains/DomainsPage"), (m) => m.DomainsPage),
  traffic: from(() => import("../traffic/TrafficPage"), (m) => m.TrafficPage),
  history: from(() => import("../history/HistoryPage"), (m) => m.HistoryPage),
};
