import { Bot, MessageSquare, User } from "lucide-react";

import { useProducers, type ProducedTargetKind, type Producer } from "@/api/portal/hooks/producers";
import { Person } from "@/components/patterns/Person";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { ItemLink, When } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { plural, sayDate } from "@/lib/values";
import { mySessionPath } from "@/pages/activity/routes";
import { FactCard } from "./FactCard";
import { Few } from "./Few";

interface Props {
  kind: ProducedTargetKind;
  id: string;
  /** "asset", "file" */
  noun: string;
  mine: boolean;
  /** The address of whose it is. */
  owner: string;
  /** Read by an administrator, whose links go to the pages of everybody. */
  admin: boolean;
  /** When it was made, said where nothing else is known. Left out, there is no card then. */
  madeAt?: string;
  onNavigate: (path: string) => void;
}

const ICONS = { script: Bot, session: MessageSquare, person: User };

/** The automations, conversations and people that made it and changed it. */
export function ProducersCard(props: Props) {
  const read = useProducers(props.kind, props.id);
  const all = read.data?.data;
  if (all?.length === 0 && !props.madeAt) return null;
  return (
    <FactCard title="Created by">
      {read.isError && <NotLoaded small what="Who created it" onRetry={() => void read.refetch()} />}
      {read.isPending && <LoadingRows rows={2} />}
      {all && <Listed {...props} all={all} />}
    </FactCard>
  );
}

function Listed({ all, ...props }: Props & { all: Producer[] }) {
  if (all.length === 0) return <p>{props.mine ? "You" : <Person email={props.owner} />}, <span className="text-muted-foreground"><When at={props.madeAt!} /></span></p>;
  return <Few of={all} keyOf={(p) => `${p.kind} ${p.id}`} label="Created by">{(p) => <OneProducer {...props} producer={p} />}</Few>;
}

function pathOf({ kind, id, exists }: Producer, { admin, mine }: Props): string {
  if (!exists) return "";
  if (kind === "script") return `${admin ? "/admin" : ""}/automations/${encodeURIComponent(id)}`;
  if (kind === "session") return admin ? `/admin/sessions/${encodeURIComponent(id)}` : mine ? mySessionPath(id) : "";
  return "";
}

function nameOfProducer({ kind, first_write_at, label }: Producer): string {
  if (kind === "session") return `Session of ${sayDate(new Date(first_write_at))}`;
  return label || "An automation without a name";
}

function Did({ producer: p, noun, mine, owner }: Props & { producer: Producer }) {
  if (p.kind === "script" && !p.exists) return <>Automation. It was deleted, so this {noun} is no longer updated.</>;
  const saved = p.write_count > 1 && ` and saved ${plural(p.write_count, "version")}, last`;
  return (
    <>
      {p.kind === "script" && "Automation. "}
      {p.kind === "session" && <>{mine ? "You" : <Person email={owner} />} and an assistant. </>}
      {p.created ? "Created it" : "Changed it"}{saved} <When at={p.last_write_at} />
    </>
  );
}

function OneProducer(props: Props & { producer: Producer }) {
  const { producer: p, onNavigate } = props;
  const Icon = ICONS[p.kind];
  const path = pathOf(p, props);
  const name = nameOfProducer(p);
  return (
    <div className="py-1.5">
      {path ? <ItemLink icon={Icon} name={name} href={inBase(path)} onOpen={() => onNavigate(path)} /> : <span className="flex items-center gap-2"><Icon aria-hidden className="size-4 shrink-0 text-muted-foreground" />{p.kind === "person" ? <Person email={p.label || p.id} /> : name}</span>}
      <p className="pl-6 text-xs text-muted-foreground"><Did {...props} /></p>
    </div>
  );
}
