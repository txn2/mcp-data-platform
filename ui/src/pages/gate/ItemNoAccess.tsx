import { useState } from "react";

import { ApiError } from "@/api/portal/client";
import { useAccessRequestPage, type AccessRequestPage, type AccessTargetType } from "@/api/portal/hooks";
import { useName } from "@/api/portal/hooks/names";
import { AskForAccess } from "@/components/access/AskForAccess";
import { Button } from "@/components/ui/button";
import { askToLeave } from "@/lib/navigationGuard";
import { shownAddress, useAuthStore } from "@/stores/auth";
import { ItemGone } from "./ItemGone";
import { ItemChecking, ItemNotChecked, ItemOpenNow, ItemRefusal } from "./ItemRefusal";

const statusOf = (e: unknown) => (e instanceof ApiError ? e.status : 0);

/**
 * What an item's page shows a signed-in person it does not open (#2090,
 * #3293), or that there is no such item (#3294). It is also asked when an item
 * the person may open could not be read, which is then as good as missing.
 */
export function NoAccess({ type, id, onNavigate }: { type: AccessTargetType; id: string; onNavigate: (path: string) => void }) {
  const page = useAccessRequestPage(type, id);
  const [wasClosed, setWasClosed] = useState(false);
  const { data } = page;
  if (data && !data.has_access && !wasClosed) setWasClosed(true);

  const gone = <ItemGone type={type} id={id} onNavigate={onNavigate} />;
  if (page.isLoading) return <ItemChecking />;
  if (!data) return [404, 410].includes(statusOf(page.error)) ? gone : <ItemNotChecked busy={page.isFetching} onRetry={() => void page.refetch()} />;
  if (data.has_access) return wasClosed ? <ItemOpenNow onOpen={() => window.location.reload()} /> : gone;
  return <Closed type={type} id={id} page={data} />;
}

function Closed({ type, id, page }: { type: AccessTargetType; id: string; page: AccessRequestPage }) {
  const me = useAuthStore((s) => shownAddress(s.user));
  const logout = useAuthStore((s) => s.logout);
  const owner = page.owner_left ? "" : page.owner_email;
  const name = useName(owner || undefined);
  return (
    <ItemRefusal noun={type} name={page.name} owner={name || owner} left={page.owner_left} me={me}>
      <AskForAccess target={{ type, id }}>
        <Button type="button" variant="ghost" onClick={() => askToLeave(logout)}>Use another account</Button>
      </AskForAccess>
    </ItemRefusal>
  );
}
