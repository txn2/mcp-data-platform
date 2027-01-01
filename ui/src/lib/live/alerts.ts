import { ApiError, apiFetch } from "@/api/portal/client";
import { desktopApp, type DesktopAlert } from "@/lib/desktopApp";
import type { Shared } from "./share";

// The alerts of Plexara Desktop (#3752). The server decides what alerts and writes
// what an alert says, by the person's choices: a hidden message never reaches this
// page, so it cannot reach the operating system.

const KEPT = 200;
/** Which notifications were alerted to: a connection that broke is told again of what it may have missed. */
const alerted = new Set<string>();

export function noteAlerted(id: string) {
  alerted.add(id);
  if (alerted.size > KEPT) alerted.delete(alerted.values().next().value!);
}

/** Shows an alert to a notification, unless somebody has what it is about in front of them. */
export async function alertTo(id: string, tabs: Pick<Shared, "inFront">) {
  if (alerted.has(id)) return;
  noteAlerted(id);
  const alert = await apiFetch<DesktopAlert>(`/desktop/alerts/${encodeURIComponent(id)}`).catch((err: unknown) => {
    // Not to be shown any more. Anything else may be told again.
    if (!(err instanceof ApiError && err.status === 404)) alerted.delete(id);
    return undefined;
  });
  if (alert && !(await tabs.inFront(alert.path))) desktopApp()?.notify(alert);
}

const SETTINGS = "/portal/settings#alerts";

/** Shows the alert that a person sent themselves. */
export function testAlert(id: string) {
  desktopApp()?.notify({ id: `test-${id}`, title: "Test alert", body: "Alerts from Plexara Desktop look like this.", path: SETTINGS });
}
