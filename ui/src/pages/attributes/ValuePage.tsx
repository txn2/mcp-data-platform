import { useState } from "react";
import { Ban, Link, Lock, Replace, Search } from "lucide-react";

import { ApiError } from "@/api/portal/client";
import { useAttributeGroups, type AttributeDefinition, type AttributeGroup } from "@/api/portal/hooks/attributes";
import { useValueWork, type FoundWork, type WorkAsked } from "@/api/portal/hooks/attributeWork";
import { formatDay } from "@/components/attributes/attributeFormat";
import { findAttribute } from "@/components/attributes/attributeTerms";
import { PageTitle } from "@/components/patterns/PageTitle";
import { PersonName } from "@/components/patterns/Person";
import { ActionMenu } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { useIsMobile } from "@/hooks/useIsMobile";
import { copyLink } from "@/lib/copyLink";
import { usePlaceName } from "@/lib/goBack";
import { cn } from "@/lib/utils";
import { plural } from "@/lib/values";
import { LinkTo } from "@/pages/projects/parts";
import type { Navigate } from "@/pages/projects/words";
import { useAuthStore } from "@/stores/auth";
import { ChooseValue } from "./ChooseValue";
import { inSentence, NO_LOOK, ORDER, readLook, readValue, writeLook, type Look } from "./valueAddress";
import { ValueSection } from "./ValueSection";
import { ValueTools } from "./ValueTools";

/** What the page is about: an attribute and one value of it. */
interface Named {
  /** "Billing code" */
  label: string;
  /** "billing code" */
  noun: string;
  text: string;
  group?: AttributeGroup;
  attribute?: AttributeDefinition;
}

const FEW = 10;
const FEW_PHONE = 5;

/** A choice and a day are said as people read them, also before the list has come. */
function wordsOf(text: string, typed: string, attribute?: AttributeDefinition): string {
  if (attribute?.type === "date") return formatDay(text);
  return (text === typed && attribute?.options?.find((o) => o.key === typed)?.label) || text;
}

function named(route: string, groups: AttributeGroup[] | undefined, work: FoundWork | undefined): Named {
  const { ref, typed } = readValue(route);
  const found = findAttribute(groups ?? [], ref);
  const looked = work?.values[0];
  const label = found?.attribute.label || looked?.label || "Attribute";
  return { label, noun: inSentence(label), text: wordsOf(looked?.text || typed, typed, found?.attribute), ...found };
}

function NotYet({ work }: { work: ReturnType<typeof useValueWork> }) {
  if (work.isPending) return <Card className="px-3.5 py-3"><LoadingRows rows={8} /></Card>;
  return work.isLoadingError && <NotLoaded what="This list" still="Nothing has changed." onRetry={() => void work.refetch()} />;
}

const isGone = (e: Error | null) => e instanceof ApiError && [400, 403, 404].includes(e.status);

/** Everything the reader can open that has one value of an attribute, or is in a project with it (#3330). */
export function ValuePage({ route, location, onNavigate }: { route: string; location: string; onNavigate: Navigate }) {
  const look = readLook(location);
  const phone = useIsMobile();
  const [choosing, setChoosing] = useState(false);
  const { ref, term } = readValue(route);
  const asked: WorkAsked = { term, ...look };
  const work = useValueWork(asked, phone ? FEW_PHONE : FEW);
  const groups = useAttributeGroups(undefined);
  const value = named(route, groups.data, work.data);
  usePlaceName(value.text);
  const onLook = (more: Partial<Look>) => onNavigate(writeLook(route, { ...look, ...more }), { replace: true });
  if (isGone(work.error)) return <Gone onNavigate={onNavigate} />;
  const nothing = work.data?.all === 0;
  const choose = () => setChoosing(true);
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <Head value={value} work={work.data} gone={nothing && !value.text} onChoose={choose} onNavigate={onNavigate} />
      <NotYet work={work} />
      {work.data && (nothing ? <Nothing value={value} onChoose={choose} /> : (
        <>
          <ValueTools look={look} work={work.data} phone={phone} onLook={onLook} />
          <Sections work={work.data} asked={asked} phone={phone} noun={value.noun} onLook={onLook} onNavigate={onNavigate} />
        </>
      ))}
      {choosing && <ChooseValue attribute={ref} noun={value.noun} person={value.attribute?.type === "person"} onClose={() => setChoosing(false)} onChosen={(path) => { setChoosing(false); onNavigate(path); }} />}
    </div>
  );
}

const LONG = 160;

function Head({ value, work, gone, onChoose, onNavigate }: { value: Named; work?: FoundWork; gone: boolean; onChoose: () => void; onNavigate: Navigate }) {
  const { noun } = value;
  const all = work?.all ?? 0;
  return (
    <div className="flex flex-wrap items-start justify-between gap-x-4 gap-y-2">
      <div className="min-w-0 flex-1 basis-60">
        <Where value={value} onNavigate={onNavigate} />
        <Title value={value} />
        {all > 0 && <p className="text-muted-foreground">{plural(all, "item")} you can open {all === 1 ? "has" : "have"} this {noun} or {all === 1 ? "belongs" : "belong"} to a project with it.</p>}
      </div>
      <div className="flex items-center gap-1.5">
        {!gone && <Button type="button" variant="outline" data-focus="value" onClick={onChoose}><Replace aria-hidden />Another {noun}</Button>}
        <ActionMenu label="More for this page" groups={[[{ id: "link", label: "Copy link to this list", hint: "With its kinds, search, order and sub-projects", icon: Link, onSelect: () => copyLink(window.location.href) }]]} />
      </div>
    </div>
  );
}

/** The group and the attribute that the value belongs to. */
function Where({ value: { group, label, attribute }, onNavigate }: { value: Named; onNavigate: Navigate }) {
  const admin = useAuthStore((s) => s.isAdmin());
  return (
    <div className="flex flex-wrap items-center gap-x-1.5 text-xs text-muted-foreground">
      {group && <>{admin ? <LinkTo to="/admin/settings/attributes" onNavigate={onNavigate} className="min-h-6 text-link">{group.label}</LinkTo> : group.label}<span aria-hidden>›</span></>}
      <span>{label}</span>
      {attribute?.visibility === "managers" && <span className="inline-flex items-center gap-1"><Lock aria-hidden className="size-3" />Leads only</span>}
    </div>
  );
}

function Title({ value: { text, label, attribute } }: { value: Named }) {
  const [whole, setWhole] = useState(false);
  const long = text.length > LONG;
  const person = attribute?.type === "person" && text.includes("@");
  return (
    <>
      <PageTitle className={cn("wrap-anywhere", long && !whole && "line-clamp-3")}>{person ? <PersonName email={text} /> : text || label}</PageTitle>
      {long && <Button type="button" variant="link" className="-ml-1 px-1" aria-expanded={whole} onClick={() => setWhole(!whole)}>{whole ? "Show less" : "Show all of it"}</Button>}
    </>
  );
}

function Sections({ work, asked, phone, noun, onLook, onNavigate }: { work: FoundWork; asked: WorkAsked; phone: boolean; noun: string; onLook: (more: Partial<Look>) => void; onNavigate: Navigate }) {
  const [shut, setShut] = useState<string[]>([]);
  const counts = new Map(work.filters.kind?.map((v) => [v.value, v.count]));
  const here = ORDER.map((kind) => ({ kind, items: work.items.filter((i) => i.kind === kind) })).filter((s) => s.items.length > 0);
  const first = here.find((s) => !shut.includes(s.kind))?.kind;
  if (here.length === 0) {
    return <Card className="px-3.5 py-3"><Say icon={Search} small title="No matching items" actions={<Button type="button" variant="outline" onClick={() => onLook(NO_LOOK)}>Show all</Button>}>{asked.q ? `Nothing here has “${asked.q.slice(0, 60)}” in its name or in the name of its project.` : "Nothing here is of these kinds."}</Say></Card>;
  }
  return here.map(({ kind, items }) => (
    <ValueSection
      key={kind}
      kind={kind}
      items={items}
      count={Math.max(counts.get(kind) ?? 0, items.length)}
      asked={asked}
      phone={phone}
      noun={noun}
      open={!shut.includes(kind)}
      heads={kind === first}
      onOpen={(open) => setShut(open ? shut.filter((k) => k !== kind) : [...shut, kind])}
      onSort={(sort) => onLook({ sort })}
      onNavigate={onNavigate}
    />
  ));
}

function Nothing({ value: { noun, text }, onChoose }: { value: Named; onChoose: () => void }) {
  return (
    <Card className="px-3.5 py-3">
      <Say icon={text ? Search : Ban} title={text ? `Nothing you can open has this ${noun}` : `Nothing you can open has the ${noun} from this link`} actions={<Button type="button" onClick={onChoose}>Choose another {noun}</Button>}>
        {text ? "Something may have it that is not shared with you. A Lead of that project can add you." : "The value may have changed since the link was made, or you may not have access to the items that use it."}
      </Say>
    </Card>
  );
}

function Gone({ onNavigate }: { onNavigate: Navigate }) {
  return (
    <div className="grid gap-3">
      <PageTitle className="sr-only">Attribute</PageTitle>
      <Card className="px-3.5 py-3">
        <Say icon={Ban} title="There is nothing to show here" actions={<Button type="button" onClick={() => onNavigate("/projects")}>Go to Projects</Button>}>This attribute was deleted, or you do not have access to it. Your projects and everything in them have not changed.</Say>
      </Card>
    </div>
  );
}
