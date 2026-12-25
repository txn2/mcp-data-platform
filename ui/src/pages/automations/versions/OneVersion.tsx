import { useEffect, useRef, useState } from "react";
import { ArrowLeft, ChevronDown, ChevronUp, Link, SearchX, Undo2 } from "lucide-react";

import { useVersion, type OneVersion as Saved, type SaidVersion } from "@/api/automations/versions";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button, IconButton } from "@/components/ui/button";
import { CodeBlock, type CodeHandle } from "@/components/ui/code";
import { CompareCode } from "@/components/ui/compare";
import { DocumentCard } from "@/components/ui/document-parts";
import { Loading, NotLoaded, Say } from "@/components/ui/say";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { ItemLink } from "@/components/ui/values";
import { listed } from "@/lib/peopleWords";
import { plural, sayCount, sayMomentInFull, sayWhen } from "@/lib/values";
import type { One } from "../page/useOne";
import { Few } from "../parts/Few";
import { useParams } from "../parts/useParams";
import { usePeople } from "../parts/useYou";
import { linkTo, toAutomation, toVersion } from "../routes";
import { inText } from "../words";
import { AnotherSheet } from "./AnotherSheet";
import { DoesCard, FunctionsCard } from "./DoesCard";
import { Marks, saySavedBy } from "./SavedBy";
import { useNewest } from "./useNewest";
import { toShown } from "./versionLinks";
import { copyVersion } from "./VersionList";

interface Props {
  one: One;
  version: number;
  onBack: (version: number) => void;
}

const NONE = 404;

function Way({ one, v }: { one: One; v?: Saved }) {
  const step = (to: number | undefined) => (to ? () => one.go(toShown(one, { version: to }), { replace: true }) : undefined);
  return (
    <div className="flex flex-wrap items-center justify-between gap-2">
      <Button type="button" variant="ghost" onClick={() => one.go(toShown(one, null))}><ArrowLeft aria-hidden />All versions</Button>
      {v && (
        <div className="flex flex-wrap items-center gap-1">
          <IconButton label="Newer version" disabled={!v.next} onClick={step(v.next)}><ChevronUp aria-hidden /></IconButton>
          <IconButton label="Older version" disabled={!v.previous} onClick={step(v.previous)}><ChevronDown aria-hidden /></IconButton>
          <Button type="button" variant="outline" onClick={() => copyVersion(one, v.version)}><Link aria-hidden />Copy the link</Button>
        </div>
      )}
    </div>
  );
}

/** The other automations that were saved in the same step. */
function Together({ one, of: { scripts = [], others = 0 } = {} }: { one: One; of: Saved["saved_together"] }) {
  if (scripts.length + others === 0) return null;
  return (
    <p className="text-muted-foreground wrap-anywhere">
      Saved together with{" "}
      {scripts.map(({ id, name, display_name, version }, i) => {
        const to = id && (version ? toVersion(id, version, one.base) : toAutomation(id, undefined, one.base));
        return <span key={name}>{i > 0 && ", "}{to ? <ItemLink name={display_name || name} href={linkTo(to)} onOpen={() => one.go(to)} /> : display_name || name}{version ? ` (version ${sayCount(version)})` : ""}</span>;
      })}
      {others > 0 && `${scripts.length > 0 ? " and " : ""}${plural(others, "automation")} that you cannot open`}.
    </p>
  );
}

function Top({ one, v, onBack }: { one: One; v: Saved; onBack: Props["onBack"] }) {
  const nameOf = usePeople([v.saved_by]);
  const older = v.next > 0;
  return (
    <section className="grid gap-2 rounded-lg border bg-card p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="flex flex-wrap items-center gap-2 text-lg font-semibold">Version {sayCount(v.version)} <Marks of={v} library={one.row.library} /></h2>
        {one.writes && older && <Button type="button" variant="outline" onClick={() => onBack(v.version)}><Undo2 aria-hidden />Go back to this version…</Button>}
      </div>
      <p className={v.change_summary ? "whitespace-pre-wrap wrap-anywhere" : "text-muted-foreground"}>{v.change_summary || (v.previous === 0 ? "The first version" : "No description")}</p>
      <p className="text-muted-foreground wrap-anywhere">{saySavedBy(v, nameOf)}, {sayMomentInFull(new Date(v.saved_at))}</p>
      <Together one={one} of={v.saved_together} />
      {v.roles && v.roles.length > 0 && <p className="text-muted-foreground wrap-anywhere">Its runs have the access of the {v.roles.length === 1 ? "role" : "roles"} {listed(v.roles)}, as {nameOf(v.saved_by).replace(/^You$/, "you")} had it when it was saved.</p>}
    </section>
  );
}

const ANOTHER = "another";

/** What it is compared with: the one before it, the one that runs, or any other. */
function Against({ one, v }: { one: One; v: Saved }) {
  const [asks, setAsks] = useState(false);
  const now = one.full.contract.version;
  const newest = useNewest(one);
  const other = v.with?.version ?? 0;
  const show = (against: number) => one.go(toShown(one, { version: v.version, against: against === v.previous ? undefined : against }), { replace: true });
  const known = [
    ...(v.previous ? [{ version: v.previous, text: `Version ${sayCount(v.previous)}, the one before` }] : []),
    ...(now !== v.version && now !== v.previous ? [{ version: now, text: `Version ${sayCount(now)}, ${newest.said}` }] : []),
  ];
  const options = !other || known.some((k) => k.version === other) ? known : [...known, { version: other, text: `Version ${sayCount(other)}` }];
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <span id="compared-with" className="text-muted-foreground">Compared with</span>
        <Select value={String(other)} onValueChange={(to) => (to === ANOTHER ? setAsks(true) : show(Number(to)))}>
          <SelectTrigger aria-labelledby="compared-with" className="max-w-full min-w-0"><SelectValue /></SelectTrigger>
          <SelectContent>
            {options.map((o) => <SelectItem key={o.version} value={String(o.version)}>{o.text}</SelectItem>)}
            <SelectItem value={ANOTHER}>Another version…</SelectItem>
          </SelectContent>
        </Select>
      </div>
      {asks && <AnotherSheet one={one} not={v.version} onChoose={show} onClose={() => setAsks(false)} />}
    </>
  );
}

/** What was said about each version between the two. */
function Between({ list }: { list: SaidVersion[] }) {
  const nameOf = usePeople(list.map((v) => v.saved_by));
  if (list.length < 2) return null;
  return (
    <DocumentCard title={`${sayCount(list.length)} versions, newest first`}>
      <Few items={list} most={5}>
        {(shown) => (
          <ul>
            {shown.map((v) => (
              <li key={v.version} className="border-t py-2 first:border-t-0 first:pt-0 wrap-anywhere">
                <span className={v.change_summary ? undefined : "text-muted-foreground"}>{v.change_summary || "No description"}</span>
                <span className="block text-xs text-muted-foreground">Version {sayCount(v.version)} by {inText(nameOf(v.saved_by))}, {sayWhen(new Date(v.saved_at))}</span>
              </li>
            ))}
          </ul>
        )}
      </Few>
    </DocumentCard>
  );
}

/** Always from the older to the newer, whichever of the two is open. */
function Changes({ one, v, other }: { one: One; v: Saved; other: NonNullable<Saved["with"]> }) {
  const forward = other.version < v.version;
  const [from, to] = forward ? [other, v] : [v, other];
  return (
    <>
      {one.row.library ? <FunctionsCard list={v.functions ?? []} forward={forward} /> : <DoesCard one={one} from={from.version} to={to.version} form={v.form} forward={forward} />}
      <Between list={v.between ?? []} />
      <CompareCode title={`From version ${sayCount(from.version)} to version ${sayCount(to.version)}`} before={from.source} after={to.source} none={sayNoCode(v, forward)} />
    </>
  );
}

const sayNoCode = ({ changed = [], between = [] }: Saved, forward: boolean) => {
  const rest = forward && between.length < 2 ? changed.filter((c) => c !== "code" && c !== "form") : [];
  return `The code is the same.${rest.length > 0 ? ` What changed is the ${rest.join(" and the ")}.` : ""}`;
};

/** The whole code, opened at the line that the address asks for. */
function Code({ v, line }: { v: Saved; line: number }) {
  const code = useRef<CodeHandle>(null);
  useEffect(() => { if (line > 0) code.current?.goToLine(line); }, [line]);
  return <CodeBlock ref={code} title={`Code of version ${sayCount(v.version)}`} language="Starlark" text={v.source} />;
}

function Whole({ one, v, onBack }: { one: One; v: Saved; onBack: Props["onBack"] }) {
  const { get, set } = useParams(one.currentPath, one.go);
  const code = !v.with || get("show") === "code";
  return (
    <>
      <Top one={one} v={v} onBack={onBack} />
      {v.with && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <SegmentedControl label="What to show" value={code ? "code" : "changes"} onChange={(to) => set({ show: to === "code" ? "code" : null })} options={[{ value: "changes", text: "Changes", label: "Changes" }, { value: "code", text: "Whole code", label: "Whole code" }]} />
          {!code && <Against one={one} v={v} />}
        </div>
      )}
      {code || !v.with ? <Code v={v} line={Number(get("line"))} /> : <Changes one={one} v={v} other={v.with} />}
    </>
  );
}

/** One version: what it changed, and its code. */
export function OneVersion({ one, version, onBack }: Props) {
  const { get } = useParams(one.currentPath, one.go);
  const against = Number(get("with")) || undefined;
  const { data, error, refetch } = useVersion(one.id, version, against);
  const missing = (error as { status?: number } | null)?.status === NONE;
  const v = missing || error ? undefined : data;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <Way one={one} v={v} />
      {v ? <Whole one={one} v={v} onBack={onBack} /> : missing ? (
        <Say icon={SearchX} title={`There is no version ${sayCount(version)}`} actions={<Button type="button" onClick={() => one.go(toShown(one, null))}>All versions</Button>}>The newest one is version {sayCount(one.full.contract.version)}.</Say>
      ) : error ? <NotLoaded what="This version" still={one.row.library ? "Automations that load this library still run as usual." : "The automation still runs as usual."} onRetry={() => void refetch()} /> : <Loading label="Loading the version" />}
    </div>
  );
}
