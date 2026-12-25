import { useState } from "react";
import { Lock, TriangleAlert } from "lucide-react";

import type { AttributeValue, AttributeView } from "@/api/portal/hooks/attributes";
import { Person, PersonName } from "@/components/patterns/Person";
import { Button } from "@/components/ui/button";
import { compareOrdinal } from "@/lib/sortByName";
import { cn } from "@/lib/utils";
import { sayDate } from "@/lib/values";
import { sayValue } from "./attributeList";

const FEW = 5;
const LONG = 240;
const LINKS: Partial<Record<AttributeView["type"], (text: string) => string | undefined>> = {
  email: (t) => `mailto:${t}`,
  phone: (t) => `tel:${t.replace(/[^+\d]/g, "")}`,
  link: (t) => (/^https?:\/\//i.test(t) ? t : undefined),
};
const LINK = "rounded-sm text-link outline-none wrap-anywhere hover:underline focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:inline-flex max-md:min-h-11 max-md:items-center";

/** What a value is called in a sentence. */
export const plainValue = (view: AttributeView, v: AttributeValue) => sayValue(view, v.text ?? "", typeof v.value === "object" ? v.value.currency : undefined);

/** Everything a thing holds for one attribute, to read. */
export function AttributeRead({ view }: { view: AttributeView }) {
  const [all, setAll] = useState(false);
  const [first, ...rest] = view.values;
  if (!first) return <Unset needed={view.required || view.missing} />;
  const long = rest.length === 0 && isLong(first);
  return (
    <>
      {rest.length === 0
        ? <One view={view} value={first} short={long && !all} />
        : <ul className="grid gap-1">{(all ? view.values : view.values.slice(0, FEW)).map((v, i) => <li key={v.id ?? i}><One view={view} value={v} /></li>)}</ul>}
      {(long || view.values.length > FEW) && <Whole all={all} of={view.label} more={long ? "Show all of it" : `Show all ${view.values.length}`} onAll={setAll} />}
    </>
  );
}

const isLong = ({ text = "" }: AttributeValue) => text.length > LONG;

const Unset = ({ needed }: { needed?: boolean }) => (needed
  ? <span className="flex items-start gap-1.5 text-warn"><TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0" />Needed, and not filled in yet</span>
  : <span className="text-muted-foreground">Not set</span>);

const Whole = ({ all, of, more, onAll }: { all: boolean; of: string; more: string; onAll: (all: boolean) => void }) => (
  <Button type="button" variant="link" className="-ml-1 px-1 md:h-6" aria-label={`${all ? "Show less" : "Show all"} of ${of}`} onClick={() => onAll(!all)}>{all ? "Show less" : more}</Button>
);

function One({ view, value: v, short }: { view: AttributeView; value: AttributeValue; short?: boolean }) {
  if (v.hidden) return <><span className="flex items-start gap-1.5"><Lock aria-hidden className="mt-0.5 size-4 shrink-0" />A connection you cannot open</span><span className="block text-muted-foreground">{view.set_by ? <><PersonName email={view.set_by} /> chose it. Ask them, or an administrator, if you need it.</> : "Ask an administrator if you need it."}</span></>;
  return (
    <>
      {v.label && <span className="mr-1.5 text-muted-foreground">{v.label}</span>}
      <Words view={view} value={v} short={short} />
      {v.retired && <span className="block text-muted-foreground">An administrator took this choice off the list. It stays until you choose another.</span>}
    </>
  );
}

function Words({ view, value, short }: { view: AttributeView; value: AttributeValue; short?: boolean }) {
  const text = value.text ?? "";
  if (view.type === "person") return <><Person email={text} />{value.left && <span className="block text-muted-foreground">Can no longer sign in here</span>}</>;
  const href = LINKS[view.type]?.(text);
  if (href) return <a className={LINK} href={href} {...(view.type === "link" && { target: "_blank", rel: "noopener noreferrer" })}>{text}</a>;
  return <span className={cn("whitespace-pre-line wrap-anywhere", short && "line-clamp-3")}>{plainValue(view, value)}</span>;
}

/** "Last changed by Jordan Lee, Dec 9" for a group, from its values. */
export function LastChanged({ attributes }: { attributes: AttributeView[] }) {
  const last = attributes.filter((a) => a.set_at && a.set_by).sort((a, b) => compareOrdinal(b.set_at!, a.set_at!))[0];
  if (!last) return null;
  return <p className="text-xs text-muted-foreground">Last changed by <PersonName email={last.set_by!} you="you" />, {sayDate(new Date(last.set_at!))}</p>;
}
