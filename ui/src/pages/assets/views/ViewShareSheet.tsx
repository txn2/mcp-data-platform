import { useState } from "react";
import { IdCard } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { useSharePersonas } from "@/api/portal/hooks";
import { useChangeViewShares, useViewShares, type ViewRow, type ViewShareChange } from "@/api/portal/hooks/viewList";
import type { ViewShare, ViewShareRequest } from "@/api/portal/hooks/views";
import type { SharePermission } from "@/api/portal/types";
import { recipientFrom, useRecipientSource } from "@/components/share/recipients";
import { AccessRoleMenu } from "@/components/ui/access-role";
import { AccessLine } from "@/components/ui/access-row";
import { Button } from "@/components/ui/button";
import { RadioField, SwitchField } from "@/components/ui/choice-field";
import { PickManyField } from "@/components/ui/picker";
import { LoadingRows, NotLoaded, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { KindPicture, PersonPicture } from "@/components/ui/values";
import type { PickItem } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { quoted } from "../parts/words";

const COPY = { placeholder: "Search people and personas", guestDetail: "Invite as a guest", footer: "Views can be shared only with people and personas in this portal." };
const ROLES = [
  { value: "viewer", label: "Can view", help: "Open the view." },
  { value: "editor", label: "Can edit", help: "Can also edit its name and filters." },
] as const;

type Kept = Record<string, SharePermission | "gone">;

const keyOf = (s: ViewShare) => (s.shared_with_persona ? `g:${s.shared_with_persona}` : `p:${s.shared_with_email}`);

function HasIt({ share, name, now, onChange }: { share: ViewShare; name: string; now: SharePermission | "gone"; onChange: (to: SharePermission | "gone") => void }) {
  const persona = share.shared_with_persona;
  const email = share.shared_with_email ?? "";
  if (now === "gone") {
    return (
      <li className="flex items-center gap-2 border-b py-2 last:border-b-0">
        <span className="min-w-0 flex-1 text-muted-foreground wrap-anywhere">{name} will lose access when you save.</span>
        <Button type="button" variant="outline" onClick={() => onChange(share.permission)}>Undo</Button>
      </li>
    );
  }
  return (
    <li className="border-b last:border-b-0">
      <AccessLine picture={persona ? <KindPicture icon={IdCard} size="large" /> : <PersonPicture name={name} email={email} size="large" />} name={<bdi className="font-semibold">{name}</bdi>} detail={persona ? "Persona" : name === email ? undefined : email}>
        <AccessRoleMenu label={`Permission for ${name}`} roles={[...ROLES]} value={now} quiet onChange={(v) => onChange(v as SharePermission)} remove={{ label: "Remove access", onSelect: () => onChange("gone") }} />
      </AccessLine>
    </li>
  );
}

function changeOf(shares: ViewShare[], kept: Kept, added: ViewShareRequest[], everyone: boolean): ViewShareChange {
  const all = shares.find((s) => s.everyone);
  const named = shares.filter((s) => !s.everyone);
  const changed = named.filter((s) => kept[s.id] && kept[s.id] !== "gone" && kept[s.id] !== s.permission);
  return {
    give: [
      ...added,
      ...changed.map((s) => ({ ...(s.shared_with_persona ? { shared_with_persona: s.shared_with_persona } : { shared_with_email: s.shared_with_email }), permission: kept[s.id] as SharePermission })),
      ...(everyone && !all ? [{ everyone: true, permission: "viewer" as const }] : []),
    ],
    end: [...named.filter((s) => kept[s.id] === "gone").map((s) => s.id), ...(all && !everyone ? [all.id] : [])],
  };
}

type Named = (s: ViewShare) => string;

/** What everyone is called who has access: a persona by its own name, a person by theirs. */
function useShareNames(shares: ViewShare[], personas: { name: string; display_name?: string }[]): Named {
  const names = useNames(shares.map((s) => s.shared_with_email ?? "").filter(Boolean));
  return ({ shared_with_persona: persona, shared_with_email: email = "" }) => {
    if (persona) return personas.find((p) => p.name === persona)?.display_name || persona;
    return names[email.toLowerCase()] || email;
  };
}

/** Everyone who can open it now, and what each may do. */
function HaveIt({ read, nameOf, kept, all, onKept }: { read: ReturnType<typeof useViewShares>; nameOf: Named; kept: Kept; all: boolean; onKept: (kept: Kept) => void }) {
  const named = (read.data ?? []).filter((s) => !s.everyone);
  return (
    <section className="grid gap-1">
      <h3 className="font-semibold">People with access</h3>
      {read.isPending && <LoadingRows rows={2} />}
      {read.isError && <NotLoaded small what="The access list" onRetry={() => void read.refetch()} />}
      {read.data && named.length === 0 && <p className="text-muted-foreground">{all ? "Everyone signed in." : "Only you."}</p>}
      {named.length > 0 && <ul aria-label="People with access">{named.map((s) => <HasIt key={s.id} share={s} name={nameOf(s)} now={kept[s.id] ?? s.permission} onChange={(v) => onKept({ ...kept, [s.id]: v })} />)}</ul>}
    </section>
  );
}

/** The personas of the people who work here, not of those outside. */
const useOwnPersonas = () => (useSharePersonas().data?.personas ?? []).filter((p) => !p.external);

/** Who can open a view, and what they can do with it. */
export function ViewShareSheet({ view, onClose }: { view: ViewRow; onClose: () => void }) {
  const read = useViewShares(view.id);
  const save = useChangeViewShares(view.id);
  const shares = read.data ?? [];
  const personas = useOwnPersonas();
  const nameOf = useShareNames(shares, personas);
  const [chosen, setChosen] = useState<PickItem[]>([]);
  const [permission, setPermission] = useState<SharePermission>("viewer");
  const [kept, setKept] = useState<Kept>({});
  const [everyone, setEveryone] = useState<boolean | null>(null);
  const source = useRecipientSource(personas, COPY, { hides: new Set([...shares.map(keyOf), `p:${view.owner_email}`]) });
  const all = everyone ?? shares.some((s) => s.everyone);
  const to = chosen.map((i) => recipientFrom(i, personas));
  const change = changeOf(shares, kept, to.map((r) => ({ ...(r.persona ? { shared_with_persona: r.persona } : { shared_with_email: r.email }), permission })), all);
  const nothing = change.give.length + change.end.length === 0;
  const send = () => save.mutate(change, { onSuccess: () => { toast({ text: `Access to ${quoted(view.name)} saved` }); onClose(); } });
  return (
    <Sheet
      open
      onClose={onClose}
      kind="small"
      title="Share view"
      about={quoted(view.name)}
      dirty={!nothing}
      busy={save.isPending}
      failure={save.error && !save.isPending && <Note tone="error">{save.error.message}</Note>}
      onSubmit={send}
      footer={<><Button type="button" variant="outline" disabled={save.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={save.isPending && "Saving…"} reason={nothing ? "No changes to save" : undefined}>Save</Button></>}
    >
      <PickManyField label="Give access to" source={source} known={chosen} value={chosen.map((i) => i.id)} onChange={(_, items) => setChosen(items)} />
      {to.length > 0 && <RadioField required label="Permission" value={permission} onChange={setPermission} options={[...ROLES]} />}
      <HaveIt read={read} nameOf={nameOf} kept={kept} all={all} onKept={setKept} />
      <SwitchField label="Everyone signed in can open this view" value={all} onChange={setEveryone} reason={read.data ? undefined : "The access list is still loading."} />
      <p className="text-muted-foreground">Sharing a view does not share its assets. Each person sees only the assets they have access to.</p>
    </Sheet>
  );
}
