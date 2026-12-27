import type { ReactNode } from "react";

import { SectionFrame } from "@/components/patterns/SectionFrame";
import { ADMIN_ASSETS_PARTS, ASSETS_PARTS, type AssetsTab } from "./assetsParts";

export type Navigate = (path: string, opts?: { replace?: boolean }) => void;

/** What every page of the section is given. */
export interface PageProps {
  currentPath: string;
  onNavigate: Navigate;
}

/** The title and the one row of tabs of every list of the section. */
export function AssetsFrame({ tab, admin = false, ...rest }: {
  tab: AssetsTab;
  /** The lists of everybody's assets and collections. */
  admin?: boolean;
  /** What the tab is for, where that depends on what it shows. */
  about?: string;
  onNavigate: Navigate;
  children: ReactNode;
}) {
  return <SectionFrame title="Assets" parts={admin ? ADMIN_ASSETS_PARTS : ASSETS_PARTS} open={tab} {...rest} />;
}
