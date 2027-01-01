import * as React from "react";
import { Ban, History, Link, Mail, RotateCcw } from "lucide-react";

import { useUserPage, type UserPage as OneUser } from "@/api/admin/hooks/users";
import { useName } from "@/api/portal/hooks/names";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { DetailPage } from "@/components/ui/detail";
import { Note } from "@/components/ui/say";
import { CopyId } from "@/components/ui/values";
import { copyLink, copyText } from "@/lib/copyLink";
import { usePlaceName } from "@/lib/goBack";
import { inBase } from "@/lib/inApp";
import { callsByPerson, nameOf, userPage } from "@/lib/peopleWords";
import { isUnconfirmed } from "@/lib/person";
import { sayWhen } from "@/lib/values";
import { DevicesCard } from "./DevicesCard";
import { AddressesCard, OwnsCard, PersonasCard, RolesCard, UseCard } from "./UserCards";
import { Doing, type UserDoing } from "./UserDoing";
import { UseTab } from "./UseTab";
import { hasName, lastText, LIST, saying, statusOf } from "./words";

type Go = (path: string, opts?: { replace?: boolean }) => void;
const USE = "use";

/** One user: their personas and roles, how they sign in, and what they can use and why (#3485). */
export function UserPage({ email, tab, onNavigate }: { email: string; tab: string; onNavigate: Go }) {
  const { data, error, refetch } = useUserPage(email);
  usePlaceName(data ? nameOf(data) : email);
  const frame = { crumbs: [{ label: "Users", onOpen: () => onNavigate(LIST) }], name: data ? nameOf(data) : email, word: "user" };
  if (data) return <Whole user={data} frame={frame} tab={tab} go={onNavigate} />;
  if ((error as { status?: number } | null)?.status === 404) return <DetailPage {...frame} gone={{ kind: "unknown", why: "No user with this email address has signed in or been added." }} />;
  return <DetailPage {...frame} load={error ? "failed" : "loading"} onAgain={() => void refetch()} />;
}

function Whole({ user, frame, tab, go }: { user: OneUser; frame: React.ComponentProps<typeof DetailPage>; tab: string; go: Go }) {
  const [doing, setDoing] = React.useState<UserDoing | null>(null);
  const page = userPage(user.email);
  const toUse = () => go(`${page}/${USE}`);
  const overview = (
    <div className="grid grid-cols-[minmax(0,1fr)] items-start gap-3.5 lg:grid-cols-2">
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5"><PersonasCard user={user} go={go} onDo={setDoing} /><RolesCard user={user} onDo={setDoing} /></div>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-3.5"><UseCard user={user} onOpen={toUse} /><AddressesCard user={user} onDo={setDoing} /><DevicesCard user={user} /><OwnsCard user={user} go={go} /></div>
    </div>
  );
  return (
    <>
      <DetailPage
        {...frame}
        status={statusOf(user)}
        notice={user.no_access && <Stopped user={user} onClear={() => setDoing({ what: "access", on: false })} />}
        line={<span className="inline-flex min-w-0 flex-wrap items-center gap-x-4">{hasName(user) && !isUnconfirmed(user.address) && <CopyId id={user.address} what="the email address" whole />}{user.last_sign_in && <span className="text-muted-foreground">{lastText(user)}</span>}</span>}
        actions={<Menu user={user} go={go} onDo={setDoing} />}
        tabs={[{ id: "overview", label: "Overview", content: overview }, { id: USE, label: "Permissions", content: <UseTab user={user} /> }]}
        tab={tab === USE ? USE : "overview"}
        onTab={(id) => go(id === USE ? `${page}/${USE}` : page, { replace: true })}
      />
      {doing && <Doing user={user} doing={doing} onClose={() => setDoing(null)} />}
    </>
  );
}

function Stopped({ user, onClear }: { user: OneUser; onClear: () => void }) {
  const { by, at } = user.no_access!;
  const name = useName(by) ?? by;
  return (
    <Note tone="warn" title={`${saying(user, "has", "have")} no access.`}>
      Blocked by {name}{at && `, ${sayWhen(new Date(at))}`}. This user cannot use the portal, assistants, keys, endpoints, or automations they own or wrote. <Button type="button" variant="link" size="text" onClick={onClear}>Restore access…</Button>
    </Note>
  );
}

function Menu({ user, go, onDo }: { user: OneUser; go: Go; onDo: (doing: UserDoing) => void }) {
  const clear = { id: "clear", label: "Restore access…", icon: RotateCcw, onSelect: () => onDo({ what: "access", on: false }) };
  const stop = { id: "stop", label: "Block access…", icon: Ban, onSelect: () => onDo({ what: "access", on: true }) };
  return (
    <ActionMenu
      label="More actions"
      groups={[
        [
          ...(isUnconfirmed(user.address) ? [] : [{ id: "copy", label: "Copy the email address", icon: Mail, onSelect: () => copyText(user.address, "The email address") }]),
          { id: "link", label: "Copy link", icon: Link, onSelect: () => copyLink(inBase(userPage(user.email))) },
          { id: "calls", label: "View activity", icon: History, reason: user.last_sign_in ? undefined : "This user has not signed in yet", onSelect: () => go(callsByPerson(user.email)) },
        ],
        user.no_access ? [clear] : [],
      ]}
      destructive={user.no_access ? undefined : [stop]}
    />
  );
}
