import { useCallback, useMemo } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { changedSince } from "@/api/changes";
import { useReadNames } from "@/api/portal/hooks/names";
import { PROJECTS } from "@/api/portal/hooks/projectHeader";
import { useProjectPeople, type TeamPerson } from "@/api/portal/hooks/work";
import type { PickItem, PickSource } from "@/lib/picker";
import { useAuthStore } from "@/stores/auth";
import { whyRefused } from "./workWords";

export const useMe = () => (useAuthStore((s) => s.user?.email) ?? "").toLowerCase();

const personOf = (p: TeamPerson, me: string): PickItem => ({
  id: p.email, name: p.name || p.email, email: p.email,
  detail: p.email.toLowerCase() === me ? "You" : p.name ? p.email : undefined,
});

/** Everyone work in a project can be given to, the reader first. */
export function usePeople(project: string, enabled = true) {
  const me = useMe();
  const { data, isError, refetch } = useProjectPeople(project, enabled);
  return useMemo(() => {
    const people = [...(data?.people ?? [])].sort((a, b) => Number(b.email.toLowerCase() === me) - Number(a.email.toLowerCase() === me));
    const source: PickSource = {
      word: ["person", "people"],
      placeholder: "Find someone on the team",
      items: people.map((p) => personOf(p, me)),
      total: data?.total,
      loading: !data && !isError,
      failed: isError,
      onRetry: () => void refetch(),
    };
    return { people, source, me };
  }, [data, isError, refetch, me]);
}

/** The name of somebody whose name the page has read already, for a message. "You" for the reader. */
export function useSayName() {
  const qc = useQueryClient();
  const me = useMe();
  return useCallback((email: string, project = "") => {
    const at = email.toLowerCase();
    if (at === me) return "You";
    const team = qc.getQueryData<{ people: TeamPerson[] }>([...PROJECTS, project, "people"]);
    return qc.getQueryData<string>(["person-name", at]) || team?.people.find((p) => p.email.toLowerCase() === at)?.name || email;
  }, [qc, me]);
}

/** Why a change was not made, as an error to show. The name of whoever was first is read where the page does not have it. */
export function useWhy() {
  const sayName = useSayName();
  const readNames = useReadNames();
  return async (cause: unknown): Promise<Error> => {
    const by = changedSince(cause)?.by;
    if (by) await readNames([by]);
    const status = (cause as { status?: number } | null)?.status;
    return Object.assign(new Error(whyRefused(cause, sayName)), { cause, final: status === 403 || status === 404 });
  };
}
