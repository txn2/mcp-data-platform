import { useState } from "react";
import { IdCard, Link, Users } from "lucide-react";

import { useNames } from "@/api/portal/hooks/names";
import { useWhoCanOpen, type OpenKind, type WhoCanOpen } from "@/api/portal/hooks/whoCanOpen";
import { SearchInput } from "@/components/patterns/SearchInput";
import { AccessLine } from "@/components/ui/access-row";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { KindPicture, PersonPicture } from "@/components/ui/values";
import { copyLink } from "@/lib/copyLink";
import { plural } from "@/lib/values";
import { CardAct, FactCard } from "./FactCard";
import { Few } from "./Few";

interface Props {
  kind: OpenKind;
  id: string;
  noun: string;
  mine: boolean;
  onShare?: () => void;
  /** Where its public page is, for whoever may give it on. */
  publicPage?: string;
}

const SEARCHED_FROM = 10;

/** Who can open it, by name for those who may know. */
export function WhoCard({ kind, id, noun, mine, onShare, publicPage }: Props) {
  const read = useWhoCanOpen(kind, id);
  const others = read.data ? read.data.people.filter((p) => !p.owner).length + read.data.personas.length : 0;
  return (
    <FactCard title="Who can open it" count={others || undefined} action={onShare && <CardAct about={`this ${noun}`} onClick={onShare}>Share…</CardAct>}>
      {read.isError && <NotLoaded small what="Who can open it" onRetry={() => void read.refetch()} />}
      {read.isPending && <LoadingRows rows={3} />}
      {read.data && <Listed who={read.data} noun={noun} mine={mine} publicPage={publicPage} />}
    </FactCard>
  );
}

interface Row {
  id: string;
  said: string;
  line: React.ReactNode;
}

function rowsOf(who: WhoCanOpen, names: Record<string, string | undefined>, publicPage?: string): Row[] {
  const people = who.people.map((p) => {
    const name = names[p.email.toLowerCase()];
    return { id: p.email, said: `${name ?? ""} ${p.email}`, line: <AccessLine picture={<PersonPicture name={name ?? ""} email={p.email} size="large" />} name={<bdi>{name ?? p.email}</bdi>} detail={p.why.join(", ")} /> };
  });
  const personas = who.personas.map((p) => ({
    id: `persona ${p.name}`,
    said: p.name,
    line: <AccessLine picture={<KindPicture icon={IdCard} size="large" />} name={<bdi>{p.name}</bdi>} detail={p.people === undefined ? "Everyone with this persona" : `Everyone with this persona, ${plural(p.people, "person", "people")}`} />,
  }));
  const open: Row[] = [
    ...(who.everyone ? [{ id: "everyone", said: "everyone", line: <AccessLine picture={<KindPicture icon={Users} size="large" />} name="Everyone who signs in" /> }] : []),
    ...(who.link ? [{ id: "link", said: "link", line: <AccessLine picture={<KindPicture icon={Link} size="large" />} name="Anyone with the public link" detail="Also without signing in">{publicPage && <CardAct about="the public link" onClick={() => copyLink(publicPage)}>Copy</CardAct>}</AccessLine> }] : []),
  ];
  return [...open, ...people, ...personas];
}

function Listed({ who, noun, mine, publicPage }: { who: WhoCanOpen; noun: string; mine: boolean; publicPage?: string }) {
  const [find, setFind] = useState("");
  const names = useNames(who.people.map((p) => p.email));
  if (!who.named) {
    const more = who.counted ? `${plural(Math.max(0, who.total - 1), "other person", "other people")} can open it.` : "Its owner decides who can open it.";
    return <p className="text-muted-foreground">You can open this {noun}. {more}{who.link && " Anyone with the public link can open it too."}</p>;
  }
  const rows = rowsOf(who, names, publicPage);
  const word = find.trim().toLowerCase();
  const found = rows.filter((r) => r.said.toLowerCase().includes(word));
  const more = who.total - who.people.length;
  return (
    <>
      {rows.length > SEARCHED_FROM && <SearchInput value={find} onChange={(e) => setFind(e.target.value)} aria-label="Search people and personas" placeholder="Search people and personas" />}
      {found.length === 0 && <p className="text-muted-foreground">Nobody here fits “{find.trim()}”.</p>}
      <Few key={word} of={found} keyOf={(r) => r.id} label="Who can open it">{(r) => r.line}</Few>
      {more > 0 && !who.everyone && <p className="text-muted-foreground">And {plural(more, "more person", "more people")}.</p>}
      {rows.length === 1 && <p className="text-muted-foreground">{mine ? "Not shared with anyone." : "It is not shared with anyone else."} Administrators can also open it.</p>}
    </>
  );
}
