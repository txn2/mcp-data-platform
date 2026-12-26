import { CircleX, Copy } from "lucide-react";

import type { UndoTicket } from "@/api/changes";
import { useShareSite, type SharedItem, type ShareWith } from "@/api/sites/access";
import { useSiteDone } from "@/api/sites/base";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { copyLink } from "@/lib/copyLink";
import { listed } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import type { DialogProps } from "../frame/dialogs";
import { bareAddress, wordsOf, quoted } from "../words";

export interface Sent {
  asked: ShareWith;
  items: SharedItem[];
  undo?: UndoTicket;
  names: Map<string, string>;
}

/** Who has access now, who has not and why, and the link to send them. */
export function SharedResult({ site, asked, items, undo, names, onClose, onAgain }: Omit<DialogProps, "asked"> & Sent & { onAgain: (sent: Sent) => void }) {
  const share = useShareSite(site.name);
  const done = useSiteDone(site.name);
  const bad = items.filter((i) => !i.ok);
  const good = items.filter((i) => i.ok);
  const nameOf: NameOf = (i) => names.get(i.kind === "persona" ? `persona:${i.id}` : i.id) ?? i.id;
  const said = `Shared with ${good.length === 1 ? nameOf(good[0]!) : good.length}`;
  const some = bad.length > 0;
  const close = () => {
    onClose();
    if (good.length > 0) done(said, undo);
  };
  const idsOf = (kind: SharedItem["kind"]) => bad.filter((i) => i.kind === kind).map((i) => i.id);
  const again = () =>
    share.mutate({ ...asked, emails: idsOf("person"), personas: idsOf("persona") }, {
      onSuccess: (now) => onAgain({ asked, items: [...good, ...now.items], undo: undefined, names }),
    });
  return (
    <Sheet
      open
      kind="small"
      onClose={close}
      title={some ? `Shared with ${good.length} of ${items.length}` : said}
      about={quoted(site.name)}
      busy={share.isPending}
      failure={share.error && <Note tone="error" title="The site could not be shared">{wordsOf(share.error)}</Note>}
      footer={some ? <><Button type="button" variant="outline" disabled={share.isPending} onClick={close}>Close</Button><Button type="button" busy={share.isPending && "Sharing…"} onClick={again}>Try again</Button></> : <Button type="button" onClick={close}>Done</Button>}
    >
      {some && <Refused items={bad} nameOf={nameOf} />}
      {good.length > 0 && <Good items={good} nameOf={nameOf} can={sayCan(asked)} address={site.addresses[asked.environments[0] ?? site.environments[0]!.name]} />}
    </Sheet>
  );
}

const sayCan = ({ level, environments }: ShareWith) => (level === "manage" ? "can manage the site" : `can open ${listed(environments)}`);

type NameOf = (item: SharedItem) => string;

const Refused = ({ items, nameOf }: { items: SharedItem[]; nameOf: NameOf }) => (
  <section className="grid gap-1">
    <h3 className="font-semibold">{plural(items.length, "person has", "people have")} no access yet</h3>
    <ul>{items.map((i) => <li key={i.id} className="flex items-start gap-2 border-b py-1.5 last:border-b-0"><CircleX aria-hidden className="mt-0.5 size-3.75 shrink-0 text-destructive" /><span className="min-w-0 wrap-anywhere">{nameOf(i)}<span className="block text-muted-foreground">{i.error}</span></span></li>)}</ul>
  </section>
);

/** Who got the email: nobody, everybody, or all but the ones named. A team is not written to. */
function sayTold(items: SharedItem[], nameOf: NameOf): string {
  const asked = items.filter((i) => i.kind !== "team");
  const not = asked.filter((i) => !i.told);
  if (not.length === asked.length) return "The email could not be sent. Copy the link and send it yourself.";
  const sent = asked.length - not.length === 1 ? "An email with the link was sent." : "Emails with the link were sent.";
  return not.length > 0 ? `${sent} No email could be sent to ${listed(not.map(nameOf))}. Copy the link and send it yourself.` : sent;
}

function Good({ items, nameOf, can, address }: { items: SharedItem[]; nameOf: NameOf; can: string; address?: string }) {
  const fresh = items.filter((i) => i.not_signed_in);
  const rest = items.filter((i) => !i.not_signed_in);
  return (
    <>
      {rest.length > 0 && <p className="wrap-anywhere">{rest.length === 1 ? nameOf(rest[0]!) : plural(rest.length, "person", "people")} {can}.</p>}
      {fresh.length > 0 && (
        <section className="grid gap-1">
          <h3 className="font-semibold">{plural(fresh.length, "person has", "people have")} not signed in yet</h3>
          <ul>{fresh.map((i) => <li key={i.id} className="border-b py-1.5 wrap-anywhere last:border-b-0">{i.id}</li>)}</ul>
          <p className="text-muted-foreground">{fresh.length === 1 ? "This person gets access at the first sign-in with this address." : "They get access at the first sign-in with these addresses."} Check the spelling.</p>
        </section>
      )}
      <p className="wrap-anywhere">{sayTold(items, nameOf)}</p>
      {address && <div className="flex flex-wrap items-center gap-2"><span className="min-w-0 flex-1 wrap-anywhere">{bareAddress(address)}</span><Button type="button" variant="outline" onClick={() => copyLink(address)}><Copy aria-hidden />Copy link</Button></div>}
    </>
  );
}
