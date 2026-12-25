import { useServerList } from "@/api/list";
import type { ListState } from "@/lib/list";
import { siteKey, sitePath } from "./base";

// What happened to a site, and who did it (#3398).

export type HistoryKind = "releases" | "online" | "access" | "domains" | "settings";

export interface SiteEvent {
  id: string;
  kind: HistoryKind;
  action: string;
  /** None: the whole site. */
  environments: string[];
  /** The new value, or the words of whoever did it. */
  detail?: string;
  subject?: string;
  subject_kind?: "person" | "persona" | "team" | "domain";
  /** The name of a project. Missing when the reader cannot open it. */
  subject_name?: string;
  by: string;
  by_agent: boolean;
  approved_by?: string;
  /** Its environment is gone. */
  removed: boolean;
  at: string;
  from_release?: number;
  to_release?: number;
  note?: string;
}

export const useSiteHistory = (site: string, state: ListState) =>
  useServerList<SiteEvent>({ queryKey: [...siteKey(site), "history"], path: sitePath(site, "/history/list"), state, people: ["person"] });
