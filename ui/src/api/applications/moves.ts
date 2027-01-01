import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { useServerList } from "@/api/list";
import { apiFetch } from "@/api/portal/client";
import { approvalsKey } from "@/api/portal/hooks/approvals";
import type { ListState } from "@/lib/list";
import { startJob } from "./jobs";
import { appKey, appPath } from "./one";
import type { NamedMigration, PartChange, Release } from "./types";

// Putting versions into use and going back to earlier ones (#3370, #3375).

export interface NextRelease {
  number: number;
  /** Where it arrives. */
  environment: string;
  /** The release it is compared with, 0 when there is none. */
  since: number;
  migrations: NamedMigration[] | null;
  parts: PartChange[] | null;
  /** Sites that move only when the person chooses them. */
  sites_to_choose: PartChange[] | null;
  total: number;
}

export const useNextRelease = (app: string, on = true) =>
  useQuery({ queryKey: [...appKey(app), "next-release"], queryFn: () => apiFetch<NextRelease>(`${appPath(app)}/next-release`), enabled: on });

/** What a promotion or a rollback would do, before it is done. */
export interface Move {
  action: "promote" | "rollback";
  environment: string;
  from?: string;
  release: number;
  running: number;
  migrations: { schema?: string; apply: NamedMigration[] | null; revert: NamedMigration[] | null; /** Applied by none of the releases that are taken back: with any of them a rollback is refused. */ others?: NamedMigration[] | null; /** The release needs them and they are not applied: refused too. */ missing?: NamedMigration[] | null; kept?: string; shared_with?: string[] | null };
  parts: PartChange[] | null;
  sites: PartChange[] | null;
  /** Only the number changes. */
  same: boolean;
  recorded_as?: number;
}

const envPath = (app: string, env: string) => `${appPath(app)}/environments/${encodeURIComponent(env)}`;

/**
 * `env` is where a promotion comes from, and the one that goes back in a rollback.
 * It is read once for a window and does not change under the person who reads
 * it: it is not among what is read again when an application changes. `after` is
 * the job that ended since, and reads it again.
 */
export const useMovePreview = (app: string, env: string, action: Move["action"], { release, after = "", on = true }: { release?: number; after?: string; on?: boolean }) =>
  useQuery({
    queryKey: ["application-move", app, env, action, release ?? 0, after],
    queryFn: () => apiFetch<Move>(`${envPath(app, env)}/preview?${new URLSearchParams({ action, ...(release ? { release: String(release) } : {}) })}`),
    enabled: on,
    staleTime: Infinity,
    gcTime: 0,
  });

export interface ReleaseInput {
  note: string;
  move_sites: string[];
  /** Release although a site does not work with it. */
  force?: boolean;
}

export const startRelease = (app: string, input: ReleaseInput) => startJob(`${appPath(app)}/release`, input);
/** `release` is the one the person was asked about. When `from` runs another one by then, nothing is promoted. */
export const startPromotion = (app: string, from: string, release: number) => startJob(`${envPath(app, from)}/promote`, { release });
/** The owner's promotion is a request that an administrator decides (#3753). It answers with the promotion itself when one was approved meanwhile. */
export function useAskToPromote(app: string, from: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (input: { release: number; reason: string }) => apiFetch<{ waiting?: { id: string } }>(`${envPath(app, from)}/promote`, { method: "POST", body: JSON.stringify({ ...input, ask: true }) }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: appKey(app) });
      void qc.invalidateQueries({ queryKey: approvalsKey });
    },
  });
}

/** Sends what the person was shown. When another release runs, or other migrations would be reversed by then, nothing is rolled back. */
export const startRollback = (app: string, env: string, { release, running, migrations }: Move) =>
  startJob(`${envPath(app, env)}/rollback`, { to_release: release, running, reverts: (migrations.revert ?? []).map((m) => m.version) });

export const useReleaseList = (app: string, state: ListState, perPage?: number) =>
  useServerList<Release>({ queryKey: [...appKey(app), "releases"], path: `${appPath(app)}/releases/list`, state, perPage, people: ["by"] });

/** The newest releases, for a choice and for the versions of the diagram. */
export const useNewestReleases = (app: string, count: number, on = true) =>
  useQuery({ queryKey: [...appKey(app), "releases", "newest", count], queryFn: () => apiFetch<{ items: Release[] | null; all: number }>(`${appPath(app)}/releases/list?per_page=${count}`), enabled: on });

export const exportPath = (app: string, release: number) => `${appPath(app)}/export?release=${release}`;
