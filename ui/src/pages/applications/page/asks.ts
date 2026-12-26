import type { ApplicationDetail } from "@/api/applications/types";
import type { Navigate } from "../words";

/** What is open over the page of an application. */
export type Ask =
  | { is: "release" | "edit" | "rename" | "project" | "delete" | "prepare" | "add-environment" }
  | { is: "promote"; from: string }
  | { is: "rollback"; environment: string; to?: number }
  | { is: "export"; release: number }
  | { is: "settings" | "remove-environment" | "own-tables" | "sign-in" | "no-sign-in" | "people" | "endpoints" | "automations"; environment: string };

/** What every part of the page is given. */
export interface AppPage {
  detail: ApplicationDetail;
  /** Its id, which stays when it is renamed. */
  id: string;
  admin: boolean;
  /** The owner and administrators. */
  mayEdit: boolean;
  go: Navigate;
  ask: (ask: Ask) => void;
}

/** The place people use, which releases reach last. */
export const lastOf = ({ application }: ApplicationDetail) => application.environments[application.environments.length - 1]!;
/** Where the migrations of an environment are read: what the database said, and what waits. Only administrators open it. */
export function migrationsAt({ detail, admin }: Pick<AppPage, "detail" | "admin">, environment: string): string {
  const { connection } = detail.application;
  if (!admin || !connection) return "";
  const schema = detail.application.environments.find((e) => e.name === environment)?.schema || detail.application.schema;
  return `/admin/connections/appdb/${encodeURIComponent(connection)}/migrations?schema=${encodeURIComponent(schema)}`;
}

export const firstOf = ({ application }: ApplicationDetail) => application.environments[0]!;
/** What a release would put into use, without the sites. */
export const waitingOf = ({ pending, schema }: ApplicationDetail) => (pending?.length ?? 0) + (schema?.pending?.length ?? 0);
export const neverReleased = ({ application }: ApplicationDetail) => application.environments.every((e) => e.release === 0);
export const sitesIn = ({ site_parts }: ApplicationDetail, environment: string) => (site_parts ?? []).filter((s) => s.part_id.endsWith(`/${environment}`));
