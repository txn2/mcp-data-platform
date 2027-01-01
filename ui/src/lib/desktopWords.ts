import type { DesktopDevice } from "@/api/portal/hooks/desktop";
import { inBase } from "./inApp";
import { sayDate, sayWhen } from "./values";

/** Opens without signing in, outside the shell. */
export const SETUP_PAGE = inBase("/desktop");

/** What is known about a computer with the desktop app, a line each. */
export function deviceFacts({ system, last_used_at, signed_in_at }: DesktopDevice): string[] {
  const used = `Last used ${sayWhen(new Date(last_used_at))}`;
  return [system ? `${system}. ${used}` : used, `Signed in on ${sayDate(new Date(signed_in_at))}`];
}
