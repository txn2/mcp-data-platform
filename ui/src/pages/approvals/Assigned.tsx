import { UserRoundCheck } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import type { RequestRow } from "@/api/portal/hooks/requests";
import { sayWaitsOn, sayWhyOn } from "@/lib/waiting";
import { useAuthStore } from "@/stores/auth";

/** "Assigned to you. You own this site.": who a request waits on, above its buttons (#3600). Others who may decide keep theirs. */
export function Assigned({ page: { waits_on: on, status } }: { page: Pick<RequestRow, "waits_on" | "status"> }) {
  const me = useAuthStore((s) => s.user?.email ?? "");
  const names = useNames(on?.people ?? []);
  if (!on || status !== "pending") return null;
  const said = sayWaitsOn(on, me, (email) => names[email.toLowerCase()] ?? email);
  return (
    <p className="flex items-start gap-1.5">
      <UserRoundCheck aria-hidden className="mt-0.5 size-4 shrink-0 text-muted-foreground" />
      <span className="min-w-0 wrap-anywhere"><b className="font-semibold">Assigned to {said}</b> <span className="text-muted-foreground">{sayWhyOn(on, me)}</span></span>
    </p>
  );
}
