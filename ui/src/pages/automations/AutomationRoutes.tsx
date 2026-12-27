import type { ComponentType, ReactNode } from "react";

import { lazyAdminPage, lazyPage } from "@/components/layout/lazyPage";
import { AutomationsFrame } from "./parts/AutomationsFrame";
import type { ListId } from "./parts/automationsParts";
import { PageShape } from "./parts/PageShape";
import { ADMIN, baseOf, type Base } from "./routes";
import type { Navigate } from "./words";

const AutomationsPage = lazyPage(() => import("./list/AutomationsPage").then((m) => ({ default: m.AutomationsPage })));
const SchedulesPage = lazyPage(() => import("./schedules/SchedulesPage").then((m) => ({ default: m.SchedulesPage })));
const RunsPage = lazyPage(() => import("./runs/RunsPage").then((m) => ({ default: m.RunsPage })));
const EndpointsPage = lazyAdminPage(() => import("./endpoints/EndpointsPage").then((m) => ({ default: m.EndpointsPage })));
const HandlersPage = lazyAdminPage(() => import("./handlers/HandlersPage").then((m) => ({ default: m.HandlersPage })));
const AutomationPage = lazyPage(() => import("./page/AutomationPage").then((m) => ({ default: m.AutomationPage })), "everyone", PageShape);
const EndpointPage = lazyAdminPage(() => import("./endpoints/EndpointPage").then((m) => ({ default: m.EndpointPage })));
const TemplatePage = lazyPage(() => import("./templates/TemplatePage").then((m) => ({ default: m.TemplatePage })));

interface Props {
  route: string;
  /** The route with its query. */
  currentPath: string;
  onNavigate: Navigate;
}

type Shown = Omit<Props, "route">;

type Page = ComponentType<Shown>;

const LISTS: Record<string, [at: ListId, page: Page]> = { "": ["list", AutomationsPage], schedules: ["schedules", SchedulesPage], runs: ["runs", RunsPage] };
/** Only among the administration pages. */
const ADMIN_LISTS: typeof LISTS = { ...LISTS, endpoints: ["endpoints", EndpointsPage], handlers: ["handlers", HandlersPage] };

/** A list under the title and the tabs of the section, which stay when another list is opened. */
function listAt([first = "", second]: string[], base: Base, shown: Shown): ReactNode {
  const found = (base === ADMIN ? ADMIN_LISTS : LISTS)[first];
  // One endpoint has the page to itself.
  if (!found || (first === "endpoints" && second)) return undefined;
  const [at, Page] = found;
  return <AutomationsFrame at={at} currentPath={shown.currentPath} onNavigate={shown.onNavigate}><Page key={at} {...shown} /></AutomationsFrame>;
}

/** Every address of the section, for everyone and among the administration pages. */
export function AutomationRoutes({ route, currentPath, onNavigate }: Props): ReactNode {
  const base = baseOf(route);
  const parts = route.slice(base.length).split("/").filter(Boolean).map(decodeURIComponent);
  const list = listAt(parts, base, { currentPath, onNavigate });
  if (list) return list;
  const [id, part, third] = parts;
  if (id === "endpoints" && base === ADMIN) return <EndpointPage key={part} name={part!} currentPath={currentPath} onNavigate={onNavigate} />;
  if (id === "templates" && third) return <TemplatePage key={route} catalog={part!} name={third} onNavigate={onNavigate} />;
  return <AutomationPage key={id} id={id!} part={part} run={part === "runs" ? third : undefined} base={base} currentPath={currentPath} onNavigate={onNavigate} />;
}
