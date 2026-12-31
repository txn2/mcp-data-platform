import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { apiFetch } from "../client";
import { approvalsKey } from "./approvals";
import { isByHand } from "@/lib/waiting";
import { refreshWaiting, type WaitingKind, type WaitsOn } from "./waiting";

// Whose a waiting request is (#3710). Taking it or handing it over decides
// nothing: it says who will.

export interface Held {
  kind: WaitingKind;
  id: string;
}

export interface Decider {
  email: string;
  name: string;
}

const at = ({ kind, id }: Held) => `/waiting/${kind}/${encodeURIComponent(id)}/holder`;

/** Who may decide it, of the people the reader may see. */
export const useDeciders = (of: Held) => useQuery({ queryKey: ["waiting", "deciders", of.kind, of.id], queryFn: () => apiFetch<{ people: Decider[] }>(`${at(of)}/people`), select: (r) => r.people });

export type HolderChange = { does: "hand"; person: string; note?: string } | { does: "take" | "put_back" | "remind" };

/** Whose it is after a change. */
export interface Holder {
  waits_on?: WaitsOn;
  /** The person it was handed to was sent a notification. */
  notified?: boolean;
}

/** Who had it when it was read. The server refuses the change when somebody else has it by now, so that of two who take it at once one gets it. */
const heldBy = (on: WaitsOn) => (isByHand(on) ? { held_by: on.people[0] } : {});

export function useHolder(of: Held, on: WaitsOn) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ does, ...body }: HolderChange) => {
      if (does === "put_back") return apiFetch<Holder>(at(of), { method: "DELETE" });
      if (does === "remind") return apiFetch<Holder>(`${at(of)}/remind`, { method: "POST" });
      return apiFetch<Holder>(at(of), { method: "POST", body: JSON.stringify({ ...body, ...heldBy(on) }) });
    },
    onSettled: () => {
      refreshWaiting(qc);
      void qc.invalidateQueries({ queryKey: approvalsKey });
    },
  });
}
