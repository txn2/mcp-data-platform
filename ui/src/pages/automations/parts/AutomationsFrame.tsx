import type { ReactNode } from "react";

import { SectionFrame, type SectionPart } from "@/components/patterns/SectionFrame";
import { useAuthStore } from "@/stores/auth";
import { baseOf, ENDPOINTS_PAGE, HANDLERS_PAGE } from "../routes";
import type { Navigate } from "../words";

export type ListId = "list" | "schedules" | "runs" | "endpoints" | "handlers";

const partsOf = (base: string, admin: boolean): SectionPart[] => [
  { id: "list", label: "Automations", path: base, about: "Programs that run on a schedule, when a form is sent, or when you start them." },
  { id: "schedules", label: "Schedules", path: `${base}/schedules`, about: "See when automations run, and change or pause their schedules." },
  { id: "runs", label: "Runs", path: `${base}/runs`, about: "Each time an automation starts is one run." },
  ...(admin ? [
    { id: "endpoints", label: "Endpoints", path: ENDPOINTS_PAGE, about: "An endpoint is an address where an automation answers websites and other systems." },
    { id: "handlers", label: "Handlers", path: HANDLERS_PAGE, about: "Everything that starts an automation: schedules, forms, events and calls." },
  ] : []),
];

/** The title and the one row of tabs of every list of the section. The last two lists are for administrators. */
export function AutomationsFrame({ at, currentPath, ...rest }: {
  at: ListId;
  currentPath: string;
  /** What the list is for, where that depends on what it shows. */
  about?: string;
  onNavigate: Navigate;
  children: ReactNode;
}) {
  const admin = useAuthStore((s) => s.isAdmin());
  return <SectionFrame title="Automations" parts={partsOf(baseOf(currentPath), admin)} open={at} {...rest} />;
}
