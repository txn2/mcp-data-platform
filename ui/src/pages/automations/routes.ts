import { inBase } from "@/lib/inApp";
import type { AUTOMATION_PARTS } from "@/lib/portalRoutes";

// The addresses of the section. It is the same for everyone; administrators
// also have it, with Endpoints and Handlers, among the administration pages.

export const HOME = "/automations";
export const ADMIN = "/admin/automations";
export const ENDPOINTS_PAGE = `${ADMIN}/endpoints`;
export const HANDLERS_PAGE = `${ADMIN}/handlers`;

export type Base = typeof HOME | typeof ADMIN;

export const baseOf = (path: string): Base => (path.startsWith(ADMIN) ? ADMIN : HOME);

/** The parts of an automation's page, each with an address of its own. */
export type Part = (typeof AUTOMATION_PARTS)[number];

const id = encodeURIComponent;

export const toAutomation = (automation: string, part?: Part, base: Base = HOME): string => `${base}/${id(automation)}${part ? `/${part}` : ""}`;
export const toRun = (automation: string, run: string, base: Base = HOME): string => `${base}/${id(automation)}/runs/${id(run)}`;
/** One handler, opened on the page of its automation. */
export const toHandler = (automation: string, handler: string, base: Base = HOME): string => `${toAutomation(automation, "handlers", base)}?open=${id(handler)}`;
export const toEndpoint = (name: string): string => `${ENDPOINTS_PAGE}/${id(name)}`;

export const linkTo = inBase;
export const toVersion = (automation: string, version: number, base: Base = HOME): string => `${toAutomation(automation, "versions", base)}?version=${version}`;
/** A line of the code: in the source, or in the version that had it. */
export function toLine({ id: automation, base, row }: { id: string; base: Base; row: { version: number } }, line: number, version = row.version): string {
  return version === row.version ? `${toAutomation(automation, "source", base)}?line=${line}` : `${toVersion(automation, version, base)}&show=code&line=${line}`;
}
