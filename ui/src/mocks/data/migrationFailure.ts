import type { MigrationFailure } from "@/api/migrationFailure";

// What the platform answers when the database refuses a migration (#3180),
// beside the problem detail: one a plan meets and one only rows can cause.

export const mockUndefinedColumn: MigrationFailure = {
  migration: 4,
  statement: 2,
  statements: 3,
  sql: "CREATE VIEW late_orders AS SELECT id FROM orders WHERE shipped_at > promised_at",
  sqlstate: "42703",
  condition: "undefined_column",
  message: 'column "shipped_at" does not exist',
  hint: 'Perhaps you meant to reference the column "orders.ship_date".',
};

export const mockDuplicateKey: MigrationFailure = {
  migration: 4,
  statement: 1,
  statements: 2,
  sql: "CREATE UNIQUE INDEX orders_number_key ON orders (number)",
  sqlstate: "23505",
  condition: "unique_violation",
  message: 'could not create unique index "orders_number_key"',
  detail: "Key (number)=(10442) is duplicated.",
};

/** The problem detail a route that runs migrations answers for f. */
export function mockMigrationProblem(status: number, f: MigrationFailure, stays_applied?: number[]) {
  const detail = `migration ${f.migration}: postgres: statement failed with SQLSTATE ${f.sqlstate} (${f.condition})`;
  return { type: "about:blank", title: "", status, detail, failure: f, ...(stays_applied && { stays_applied }) };
}
