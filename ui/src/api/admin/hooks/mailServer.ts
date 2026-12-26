import { useMutation, useQuery } from "@tanstack/react-query";

import { apiFetch } from "../client";
import { useReread } from "./settingSections";

// The test of the mail server (#3504). It uses what is saved. When the server
// does not take the message, the answer names the kind of failure. What the
// server said word for word stays in the platform's log.

export type MailFailure = "unreachable" | "sign_in" | "sender" | "recipient" | "encryption" | "too_long" | "other";

export function useMailTest() {
  const reread = useReread("email");
  return useMutation({ mutationFn: (to: string) => apiFetch<{ status: string; to: string }>("/settings/smtp/test", { method: "POST", body: JSON.stringify({ to }) }), onSettled: () => void reread() });
}

/** Whether somebody gets no notifications by email, which a test does not show. */
export const useMailTurnedOff = (to: string | null) =>
  useQuery({ queryKey: ["settings", "email", "turned-off", to], queryFn: () => apiFetch<{ opted_out: boolean }>(`/settings/smtp/recipient-status?${new URLSearchParams({ to: to! })}`), enabled: to !== null });
