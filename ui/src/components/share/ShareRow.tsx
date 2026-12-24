import type { ReactNode } from "react";
import { IdCard, LoaderCircle, User } from "lucide-react";

import type { SharePersona } from "@/api/portal/hooks";
import type { Share, SharePermission } from "@/api/portal/types";
import { AccessRoleMenu } from "@/components/ui/access-role";
import { AccessLine } from "@/components/ui/access-row";
import { KindPicture, PersonPicture } from "@/components/ui/values";
import { plural } from "@/lib/values";
import { useAuthStore } from "@/stores/auth";
import { accessEnds, recipientKey, recipientOf, roleLabel, SHARE_ROLES } from "./model";
import { usePerson } from "./usePerson";

/** Who reads the list: whether as an editor, and who owns the item. */
export interface Reader {
  owner: string;
  /** Changes nobody, and removes only whom they added (#2940). */
  editor: boolean;
}

export interface RowActions {
  onRole: (share: Share, permission: SharePermission, name: string) => void;
  onRemove: (share: Share, name: string) => void;
}

interface RowProps extends RowActions {
  share: Share;
  by: Reader;
  now: number;
  /** A change to it is being saved. */
  busy: boolean;
}

const useIsYou = (email: string) => useAuthStore((st) => st.user?.email?.toLowerCase()) === email.toLowerCase() && email !== "";

/** useAddedBy names who added a person or persona: always to an editor, and to the owner when it was not them (#2940). */
function useAddedBy(share: Share, by: Reader): string {
  const who = share.created_by.includes("@") ? share.created_by : "";
  const you = useIsYou(who);
  const name = usePerson(you ? "" : who).name || who;
  if (!who || (!by.editor && (you || who.toLowerCase() === by.owner.toLowerCase()))) return "";
  return `Added by ${you ? "you" : name}`;
}

function Line({ id, picture, name, detail, children }: { id?: string; picture: ReactNode; name: string; detail: string; children: ReactNode }) {
  return (
    <li data-testid="access-row" data-access={id}>
      <AccessLine picture={picture} name={<bdi className="font-semibold">{name}</bdi>} detail={detail}>{children}</AccessLine>
    </li>
  );
}

export function OwnerRow({ email, you }: { email: string; you: boolean }) {
  const { name } = usePerson(email);
  return (
    <Line picture={<PersonPicture name={name} email={email} size="large" />} name={`${name || email}${you ? " (you)" : ""}`} detail={name ? email : ""}>
      <span className="px-3 text-muted-foreground">Owner</span>
    </Line>
  );
}

export function GrantRow({ personas, ...row }: RowProps & { personas: SharePersona[] }) {
  return row.share.shared_with_persona ? <PersonaRow {...row} personas={personas} /> : <PersonRow {...row} />;
}

const said = (...parts: string[]) => parts.filter(Boolean).join(" · ");

function PersonRow(row: RowProps) {
  const { share, by, now } = row;
  const email = recipientOf(share);
  const { name, guest, invited } = usePerson(share.shared_with_email ?? "");
  const added = useAddedBy(share, by);
  const you = useIsYou(email);
  const what = guest ? "Guest, no account" : said(name ? email : "No name set", invited ? "Invited, has not signed in yet" : "");
  return (
    <Line
      id={recipientKey(share)}
      picture={guest ? <KindPicture icon={User} size="large" /> : <PersonPicture name={name} email={email} size="large" />}
      name={`${name || email}${you ? " (you)" : ""}`}
      detail={said(what, added, accessEnds(share.expires_at, now))}
    >
      <Role {...row} name={name || email} you={you} fixed={guest ? "Needs an account first." : undefined} />
    </Line>
  );
}

function PersonaRow({ personas, ...row }: RowProps & { personas: SharePersona[] }) {
  const { share, by, now } = row;
  const added = useAddedBy(share, by);
  const p = personas.find((x) => x.name === share.shared_with_persona);
  const name = p?.display_name || share.shared_with_persona || "";
  const size = p?.member_count === undefined ? "Persona" : `Persona · ${plural(p.member_count, "person", "people")}`;
  return (
    <Line id={recipientKey(share)} picture={<KindPicture icon={IdCard} size="large" />} name={name} detail={said(size, added, accessEnds(share.expires_at, now))}>
      <Role {...row} name={name} />
    </Line>
  );
}

/** Role is what one grant can do, changed at once, and its removal. */
function Role({ share, by, busy, name, you = false, fixed, onRole, onRemove }: RowProps & { name: string; you?: boolean; fixed?: string }) {
  if (busy) return <span role="status" className="flex h-control items-center gap-1.5 text-muted-foreground"><LoaderCircle aria-hidden className="size-4 motion-safe:animate-spin" />Saving…</span>;
  if (you || (by.editor && !share.mine)) return <span className="px-3 text-muted-foreground">{roleLabel(share.permission)}</span>;
  return (
    <AccessRoleMenu
      label={`What ${name} can do`}
      roles={by.editor ? SHARE_ROLES.filter((r) => r.value === share.permission) : SHARE_ROLES}
      value={share.permission}
      fixed={fixed}
      quiet
      onChange={(v) => onRole(share, v as SharePermission, name)}
      remove={{ label: "Remove access", onSelect: () => onRemove(share, name) }}
    />
  );
}
