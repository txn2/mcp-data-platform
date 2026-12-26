import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";

// The signed-in person's own account (#2883, #3434): their personas and what
// each opens, their addresses, and the one that emails go to.

/** What gave the person a persona, or all of them. */
export type AccessSource = "assigned" | "identity_provider" | "api_key" | "default";

export interface OwnPersona {
  name: string;
  display_name: string;
  /** Written by an administrator. */
  description?: string;
  /** The parts of the portal it opens. */
  sections: { key: string; name: string }[];
  /** Everywhere it comes from. */
  sources: AccessSource[];
}

export interface OwnAddress {
  address: string;
  added_by?: string;
  added_at?: string;
}

export interface Account {
  email: string;
  primary_email: string;
  personas: OwnPersona[];
  source: AccessSource;
  signed_in_with: "account" | "api_key" | "unknown";
  /** Beside the main one. */
  addresses: OwnAddress[];
  /** Empty for the main one. */
  notify_to: string;
}

const ACCOUNT = ["me", "account"] as const;

export function useAccount() {
  return useQuery({ queryKey: ACCOUNT, queryFn: () => apiFetch<Account>("/me/account") });
}

/** Chooses the address that emails go to. One choice is sent after the other, so the last one stays. */
export function useChooseNotifyTo() {
  const qc = useQueryClient();
  return useMutation({
    scope: { id: "notify-to" },
    mutationFn: (address: string) => apiFetch<Account>("/me/notify-to", { method: "PUT", body: JSON.stringify({ address }) }),
    onSuccess: (account) => qc.setQueryData(ACCOUNT, account),
  });
}
