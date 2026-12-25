import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";
import type { BotCheck, BotCheckInput, BotCheckList, BotCheckProvider } from "../types";
import { saveSetting, useReread } from "./settingSections";

// The named checks that a public form or endpoint can ask for (#2173, #3521).

const KEY = ["bot-checks"] as const;
const PATH = "/bot-checks";
const at = (name: string) => `${PATH}/${encodeURIComponent(name)}`;

export const useBotChecks = (enabled = true) => useQuery({ queryKey: KEY, queryFn: () => apiFetch<BotCheckList>(PATH), enabled });

/** What a change of a check is seen in: the section, and the choices of a form. */
function useSeen() {
  const qc = useQueryClient();
  const reread = useReread("bot-checks");
  return () => Promise.all([qc.invalidateQueries({ queryKey: KEY }), reread()]);
}

export function usePutBotCheck() {
  const seen = useSeen();
  return useMutation({ mutationFn: ({ name, input, version }: { name: string; input: BotCheckInput; version?: string }) => saveSetting<BotCheck>(at(name), input, version), onSuccess: () => void seen() });
}

export function useDeleteBotCheck() {
  const seen = useSeen();
  return useMutation({ mutationFn: ({ name, version }: { name: string; version?: string }) => saveSetting(at(name), undefined, version, "DELETE"), onSuccess: () => void seen() });
}

/** What a kind of check is tried with: a level, or the stored secret of an account. */
export type BotCheckTry = { provider: "pow"; difficulty: number } | { provider: Exclude<BotCheckProvider, "pow">; secret_name: string };

export interface BotCheckTried {
  /** For the browser to solve. No form takes the answer. */
  challenge?: { token: string; difficulty: number };
  /** Whether the service knows the secret key. */
  secret_works?: boolean;
  /** What the try shows, and what it does not, in sentences. */
  says: string;
  /** Its reasons, in its own words. */
  answered: string[];
}

export const tryBotCheck = (what: BotCheckTry) => saveSetting<BotCheckTried>("/settings/bot-checks/try", what, undefined, "POST");
