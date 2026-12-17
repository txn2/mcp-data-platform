import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { apiFetch } from "../client";

// The mailbox sources whose password the signed-in person sets (#3129): one
// card each on the Profile page. The password is written, never read back.

/** One mailbox source naming the signed-in person as its password setter. */
export interface MailboxPasswordCard {
  source: string;
  username: string;
  host: string;
  enabled: boolean;
  set: boolean;
  set_by?: string;
  set_at?: string;
}

const KEY = ["mailbox-passwords"] as const;

/** The sources whose password the signed-in person sets. */
export function useMailboxPasswords() {
  return useQuery({
    queryKey: KEY,
    queryFn: () => apiFetch<{ cards: MailboxPasswordCard[] }>("/mailbox-passwords"),
  });
}

/** Sets or replaces one source's password. */
export function useSetMailboxPassword(source: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (password: string) =>
      apiFetch<MailboxPasswordCard>(`/mailbox-passwords/${encodeURIComponent(source)}`, {
        method: "PUT",
        body: JSON.stringify({ password }),
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: KEY }),
  });
}
