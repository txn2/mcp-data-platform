import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { basedOn, toastWithUndo } from "@/api/changes";
import { apiFetch } from "@/api/portal/client";
import { appKey, appPath } from "./one";

// The values an application's automations read (#3376).

export interface VariableValue {
  /** Empty for the value of all environments. */
  environment: string;
  /** Plain text. A secret in it stands as {{secret:its-name}}. */
  value: string;
  secrets: { name: string; exists: boolean }[] | null;
  updated_by?: string;
  updated_at?: string;
}

export interface Variable {
  name: string;
  version: string;
  values: VariableValue[] | null;
  /** The automations whose newest version names it. One that puts the name together is not found. */
  read_by: { id: string; name: string }[] | null;
}

interface Answer {
  variables: Variable[] | null;
}

const listOf = (a: Answer) => a.variables ?? [];
const keyOf = (app: string) => [...appKey(app), "variables"] as const;

export const readVariables = (app: string) => apiFetch<Answer>(`${appPath(app)}/variables/list`).then(listOf);

export const useVariables = (app: string, on: boolean) =>
  useQuery({ queryKey: keyOf(app), queryFn: () => readVariables(app), enabled: on });

export type Values = Record<string, string>;
export const valuesOf = (v: Variable): Values => Object.fromEntries((v.values ?? []).map((x) => [x.environment, x.value]));

/** Saves a variable with its values in every environment, and deletes one. */
export function useVariableWrites(app: string) {
  const qc = useQueryClient();
  const again = () => void qc.invalidateQueries({ queryKey: keyOf(app) });
  const path = (name: string) => `${appPath(app)}/variables/${encodeURIComponent(name)}/values`;
  const put = (name: string, values: Values, more: { new?: boolean; version?: string } = {}) =>
    apiFetch<Answer>(path(name), { method: "PUT", headers: basedOn(more.version), body: JSON.stringify({ values, ...(more.new ? { new: true } : {}) }) });
  const drop = (name: string) => apiFetch<Answer>(path(name), { method: "DELETE" });

  const save = useMutation({
    mutationFn: ({ name, values, old, over }: { name: string; values: Values; old?: Variable; over?: boolean }) => put(name, values, old ? { version: over ? undefined : old.version } : { new: true }),
    onSuccess: (answer, { name, old }) => {
      qc.setQueryData(keyOf(app), listOf(answer));
      toastWithUndo(old ? `${name} was saved. The next run of each automation uses it.` : `${name} was added`, () => (old ? put(name, valuesOf(old)) : drop(name)), again);
    },
  });
  const remove = useMutation({
    mutationFn: ({ name }: Variable) => drop(name),
    onSuccess: (_answer, old) => {
      again();
      toastWithUndo(`${old.name} was deleted`, () => put(old.name, valuesOf(old)), again, `${old.name} is back`);
    },
  });
  return { save, remove };
}
