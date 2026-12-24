import { useState } from "react";

import { ApiError } from "@/api/portal/client";
import { useAccessRequestPage, useRequestAccess, type AccessRequestPage, type AccessTargetType } from "@/api/portal/hooks";
import { askToLeave, useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { useAuthStore } from "@/stores/auth";
import { ItemGone } from "./ItemGone";
import { ItemChecking, ItemNotChecked, ItemOpenNow, ItemRefusal, type AskState, type ItemRefusalProps } from "./ItemRefusal";

const statusOf = (e: unknown) => (e instanceof ApiError ? e.status : 0);

function askState({ isPending, error }: { isPending: boolean; error: unknown }): AskState {
  if (isPending) return "busy";
  if (!error) return "";
  return statusOf(error) === 429 ? "limit" : "failed";
}

type Pending = AccessRequestPage["pending"];
const sentOf = (r: Pending) => r && { at: new Date(r.created_at), until: new Date(r.expires_at), message: r.message };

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
  if (!data) return statusOf(page.error) === 404 ? gone : <ItemNotChecked busy={page.isFetching} onRetry={() => void page.refetch()} />;
  if (data.has_access) return wasClosed ? <ItemOpenNow onOpen={() => window.location.reload()} /> : gone;
  return <Closed type={type} id={id} page={data} onLook={async () => !(await page.refetch()).isError} />;
}

function Closed({ type, id, page, onLook }: { type: AccessTargetType; id: string; page: AccessRequestPage; /** Whether looking again got an answer. */ onLook: () => Promise<boolean> }) {
  const request = useRequestAccess();
  const me = useAuthStore((s) => s.user?.email);
  const logout = useAuthStore((s) => s.logout);
  const [message, setMessage] = useState("");
  const [looking, setLooking] = useState<ItemRefusalProps["looking"]>("");
  const sent = sentOf(page.pending ?? request.data);
  useUnsavedChangesGuard(!sent && message.trim() !== "");
  const look = async () => {
    setLooking("busy");
    setLooking((await onLook()) ? "same" : "unknown");
  };
  return (
    <ItemRefusal
      noun={type}
      name={page.name}
      owner={page.owner_email}
      me={me}
      sent={sent}
      asking={askState(request)}
      message={message}
      onMessage={setMessage}
      onAsk={() => request.mutate({ type, id, message: message.trim() || undefined })}
      looking={looking}
      onLook={() => void look()}
      onSwitch={() => askToLeave(logout)}
    />
  );
}
