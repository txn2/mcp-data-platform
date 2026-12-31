import { UserRoundCheck } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import type { RequestRow } from "@/api/portal/hooks/requests";
import { sayWaitsOn, sayWhyOn } from "@/lib/waiting";
import { useAuthStore } from "@/stores/auth";
import { HeldBy, HolderButtons, saysHeldBy } from "./Holder";

const peopleOf = (on: RequestRow["waits_on"]) => [...(on?.people ?? []), ...(on?.by ? [on.by] : [])];

/** "Assigned to you. You own this site.": who a request waits on, above its buttons (#3600). Others who may decide keep theirs. */
export function Assigned({ page: { id, waits_on: on, status, can_decide } }: { page: Pick<RequestRow, "id" | "waits_on" | "status" | "can_decide"> }) {
  const me = useAuthStore((s) => s.user?.email ?? "");
  const names = useNames(peopleOf(on));
  if (!on || status !== "pending") return null;
  const nameOf = (email: string) => names[email.toLowerCase()] ?? email;
  const said = sayWaitsOn(on, me, nameOf);
  return (
    <div className="grid gap-2">
      {!saysHeldBy(on) && <p className="flex items-start gap-1.5">
        <UserRoundCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
        <span className="min-w-0 wrap-anywhere"><b className="font-semibold">Assigned to {said}</b> <span className="text-muted-foreground">{sayWhyOn(on, me)}</span></span>
      </p>}
      <HeldBy on={on} nameOf={nameOf} />
      {can_decide && <div className="flex flex-wrap items-center gap-2"><HolderButtons of={{ kind: "approval", id }} on={on} nameOf={nameOf} main /></div>}
    </div>
  );
}
