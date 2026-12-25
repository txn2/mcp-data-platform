import { useState } from "react";
import { IdCard, Link, Users } from "lucide-react";

import type { WhoCanOpen } from "@/api/portal/hooks/whoCanOpen";
import { useNames } from "@/api/portal/hooks/names";
import { AccessLine } from "@/components/ui/access-row";
import { Button } from "@/components/ui/button";
import { Sheet } from "@/components/ui/sheet";
import { KindPicture, PersonPicture } from "@/components/ui/values";
import { plural } from "@/lib/values";

const others = (who: WhoCanOpen) => Math.max(0, who.people.filter((p) => !p.owner).length);

const joined = (parts: string[]) => parts.join(", ").replace(/, ([^,]*)$/, " and $1");

/** Everybody it is shared with, in numbers. */
function sayOthers(who: WhoCanOpen): string[] {
  const people = who.named ? others(who) : Math.max(0, who.total - 1);
  return [...(people > 0 ? [plural(people, "other person", "other people")] : []), ...(who.personas.length > 0 ? [plural(who.personas.length, "persona")] : [])];
}

/** Who can open a thing, in a few words: "5 people and anyone with the link". */
export function sayWho(who: WhoCanOpen, mine: boolean): string {
  const [owner, link] = [mine ? "You" : "The owner", who.link ? ["anyone with the link"] : []];
  if (who.everyone) return ["Everyone who signs in", ...link].join(", and ");
  if (!who.counted) return ["You, and other people it is shared with", ...link].join(", and ");
  const parts = sayOthers(who);
  if (parts.length) return `${owner}, ${joined([...parts, ...link])}`;
  return link.length ? `${owner}, and ${link[0]}` : `Only ${owner.toLowerCase()}`;
}

/** Who else can open it, for a sentence about them: "5 people and anyone with the link". */
export function sayReach(who: WhoCanOpen, mine: boolean): string {
  const said = sayWho(who, mine).replace(/^(You|The owner), (and )?/, "");
  return said.charAt(0).toUpperCase() + said.slice(1);
}

/** Whether anybody besides its owner can open it. */
export const reachesOthers = (who?: WhoCanOpen) => Boolean(who && (who.everyone || who.link || !who.counted || others(who) > 0 || who.personas.length > 0));

/** Who can open it, and by name on asking, for a reader who may know. */
export function WhoHas({ who, mine, noun }: { who: WhoCanOpen; mine: boolean; noun: string }) {
  const [open, setOpen] = useState(false);
  const several = who.named && (others(who) > 0 || who.personas.length > 0 || who.everyone || who.link);
  return (
    <>
      {sayWho(who, mine)}
      {several && <Button type="button" variant="link" className="block px-0 md:h-6" onClick={() => setOpen(true)}>Show who</Button>}
      {open && <WhoSheet who={who} noun={noun} onClose={() => setOpen(false)} />}
    </>
  );
}

function WhoSheet({ who, noun, onClose }: { who: WhoCanOpen; noun: string; onClose: () => void }) {
  const names = useNames(who.people.map((p) => p.email));
  const missing = who.total - who.people.length;
  return (
    <Sheet open onClose={onClose} kind="small" dirty={false} title={`Who can open this ${noun}`} footer={<Button type="button" onClick={onClose}>Close</Button>}>
      <ul className="divide-y">
        {who.everyone && <li><AccessLine picture={<KindPicture icon={Users} size="large" />} name="Everyone who signs in" /></li>}
        {who.link && <li><AccessLine picture={<KindPicture icon={Link} size="large" />} name="Anyone with the link" detail="Also without signing in" /></li>}
        {who.personas.map((p) => <li key={p.name}><AccessLine picture={<KindPicture icon={IdCard} size="large" />} name={<bdi>{p.name}</bdi>} detail={p.people === undefined ? "Persona" : `Persona · ${plural(p.people, "person", "people")}`} /></li>)}
        {who.people.map((p) => {
          const name = names[p.email.toLowerCase()];
          return <li key={p.email}><AccessLine picture={<PersonPicture name={name ?? ""} email={p.email} size="large" />} name={<bdi>{name ?? p.email}</bdi>} detail={[name && p.email, ...p.why].filter(Boolean).join(" · ")} /></li>;
        })}
      </ul>
      {missing > 0 && !who.everyone && <p className="text-muted-foreground">And {plural(missing, "more person", "more people")}.</p>}
    </Sheet>
  );
}
