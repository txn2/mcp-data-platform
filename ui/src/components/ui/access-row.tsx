import type { ReactNode } from "react";
import { IdCard, LoaderCircle, User, X } from "lucide-react";

import { nameOf, type Access, type AccessRole } from "@/lib/access";
import { plural } from "@/lib/values";
import { cn } from "@/lib/utils";
import { AccessRoleMenu } from "./access-role";
import { Button, IconButton } from "./button";
import { KindPicture, PersonPicture } from "./values";

/** A picture, a name and what is known about it, with what can be done beside it. `below` puts that on a line of its own on a phone. */
export function AccessLine({ picture, name, detail, below = false, children }: { picture: ReactNode; name: ReactNode; detail?: ReactNode; below?: boolean; children?: ReactNode }) {
  return (
    <div className={cn("flex min-w-0 items-center gap-x-2.5 gap-y-2 py-2", below ? "flex-wrap md:flex-nowrap" : "")}>
      {picture}
      <div className="min-w-0 flex-1 wrap-anywhere">
        <div>{name}</div>
        {detail && <div className="text-xs text-muted-foreground">{detail}</div>}
      </div>
      {children && <div className={cn("flex shrink-0 items-center gap-1.5", below && "max-md:w-full max-md:pl-10")}>{children}</div>}
    </div>
  );
}

const Picture = ({ a }: { a: Access }) =>
  a.kind === "person" ? <PersonPicture name={a.name} email={a.email ?? a.id} size="large" /> : <KindPicture icon={a.kind === "persona" ? IdCard : User} size="large" />;

const PLAIN: Record<Access["kind"], (a: Access) => string> = {
  person: (a) => (a.name ? (a.email ?? "") : "Has not set a name"),
  persona: (a) => (a.people === undefined ? "Persona" : plural(a.people, "person", "people")),
  guest: () => "Guest, has no account here",
  invited: () => "Invited, has not signed in",
};

interface Props {
  a: Access;
  roles: AccessRole[];
  canChange?: boolean;
  /** Something about it is being saved: "Saving…" */
  busy?: string;
  /** Why its role stays as it is. */
  fixed?: string;
  onRole: (role: string) => void;
  onRemove: () => void;
  /** Gives the thing to someone else, where it has an owner. */
  onHandOver?: () => void;
}

/** Who has access, and what they may do. What comes from somewhere else is changed there. */
export function AccessRow({ a, roles, canChange = false, busy, fixed, onRole, onRemove, onHandOver }: Props) {
  const role = roles.find((r) => r.value === a.role)?.label ?? a.role;
  const detail = `${a.owner ? "Owner. " : ""}${a.via ? `${role}, through ${a.via.what} ${a.via.name}` : PLAIN[a.kind](a)}`;
  return (
    <li data-access={a.id} className="border-b last:border-b-0">
      <AccessLine picture={<Picture a={a} />} name={<bdi>{nameOf(a)}</bdi>} detail={detail} below={Boolean(a.via) || (canChange && !a.owner)}>
        {a.via ? (
          <Button asChild variant="link" className="px-0 no-underline hover:underline md:px-1">
            <a href={a.via.href} aria-label={`Change it there, in ${a.via.name}`} onClick={follow(a.via.onOpen)}>Change it there</a>
          </Button>
        ) : (
          <Own {...{ a, role, roles, canChange, busy, fixed, onRole, onRemove, onHandOver }} />
        )}
      </AccessLine>
    </li>
  );
}

/** Opens inside the portal, unless the reader asked for a tab of its own. */
function follow(open?: () => void) {
  return (e: React.MouseEvent) => {
    if (!open || e.metaKey || e.ctrlKey || e.shiftKey) return;
    e.preventDefault();
    open();
  };
}

function Own({ a, role, roles, canChange, busy, fixed, onRole, onRemove, onHandOver }: Props & { role: string }) {
  if (a.owner) return canChange && onHandOver ? <Button type="button" variant="ghost" onClick={onHandOver}>Hand over…</Button> : <span>Owner</span>;
  if (!canChange) return <span>{role}</span>;
  if (busy) return <span role="status" className="flex h-control items-center gap-1.5 text-muted-foreground"><LoaderCircle aria-hidden className="size-4 motion-safe:animate-spin" />{busy}</span>;
  return (
    <>
      <AccessRoleMenu label={a.you ? "Your role" : `Role of ${nameOf(a)}`} roles={roles} value={a.role} onChange={onRole} fixed={fixed} className="max-md:flex-1 max-md:justify-between" />
      <IconButton label={a.you ? "Leave" : `Remove ${nameOf(a)}`} variant="ghost" data-access-remove onClick={onRemove}><X aria-hidden /></IconButton>
    </>
  );
}
