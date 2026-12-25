import { useState, type ReactNode } from "react";
import { Ban, CircleCheck, Clock, LoaderCircle, TriangleAlert, type LucideIcon } from "lucide-react";

import { useReleaseMoves } from "@/api/sites/releases";
import { isChecking, useCheckAgain, useScriptCheck, type CheckStatus, type ScriptCheck } from "@/api/sites/scripts";
import { mayChange, type Site } from "@/api/sites/site";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { PageLink } from "../parts";
import { asSentence, toRelease, wordsOf, type Navigate } from "../words";

// What is wrong with a release. The names of files and the sentences about
// them come from what somebody published, so they are only ever text.

interface Problem {
  file: string;
  line?: number;
  message: string;
}
const FEW = 5;

/** The page of a file as it is in one release, at a line. */
export const toFileIn = (site: string, number: number, path: string, line?: number) => toRelease(site, number, `/file/${encodeURIComponent(path)}${line ? `?line=${line}` : ""}`);

function List({ label, problems, site, number, onNavigate }: { label: string; problems: Problem[]; site: string; number: number; onNavigate: Navigate }) {
  const [all, setAll] = useState(false);
  return (
    <>
      <ul aria-label={label}>
        {(all ? problems : problems.slice(0, FEW)).map((p, i) => (
          <li key={i} className="grid justify-items-start gap-0.5 border-b py-2 last:border-b-0">
            <span className="wrap-anywhere">{asSentence(p.message)}</span>
            {p.file && <PageLink to={toFileIn(site, number, p.file, p.line)} onNavigate={onNavigate}><span className="wrap-anywhere">{p.file}{p.line ? `, line ${sayCount(p.line)}` : ""}</span></PageLink>}
          </li>
        ))}
      </ul>
      {problems.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(problems.length)}`}</Button>}
    </>
  );
}

const Title = ({ icon: Icon, turns, children }: { icon: LucideIcon; turns?: boolean; children: ReactNode }) => <span className="inline-flex items-center gap-2"><Icon aria-hidden className={turns ? "size-4 shrink-0 animate-spin motion-reduce:animate-none" : "size-4 shrink-0"} />{children}</span>;

/** What the pages lack and what is wrong in the scripts. Nothing at all while all is well. */
export function Problems({ site, number, online, onNavigate }: { site: Site; number: number; /** Visitors have it now. */ online: boolean; onNavigate: Navigate }) {
  const warnings = useReleaseMoves(site.name, number).data?.warnings ?? [];
  return (
    <>
      {warnings.length > 0 && (
        <SectionCard title={<Title icon={TriangleAlert}>{plural(warnings.length, "warning")}</Title>}>
          <p className="text-muted-foreground">The pages were made, but something may be missing in them.</p>
          <List label="Warnings" problems={warnings} site={site.name} number={number} onNavigate={onNavigate} />
        </SectionCard>
      )}
      <Scripts site={site} number={number} online={online} onNavigate={onNavigate} />
    </>
  );
}

const STATES: Record<CheckStatus, { icon: LucideIcon; title: (mistakes: number) => string; text: (check: ScriptCheck, online: boolean) => string }> = {
  queued: { icon: Clock, title: () => "The check of the scripts has not started", text: (c) => (c.ahead ? `${plural(c.ahead, "other release is", "other releases are")} checked first.` : "It is the next one.") },
  running: { icon: LoaderCircle, title: () => "Checking the scripts", text: () => "This takes about a minute. You can leave this page." },
  clean: { icon: CircleCheck, title: () => "The scripts have no mistakes", text: () => "" },
  errors: { icon: TriangleAlert, title: (n) => `${plural(n, "mistake")} in the scripts`, text: (_, online) => `${online ? "The release is online anyway." : "The release can be used anyway."} Parts of the site may not work.` },
  over_limit: { icon: Clock, title: () => "The check of the scripts was stopped", text: (c) => c.result?.message || "It took too long, or it needed too much memory. No mistake was found until then." },
  unsupported: { icon: Ban, title: () => "The scripts cannot be checked", text: (c) => c.result?.message || "The settings of the scripts are not supported." },
  failed: { icon: Ban, title: () => "The scripts could not be checked", text: (c) => `${c.result?.message ? `${c.result.message} ` : ""}This says nothing about your scripts.` },
};

/** What was checked can be checked again, except where nothing would change. */
const canCheck = (site: Site, status: CheckStatus) => mayChange(site) && !isChecking(status) && !["clean", "unsupported"].includes(status);

function Scripts({ site, number, online, onNavigate }: { site: Site; number: number; /** Visitors have it now. */ online: boolean; onNavigate: Navigate }) {
  const check = useScriptCheck(site.name, number, true).data?.check;
  const again = useCheckAgain(site.name, number);
  if (!check) return null;
  const mistakes = check.result?.diagnostics ?? [];
  const { icon, title, text } = STATES[check.status];
  const said = text(check, online);
  return (
    <SectionCard title={<Title icon={icon} turns={check.status === "running"}>{title(mistakes.length)}</Title>} action={canCheck(site, check.status) && <Again busy={again.isPending} onAgain={() => again.mutate()} />}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2" aria-live="polite">
        {said && <p className="text-muted-foreground wrap-anywhere">{said}</p>}
        {mistakes.length > 0 && <List label="Mistakes in the scripts" problems={mistakes} site={site.name} number={number} onNavigate={onNavigate} />}
        <Unread result={check.result} />
        {again.error && <Note tone="error" title="The check was not started">{wordsOf(again.error)}</Note>}
      </div>
    </SectionCard>
  );
}

const Again = ({ busy, onAgain }: { busy: boolean; onAgain: () => void }) => <Button type="button" variant="outline" busy={busy && "Starting…"} onClick={onAgain}>Check again</Button>;

function Unread({ result }: { result: ScriptCheck["result"] }) {
  const packages = [...(result?.missing ?? []), ...(result?.unverifiable ?? [])];
  if (packages.length === 0) return null;
  return <p className="text-muted-foreground wrap-anywhere">{plural(packages.length, "package")} could not be read, so mistakes in how the scripts use {packages.length === 1 ? "it" : "them"} are not found: {packages.join(", ")}.</p>;
}
