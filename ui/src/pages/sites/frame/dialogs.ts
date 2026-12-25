import { createContext, useContext } from "react";

import type { Site, SiteFacts } from "@/api/sites/site";
import type { Navigate } from "../words";

// The windows that stand over the pages of a site. Every page can open every
// one: "Roll back" is on a card, on a release and in the history.

export type DialogKind =
  | "about" | "project" | "like" | "delete" | "close-branch" | "branch"
  | "copy" | "publish" | "download" | "promote" | "rollback" | "share" | "settings" | "capture" | "addresses"
  | "offline" | "redirect" | "environment" | "rename" | "move" | "main" | "remove";

export interface Asked {
  kind: DialogKind;
  environment?: string;
  /** The release to go back to, to promote or to download. */
  release?: number;
  /** Work that runs, or has ended, to look at. */
  job?: string;
  /** The page a picture is taken of. */
  path?: string;
  /** The person to share with. */
  person?: { email: string; name: string };
}

/** What a page of a site gets from the frame around it. */
export interface SitePageProps {
  site: Site;
  /** Missing until they are read. */
  facts?: SiteFacts;
  /** The address with its search. */
  location: string;
  onNavigate: Navigate;
}

export interface DialogProps extends SitePageProps {
  asked: Asked;
  onClose: () => void;
}

export const SiteDialogContext = createContext<(asked: Asked) => void>(() => undefined);
export const useSiteDialog = () => useContext(SiteDialogContext);
