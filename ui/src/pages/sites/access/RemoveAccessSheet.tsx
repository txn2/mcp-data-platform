import type { ReactNode } from "react";

import { targetOf, useAccessLoss, useRemoveAccess, type AccessEntry, type AccessLoss } from "@/api/sites/access";
import { useSiteDone } from "@/api/sites/base";
import type { Site } from "@/api/sites/site";
import { Loading, LoadingRows, NotLoaded } from "@/components/ui/say";
import { AskSheet } from "@/pages/projects/frame/AskSheet";
import { listed } from "@/lib/peopleWords";
import { plural } from "@/lib/values";
import { useNameOf } from "../frame/SiteHead";
import { asSentence, wordsOf } from "../words";
import { entryName, lowered, sayStill, sayWhy, together } from "./accessWords";
import { usePersonaName } from "./usePersonaName";

interface Asks {
  title: string;
  act: string;
  done: string;
}
function wordsFor(e: AccessEntry, name: string, mine: boolean): Asks {
  if (e.kind === "organization") return { title: "Remove access for the organization?", act: "Remove access", done: "Access for the organization removed" };
  if (mine) return { title: "Remove your own access?", act: "Remove my access", done: "Your access was removed" };
  return { title: `Remove access for ${name}?`, act: "Remove access", done: `Access for ${name} removed` };
}

/** Says who can no longer do what, before the access is taken away. */
export function RemoveAccessSheet({ site, entry: e, onClose }: { site: Site; entry: AccessEntry; onClose: () => void }) {
  const loss = useAccessLoss(site.name, e);
  const remove = useRemoveAccess(site.name);
  const done = useSiteDone(site.name);
  const person = useNameOf(e.email);
  const personaName = usePersonaName();
  const name = entryName(e, person, personaName);
  const mine = person === "you";
  const words = wordsFor(e, name, mine);
  const act = () => remove.mutate(targetOf(e), { onSuccess: ({ undo }) => { onClose(); done(words.done, undo); } });
  let said: ReactNode = <Loading label="Checking who will lose access"><LoadingRows rows={2} /></Loading>;
  if (loss.isError) said = <NotLoaded small what="The list of people who will lose access" still="You can still remove the access." onRetry={() => void loss.refetch()} />;
  if (loss.data) said = <Loss site={site} entry={e} name={asSentence(name)} loss={loss.data} personaName={personaName} />;
  return (
    <AskSheet title={words.title} act={words.act} no="Cancel" danger busy={remove.isPending && "Removing…"} failure={remove.error && `The access could not be removed. ${wordsOf(remove.error)}`} onClose={onClose} onAct={act}>
      {said}
      {mine && <p>Only <OwnerName email={site.owner_email} /> or an administrator can restore it.</p>}
    </AskSheet>
  );
}

const OwnerName = ({ email }: { email: string }) => <bdi>{useNameOf(email)}</bdi>;

interface LossProps { site: Site; entry: AccessEntry; name: string; loss: AccessLoss; personaName: (id: string) => string }

const Loss = (p: LossProps) => (p.entry.email ? <OnePerson {...p} /> : <Many entry={p.entry} loss={p.loss} />);

/** What goes: "open dev and stage". */
const sayLost = (e: AccessEntry, loss: AccessLoss, manage: string) => (e.level === "manage" ? manage : `open ${listed(loss.environments.length ? loss.environments : e.environments)}`);

function OnePerson({ site, entry: e, name, loss, personaName }: LossProps) {
  const ways = loss.reasons ?? [];
  if (ways.length === 0) return <p>{name} will no longer be able to {sayLost(e, loss, "open or manage this site")}.</p>;
  const left = together(ways, site.environments.map((x) => x.name));
  const why = name === "You" ? "" : `, because this person ${listed(ways.map((w) => lowered(sayWhy(w, personaName))))}`;
  const same = left.level === "manage" || (e.level === "view" && loss.environments.length === 0);
  return <p>{same ? `${name} can still ${sayStill(left)}` : `${name} will no longer be able to ${sayLost(e, loss, "manage this site")}, but can still ${sayStill(left)}`}{why}.</p>;
}

function Many({ entry: e, loss }: { entry: AccessEntry; loss: AccessLoss }) {
  if (loss.lose === 0) return <p>No one loses access, because everyone also has it in another way.</p>;
  return (
    <>
      <p>{plural(loss.lose, "person", "people")} will no longer be able to {sayLost(e, loss, "open or manage this site")}.</p>
      {loss.keep > 0 && <p>{plural(loss.keep, "other person keeps", "other people keep")} access, because {loss.keep === 1 ? "this person has" : "they have"} access in another way as well.</p>}
    </>
  );
}
