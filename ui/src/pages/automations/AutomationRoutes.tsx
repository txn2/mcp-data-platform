import type { ReactNode } from "react";

import { EndpointPage } from "./endpoints/EndpointPage";
import { EndpointsPage } from "./endpoints/EndpointsPage";
import { HandlersPage } from "./handlers/HandlersPage";
import { AutomationsPage } from "./list/AutomationsPage";
import { AutomationPage } from "./page/AutomationPage";
import { RunsPage } from "./runs/RunsPage";
import { SchedulesPage } from "./schedules/SchedulesPage";
import { TemplatePage } from "./templates/TemplatePage";
import { ADMIN, baseOf, type Base } from "./routes";
import type { Navigate } from "./words";

interface Props {
  route: string;
  /** The route with its query. */
  currentPath: string;
  onNavigate: Navigate;
}

type Shown = Omit<Props, "route">;

/** The lists, and the page of one endpoint. The last two are for administrators. */
function listAt([first, second]: string[], base: Base, shown: Shown): ReactNode {
  if (first === undefined) return <AutomationsPage {...shown} />;
  if (first === "schedules") return <SchedulesPage {...shown} />;
  if (first === "runs") return <RunsPage {...shown} />;
  if (base !== ADMIN) return undefined;
  if (first === "handlers") return <HandlersPage {...shown} />;
  if (first !== "endpoints") return undefined;
  return second ? <EndpointPage key={second} name={second} {...shown} /> : <EndpointsPage {...shown} />;
}

/** Every address of the section, for everyone and among the administration pages. */
export function AutomationRoutes({ route, currentPath, onNavigate }: Props): ReactNode {
  const base = baseOf(route);
  const parts = route.slice(base.length).split("/").filter(Boolean).map(decodeURIComponent);
  const list = listAt(parts, base, { currentPath, onNavigate });
  if (list) return list;
  const [id, part, third] = parts;
  if (id === "templates" && third) return <TemplatePage key={route} catalog={part!} name={third} onNavigate={onNavigate} />;
  return <AutomationPage key={id} id={id!} part={part} run={part === "runs" ? third : undefined} base={base} currentPath={currentPath} onNavigate={onNavigate} />;
}
