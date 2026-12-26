import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo } from "@/api/changes";
import { apiFetch } from "@/api/portal/client";
import { APPLICATIONS } from "./list";
import type { Application, ApplicationDetail } from "./types";

// One application (#3369): what it says about itself, and what changes that.

export const appPath = (app: string) => `/applications/${encodeURIComponent(app)}`;
/** What is known about one application. Everything read about it stands below this key. */
export const appKey = (app: string) => [...APPLICATIONS, "one", app] as const;

export const useApplication = (app: string) =>
  useQuery({ queryKey: appKey(app), queryFn: () => apiFetch<ApplicationDetail>(appPath(app)), enabled: app !== "", retry: (n, e) => (e as { status?: number }).status !== 404 && n < 2 });

/** Reads it again, for a form whose save was refused because somebody else had saved. */
export const readApplication = (app: string) => apiFetch<ApplicationDetail>(appPath(app)).then((d) => d.application);

export interface EditApplication {
  description?: string;
  owner_email?: string;
  contract_version?: number;
}

const patch = (id: string, body: EditApplication | { rename_to: string }, version?: string) =>
  apiFetch<Application>(appPath(id), { method: "PATCH", headers: basedOn(version), body: JSON.stringify(body) });

/** Saves what the application says about itself. Undo writes the old words back. */
export function useEditApplication({ id, description, owner_email, contract_version, version }: Application) {
  const qc = useQueryClient();
  const again = () => void qc.invalidateQueries({ queryKey: APPLICATIONS });
  const old: EditApplication = { description, owner_email, contract_version: contract_version ?? 0 };
  return useMutation({
    /** `over`: save although somebody saved since. */
    mutationFn: ({ change, over }: { change: EditApplication; over?: boolean; said?: string }) => patch(id, change, over ? undefined : version),
    onSuccess: (saved, { change, said = "Changes saved" }) => {
      again();
      const before = Object.fromEntries(Object.keys(change).map((k) => [k, old[k as keyof EditApplication]]));
      toastWithUndo(said, () => patch(id, before, saved.version), again);
    },
  });
}

export interface RenamePreview {
  problem?: string;
  address_now?: string;
  address_after?: string;
  changes: string[] | null;
  unchanged: string[] | null;
  waits_on_person: boolean;
}

/** What moves with the name. */
export const useRenamePreview = (app: string, to: string, on: boolean) =>
  useQuery({ queryKey: [...appKey(app), "rename", to], queryFn: () => apiFetch<RenamePreview>(`${appPath(app)}/rename?to=${encodeURIComponent(to)}`), enabled: on, staleTime: 10_000, placeholderData: (p) => p });

export function useRenameApplication({ id, name }: Application) {
  const qc = useQueryClient();
  const again = () => void qc.invalidateQueries({ queryKey: APPLICATIONS });
  return useMutation({
    mutationFn: (rename_to: string) => patch(id, { rename_to }),
    onSuccess: (saved) => {
      again();
      toastWithUndo(`The application is now called ${saved.name}`, () => patch(id, { rename_to: name }), again, `The application is called ${name} again`);
    },
  });
}

export function useDeleteApplication({ id }: Application) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => apiFetch<{ status: string }>(appPath(id), { method: "DELETE" }),
    // The page of what is gone would only be refused, so its own reads are dropped.
    onSuccess: () => {
      qc.removeQueries({ queryKey: appKey(id) });
      void qc.invalidateQueries({ queryKey: APPLICATIONS });
    },
  });
}
