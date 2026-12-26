import { useState, type ReactNode } from "react";

import { undoChange, toastWithUndo } from "@/api/changes";
import { ApiError } from "@/api/portal/client";
import { useAskForAccess, useAskPage, type AccessRequest, type AccessRequestPage, type AskTarget } from "@/api/portal/hooks";
import { useName } from "@/api/portal/hooks/names";
import { AccessAsk, type AccessAskProps, type AskState, type LookState, type Wanted } from "@/components/ui/access-ask";
import { Button } from "@/components/ui/button";
import { Loading, NotLoaded, Note } from "@/components/ui/say";
import { useUnsavedChangesGuard } from "@/lib/navigationGuard";
import { toast } from "@/lib/toast";

const wantedOf = (r: AccessRequest): Wanted | undefined => (r.wanted === "viewer" || r.wanted === "editor" ? r.wanted : undefined);
const sentOf = (r?: AccessRequest) => r && { at: new Date(r.created_at), until: new Date(r.expires_at), message: r.message, wanted: wantedOf(r) };

/** How the last request ended, unless it was agreed to or taken back. */
function lastOf(r: AccessRequest | undefined, by: string): AccessAskProps["last"] {
  if (r?.status !== "declined" && r?.status !== "expired") return undefined;
  return { how: r.status, by, at: new Date((r.status === "declined" && r.decided_at) || r.expires_at), reason: r.reason };
}

function askState({ isPending, error }: { isPending: boolean; error: unknown }, page: AccessRequestPage): AskState {
  if (isPending) return "busy";
  if (page.can_ask === false || (error instanceof ApiError && error.status === 429)) return "limit";
  return error ? "failed" : "";
}

/**
 * Asks for access to an item, to a section or to more of the portal, shows the
 * request while it waits, takes it back, and says how it was answered (#3306).
 * The page around it says what cannot be opened, and whose it is.
 */
export function AskForAccess({ target, onOpen = () => window.location.reload(), children }: {
  target: AskTarget;
  /** Goes on once the access is there. Left out, the page is loaded again. */
  onOpen?: () => void;
  /** Beside the buttons: another way on, such as "Use another account". */
  children?: ReactNode;
}) {
  const page = useAskPage(target);
  if (page.isPending) return <Loading />;
  if (!page.data) return <NotLoaded small what="The access request" onRetry={() => void page.refetch()} />;
  // Whoever is in the portal and asks for no section asks for more of it.
  const more = target.type === "portal" && !target.section;
  const all = target.type === "portal" ? !more && page.data.has_access : page.data.can_edit;
  if (all) return <Note title="You now have access"><Button type="button" className="mt-2" onClick={onOpen}>Continue</Button></Note>;
  return <Asking target={target} more={more} page={page.data} onLook={async () => !(await page.refetch()).isError}>{children}</Asking>;
}

/** Sending a request and taking it back, with what is written for it. */
function useAsking(target: AskTarget, wanted: Wanted | undefined) {
  const { ask, takeBack, refresh } = useAskForAccess(target);
  const [message, setMessage] = useState("");
  const send = () => ask.mutate({ message: message.trim(), wanted }, { onSuccess: () => setMessage("") });
  const back = (r: AccessRequest) =>
    takeBack.mutate(r.id, {
      onSuccess: ({ undo }) => {
        // What was written can be used for the next one.
        setMessage(r.message ?? "");
        toastWithUndo("Request withdrawn", undo && (() => undoChange(undo)), () => void refresh(), "Request sent again");
      },
      onError: (e) => toast({ text: `The request could not be withdrawn: ${e.message}` }),
    });
  return { ask, message, setMessage, send, back, takingBack: takeBack.isPending };
}

/** The names of whoever answers, and of whoever answered last. A person from outside is not told every one of them. */
function useAnswerers({ owner_email, owner_left, last }: AccessRequestPage) {
  const decider = last?.decided_by;
  const [owner, by] = [useName(owner_email || undefined), useName(decider)];
  return { reader: owner_left ? undefined : owner || owner_email || "The owner", by: by || decider || "" };
}

function Asking({ target, more, page, onLook, children }: { target: AskTarget; more: boolean; page: AccessRequestPage; onLook: () => Promise<boolean>; children: ReactNode }) {
  const [looking, setLooking] = useState<LookState>("");
  const [chosen, setWanted] = useState<Wanted>("viewer");
  const { reader, by } = useAnswerers(page);
  const item = target.type !== "portal";
  // Whoever can look already asks to change it.
  const wanted = page.has_access ? "editor" : chosen;
  const asking = useAsking(target, item ? wanted : undefined);
  const { message, setMessage } = asking;
  const pending = page.pending;
  useUnsavedChangesGuard(!pending && message.trim() !== "");
  const look = async () => {
    setLooking("busy");
    setLooking((await onLook()) ? "same" : "unknown");
  };
  const fresh = (act: () => void) => () => {
    setLooking("");
    act();
  };
  return (
    <AccessAsk
      reader={item ? reader : undefined}
      chooses={item && !page.has_access}
      more={more}
      sent={sentOf(pending)}
      last={lastOf(page.last, by)}
      asking={askState(asking.ask, page)}
      onAsk={fresh(asking.send)}
      onTakeBack={fresh(() => pending && asking.back(pending))}
      takingBack={asking.takingBack}
      onLook={() => void look()}
      onWanted={setWanted}
      onMessage={setMessage}
      {...{ wanted, message, looking, children }}
    />
  );
}
