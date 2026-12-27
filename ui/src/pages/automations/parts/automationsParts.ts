import type { SectionPart } from "@/components/patterns/SectionFrame";
import { ENDPOINTS_PAGE, HANDLERS_PAGE } from "../routes";

// The lists of Automations, which its tabs and the search of the portal are made from.

export type ListId = "list" | "schedules" | "runs" | "endpoints" | "handlers";

/** The last two are for administrators. */
export const automationsParts = (base: string, admin: boolean): SectionPart[] => [
  { id: "list", label: "Automations", path: base, about: "Programs that run on a schedule, when a form is sent, or when you start them." },
  { id: "schedules", label: "Schedules", path: `${base}/schedules`, about: "See when automations run, and change or pause their schedules." },
  { id: "runs", label: "Runs", path: `${base}/runs`, about: "Each time an automation starts is one run." },
  ...(admin ? [
    { id: "endpoints", label: "Endpoints", path: ENDPOINTS_PAGE, about: "An endpoint is an address where an automation answers websites and other systems." },
    { id: "handlers", label: "Handlers", path: HANDLERS_PAGE, about: "Everything that starts an automation: schedules, forms, events and calls." },
  ] : []),
];
