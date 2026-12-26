import { http, HttpResponse } from "msw";

import type { ListedHandler } from "@/api/automations/handlers";
import { automations, findAutomation, handlerOf, mayChange, scheduleOf, type MockAutomation, type MockHandler } from "../../data/automations/store";
import { fileNow } from "../../data/automations/handlerSettings";
import { mockList, type MockList } from "../../serverList";
import { ADMIN, PORTAL, problem, REFUSED } from "./shared";
import { scheduleRow } from "./schedules";
import { ago } from "../../data/projectStore";

// Everything that starts an automation (#3402), and turning one on and off.

export const MISSED: Record<string, ListedHandler["missed"]> = { "au-questions-h2": { count: 14, last_at: ago(65) }, "au-prices-h1": { count: 2, last_at: ago(2900) } };

export function handlerRow(a: MockAutomation, h: MockHandler): ListedHandler {
  const s = h.settings as { name?: string; connection?: string; event_source?: string; file?: string; file_name?: string; operations?: string[]; operation?: string };
  const missed = MISSED[h.id];
  const state = !h.enabled ? "off" : a.cannot || a.off ? "cannot_start" : missed ? "missed" : "on";
  return {
    ...(h.cron_spec && scheduleOf(a, h)),
    id: h.id,
    type: h.type,
    automation: { id: a.id, name: a.code, display_name: a.name, owner: a.owner },
    state,
    reason: a.off ? "The automation is turned off." : a.cannot ?? (missed ? "The code expected another kind of event." : undefined),
    missed: h.enabled ? missed : undefined,
    can_turn_off: h.type !== "integration",
    runs_on_resume: h.cron_spec ? scheduleRow(a, h).runs_on_resume : undefined,
    added_at: h.added,
    endpoint: s.name,
    source: s.event_source ?? s.connection ?? fileNow(s.file)?.name ?? s.file_name,
    operations: s.operations,
    task: s.operation,
    file_gone: a.id === "au-count" || undefined,
  };
}

const LIST: MockList<ListedHandler> = {
  text: (h) => [h.automation.display_name, h.automation.name, h.endpoint, h.source, h.cron_spec, ...(h.operations ?? [])],
  filters: {
    show: (h) => [h.state === "cannot_start" || h.state === "missed" ? "attention" : undefined, h.state === "off" ? "off" : undefined].filter(Boolean),
    type: (h) => [h.type],
    owner: (h) => [h.automation.owner],
    state: (h) => [h.state],
    source: (h) => (h.source ? [h.source] : []),
    automation: (h) => [h.automation.id],
  },
  sorts: {
    automation: (a, b) => a.automation.display_name.localeCompare(b.automation.display_name),
    state: (a, b) => a.state.localeCompare(b.state),
    owner: (a, b) => a.automation.owner.localeCompare(b.automation.owner),
    added: (a, b) => (a.added_at ?? "").localeCompare(b.added_at ?? ""),
  },
  order: (a, b) => a.automation.display_name.localeCompare(b.automation.display_name),
  labels: { automation: (id) => findAutomation(id)?.name ?? id },
};

const turn = (on: boolean) => ({ params }: { params: Record<string, unknown> }) => {
  const h = handlerOf(String(params.handler));
  if (!h) return undefined;
  if (!mayChange(findAutomation(h.automation)!.owner)) return problem(403, REFUSED);
  h.enabled = on;
  return HttpResponse.json({ handler: h.id, kind: h.type, enabled: on });
};

export const handlerHandlers = [
  http.get(`${ADMIN}/handlers/list`, ({ request }) => mockList(request, automations.flatMap((a) => a.handlers.map((h) => handlerRow(a, h))), LIST)),
  http.post(`${PORTAL}/handlers/:handler/enable`, turn(true)),
  http.post(`${PORTAL}/handlers/:handler/disable`, turn(false)),
];

