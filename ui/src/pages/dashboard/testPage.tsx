import { fireEvent, screen } from "@testing-library/react";
import { http, HttpResponse, type HttpHandler, type JsonBodyType } from "msw";

import { dashboardHandlers } from "@/mocks/handlers/dashboard";
import { deliveryHandlers } from "@/mocks/handlers/deliveries";
import { eventHandlers } from "@/mocks/handlers/events";
import { indexingHandlers } from "@/mocks/handlers/indexing";
import { sharedHandlers } from "@/mocks/handlers/shared";
import { renderAt, serve } from "@/test/serve";
import { DashboardPage } from "./DashboardPage";
// The tabs are read when they are shown. A test must not wait for that.
import "./mcp/McpTab";
import "./api/ApiTab";
import "./health/HealthTab";
import "./indexing/IndexingTab";
import "./events/EventsTab";
import "./delivery/DeliveryTab";

// What the tests of the Dashboard's tabs share.

export const ADMIN = "/api/v1/admin";
export const answers = (path: string, body: JsonBodyType, status = 200) => http.get(`${ADMIN}${path}`, () => HttpResponse.json(body, { status }));

/** Opens an address of the Dashboard on the mock data. Handlers given come first. */
export function openDashboard(path = "/admin", ...first: HttpHandler[]) {
  const sent = serve(...first, ...dashboardHandlers, ...eventHandlers, ...indexingHandlers, ...deliveryHandlers, ...sharedHandlers);
  renderAt(path, (at) => <DashboardPage {...at} />);
  return sent;
}

export const press = async (role: "button" | "link" | "menuitem" | "tab", name: string | RegExp) => fireEvent.click(await screen.findByRole(role, { name }));
export const where = () => window.location.pathname.replace(/^\/portal/, "") + decodeURIComponent(window.location.search);
