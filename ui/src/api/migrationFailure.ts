// A migration the database refused, as the routes that run migrations answer
// it beside the problem detail (#3180): the connection page's Plan, and an
// application's release, promotion, rollback and import.

export interface MigrationFailure {
  migration: number;
  /** The failed statement's place in the migration, from 1; absent when no one statement failed. */
  statement?: number;
  statements?: number;
  /** The first line of the failed statement. */
  sql?: string;
  sqlstate: string;
  condition?: string;
  message: string;
  detail?: string;
  hint?: string;
}

export interface MigrationRefusal {
  failure: MigrationFailure;
  /** Versions applied before the failure that stay applied; absent when the route does not say. */
  staysApplied?: number[];
}

/** migrationRefusal reads a failed migration out of a refused call, null when the call failed for another reason. */
export function migrationRefusal(error: unknown): MigrationRefusal | null {
  const body = (error as { body?: unknown } | null | undefined)?.body;
  if (!body || typeof body !== "object") return null;
  const { failure, stays_applied: stays } = body as { failure?: MigrationFailure; stays_applied?: number[] };
  if (!failure || typeof failure.migration !== "number") return null;
  return { failure, staysApplied: Array.isArray(stays) ? stays : undefined };
}
