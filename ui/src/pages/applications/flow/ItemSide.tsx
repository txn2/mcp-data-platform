import type { ReactNode } from "react";
import { X } from "lucide-react";

import { Button, IconButton } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { relatedTo, type AppFlow, type Item } from "./items";

export interface ItemDoing {
  pathOf: (id: string) => string;
  go: (path: string) => void;
  onSelect: (id: string | undefined) => void;
}

const Section = ({ title, children }: { title: string; children: ReactNode }) => <section aria-label={title}><h3 className="mt-4 mb-1 font-semibold">{title}</h3><ul>{children}</ul></section>;

/** Something that can be selected in the drawing. */
function Row({ item: { id, name, icon: Icon }, onSelect }: { item: Item; onSelect: ItemDoing["onSelect"] }) {
  return <li><Button type="button" variant="ghost" wrap className="-ml-2 w-[calc(100%+1rem)] justify-start px-2 text-left font-normal" onClick={() => onSelect(id)}><Icon aria-hidden className="text-muted-foreground" />{name}</Button></li>;
}

/** What is known about the selected item, and the way to it. */
export function ItemFacts({ item, flow, pathOf, go, onSelect }: { item: Item; /** With nothing put together. */ flow: AppFlow } & ItemDoing) {
  const { members, problem, does, kind, word } = item;
  const path = members.length ? "" : pathOf(item.id);
  const related = relatedTo(flow, members.length ? members.map((m) => m.id) : [item.id]);
  return (
    <>
      <p className="text-muted-foreground">{[item.under, item.versions].filter(Boolean).join(". ")}</p>
      {problem && <Note tone="error" title={problem.word} className="mt-2.5">{problem.text}</Note>}
      {does && <p className="mt-2 wrap-anywhere">{does}</p>}
      {path && <div className="mt-3"><Button type="button" variant="outline" onClick={() => go(path)}>{kind === "script" ? "Open flow" : `Open the ${word.toLowerCase()}`}</Button></div>}
      {members.length > 0 && <Section title="Automations">{members.map((m) => <li key={m.id} className="py-1">{pathOf(m.id) ? <ItemLink icon={m.icon} name={m.name} href={inBase(pathOf(m.id))} onOpen={() => go(pathOf(m.id))} /> : m.name}</li>)}</Section>}
      {related.map(({ title, items }) => <Section key={title} title={title}>{items.map((i) => <Row key={i.id} item={i} onSelect={onSelect} />)}</Section>)}
    </>
  );
}

export function ItemSide(props: { item: Item; flow: AppFlow } & ItemDoing) {
  const { item, onSelect } = props;
  const close = () => {
    onSelect(undefined);
    document.getElementById(`item-${item.id}`)?.focus();
  };
  return (
    <>
      <div className="flex items-start gap-2"><h2 className="min-w-0 flex-1 text-base font-semibold wrap-anywhere">{item.name}</h2><IconButton label="Close the details" className="-my-1" onClick={close}><X aria-hidden /></IconButton></div>
      <ItemFacts {...props} />
    </>
  );
}
