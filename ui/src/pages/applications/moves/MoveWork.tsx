import { useState } from "react";

import type { Job, JobKind } from "@/api/applications/jobs";
import type { NamedMigration } from "@/api/applications/types";
import type { NewerVersion } from "@/api/changes";
import { useName } from "@/api/portal/hooks/names";
import type { JobResult } from "@/components/ui/job";
import { listed } from "@/lib/peopleWords";
import { plural, sayWhen } from "@/lib/values";
import { sentence } from "../words";
import { DatabaseSaid, refusalIn, STOPPED, type WorkStep } from "../work/work";

// What a release, a promotion and going back say while they run and when they
// did not work.

const FIRST: Partial<Record<JobKind, string>> = { release: "Checking the sites and automations", promote: "Checking the release", rollback: "Checking the release" };
const LAST: Partial<Record<JobKind, string>> = { release: "Switching to the new versions", promote: "Switching the automations and sites", rollback: "Switching to the earlier versions" };

export const stepsOf = (kind: JobKind, migrations: number): WorkStep[] => [
  { id: "checking", name: FIRST[kind] ?? "Checking" },
  ...(migrations ? [{ id: "migrations" as const, name: kind === "rollback" ? "Reversing the migrations" : "Applying the migrations", unit: "migration", total: migrations }] : []),
  { id: "switching", name: LAST[kind] ?? "Switching the versions" },
];

export const usually = (migrations: number) => (migrations ? "Migrations can take a few minutes." : "Usually less than a minute.");

/** The release was moved, and a site of it was not. */
export const siteWasLeft = (job: Job): boolean => job.status === "failed" && (refusalIn(job).type ?? "").endsWith(":site-not-moved");

/** What of a migration that failed could not be taken back again. */
function sayStays(stays: number[] | undefined): string {
  if (!stays?.length) return "";
  return ` ${plural(stays.length, "migration")} before it (${stays.join(", ")}) could not be taken back and stay${stays.length === 1 ? "s" : ""} applied.`;
}

/** The migrations that were all applied when it stopped after them. They stay. */
export const appliedBy = (job: Job, apply: NamedMigration[] | null | undefined): NamedMigration[] =>
  job.status === "failed" && !refusalIn(job).failure && (job.step === "switching" || (job.step === "migrations" && job.of !== undefined && job.done === job.of)) ? (apply ?? []) : [];

/** "Migration 47 is applied to prod and stays applied." */
export const sayApplied = (applied: NamedMigration[], to: string): string =>
  applied.length === 0 ? "" : applied.length === 1 ? `Migration ${applied[0]!.version} is applied to ${to} and stays applied.` : `Migrations ${listed(applied.map((m) => String(m.version)))} are applied to ${to} and stay applied.`;

/** " Release 16 was made by Kim Park, today at 09:12.", when that is known. */
export function useMadeBy({ latest_version, changed_by, changed_at }: Partial<NewerVersion>): string {
  const by = useName(changed_by) ?? changed_by;
  return by && changed_at ? ` Release ${latest_version} was made by ${by}, ${sayWhen(new Date(changed_at))}.` : "";
}

/** `runs` says what is still in use, `todo` how to go on, and `stays` what was done before it stopped. */
export function failedMove(job: Job, { nothing, runs, todo, stays }: { nothing: string; runs: string; todo: string; stays?: string }): JobResult {
  if (job.status === "stopped") return { title: "It is not known how far it came", text: STOPPED };
  const { failure, detail, stays_applied } = refusalIn(job);
  if (failure) return { title: `Migration ${failure.migration} failed`, text: <><p className="mb-2">{nothing}{sayStays(stays_applied)}</p><DatabaseSaid failure={failure} /></>, still: runs, todo };
  return { title: nothing.replace(/\.$/, ""), text: `${sentence(detail ?? "The server gave no reason.")}${stays ? ` ${stays}` : ""}`, still: runs };
}

/** Text that is kept while its window is closed, such as the note of a release that failed. */
const kept = new Map<string, string>();
export function useKept(key: string, first = ""): [string, (text: string) => void, () => void] {
  const [text, setText] = useState(() => kept.get(key) ?? first);
  return [text, (next) => { kept.set(key, next); setText(next); }, () => { kept.delete(key); }];
}

/** A value as it was when something began: the page changes behind the window, and what was asked for stays. */
export function useKeptWhile<T>(value: T, going: boolean): T {
  const [was, setWas] = useState(value);
  if (!going && was !== value) setWas(value);
  return going ? was : value;
}
