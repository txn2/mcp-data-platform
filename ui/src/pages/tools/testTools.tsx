import type { HttpHandler } from "msw";

import { changeHandlers } from "@/mocks/handlers/changes";
import { connectionRuleHandlers } from "@/mocks/handlers/connectionRules";
import { eventHandlers } from "@/mocks/handlers/events";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { toolHandlers } from "@/mocks/handlers/tools";
import { renderAt, serve } from "@/test/serve";
import { ToolRoutes } from "./ToolRoutes";
// The page of a tool and its tabs are read when they are shown. A test must not wait for that.
import "./ToolPage";
import "./activity/ActivityTab";
import "./enrichment/EnrichmentTab";
import "./try/TryTab";
import "./visibility/VisibilityTab";

export { ADMIN, answers, press, where } from "@/pages/dashboard/testPage";

/** Opens an address under Tools on the mock data. Handlers given come first. */
export function openTools(path = "/admin/tools", ...first: HttpHandler[]) {
  const sent = serve(...first, ...connectionRuleHandlers, ...toolHandlers, ...changeHandlers, ...eventHandlers, ...sharedHandlers);
  renderAt(path, (at) => <ToolRoutes route={at.currentPath.replace(/[?#].*$/, "")} {...at} />);
  return sent;
}
