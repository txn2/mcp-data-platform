import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { ApiError, apiFetch } from "../client";

// The mailboxes whose password the signed-in person was asked for (#3129,
// #3434). A password is sent and tried, and never read back.

export interface MailboxPasswordCard {
  /** The name of what reads the mailbox. */
  source: string;
  username: string;
  host: string;
  /** An administrator turned reading on. */
  enabled: boolean;
  set: boolean;
  set_by?: string;
  set_at?: string;
}

/** What the mailbox said of the stored password. */
export interface TriedPassword {
  works: boolean;
  outcome: "works" | "refused" | "unreachable";
  message: string;
}

const KEY = ["mailbox-passwords"] as const;
const pathOf = (source: string) => `/mailbox-passwords/${encodeURIComponent(source)}`;

export function useMailboxPasswords() {
  return useQuery({ queryKey: KEY, queryFn: () => apiFetch<{ cards: MailboxPasswordCard[] }>("/mailbox-passwords") });
}

/** Saves the password for the mailbox that the card shows. The server refuses it (409) when the source reads another one by now. */
export function useSetMailboxPassword({ source, host, username }: MailboxPasswordCard) {
  const qc = useQueryClient();
  return useMutation({
    // What was typed is not kept once it is sent.
    gcTime: 0,
    mutationFn: (password: string) => apiFetch<MailboxPasswordCard>(pathOf(source), { method: "PUT", body: JSON.stringify({ password, host, username }) }),
    onSuccess: (card) => qc.setQueryData<{ cards: MailboxPasswordCard[] }>(KEY, (old) => old && { cards: old.cards.map((c) => (c.source === source ? card : c)) }),
    onError: (e) => void (e instanceof ApiError && e.status === 409 && qc.invalidateQueries({ queryKey: KEY })),
  });
}

/** Signs in to the mailbox with the stored password, and says how that went. */
export function useTryMailboxPassword(source: string) {
  return useMutation({ mutationFn: () => apiFetch<TriedPassword>(`${pathOf(source)}/try`, { method: "POST" }) });
}
