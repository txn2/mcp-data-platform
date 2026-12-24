import type { ReactNode } from "react";

/** One way of showing a component: a variant, a state or a length. */
export interface Specimen {
  name: string;
  show: () => ReactNode;
}

/** One family of shared components, as the gallery lists it. */
export interface GalleryEntry {
  /** In the address: /portal/gallery/<id>. */
  id: string;
  title: string;
  /** The files under src/components/ui this entry shows, without extension. */
  covers: string[];
  use: string;
  avoid: string;
  specimens: Specimen[];
}

/** The longest name the product accepts for most things, and one unbroken word. */
export const LONG_NAME =
  "Quarterly regional sales, returns and inventory reconciliation for every store in the northern and coastal districts";
export const LONG_WORD = "regional-operations-and-store-support-reporting-for-all-districts";
