import { useMemo } from "react";
import { CircleCheck } from "lucide-react";

import { useCompared, type Compared, type Difference } from "@/api/appdb/migrations";
import { Part } from "../Part";
import { Button } from "@/components/ui/button";
import { ChangedWords } from "@/components/ui/compare";
import { useCopyText } from "@/components/ui/document-parts";
import { Loading, Note } from "@/components/ui/say";
import { IN_LINE } from "@/components/ui/in-text";
import { When } from "@/components/ui/values";
import { compareWords } from "@/lib/compare";
import { Few, withCount } from "@/pages/connections/parts";
import { said } from "../words";
import { asText, DIFFERENT, kindWord, WHY_NOT } from "./story";

const FEW = 6;
const TITLE = "Differences from the migrations";

/** One thing that is not as the migrations make it. */
export function DifferenceItem({ difference: { kind, object, change, live = "", expected = "" } }: { difference: Difference }) {
  const words = useMemo(() => (change === "changed" ? compareWords(expected, live) : []), [change, expected, live]);
  return (
    <li className="grid gap-0.5 border-b py-2 last:border-b-0">
      <span className="text-xs text-muted-foreground">{kindWord(kind)}</span>
      <code className="text-code wrap-anywhere">{object}</code>
      {change === "changed" ? <p className="font-mono text-code wrap-anywhere"><ChangedWords words={words} /></p> : (live || expected) && <span className="font-mono text-code wrap-anywhere text-muted-foreground">{live || expected}</span>}
    </li>
  );
}

function Found({ compared }: { compared: Compared }) {
  const all = compared.differences ?? [];
  const { button, refused } = useCopyText(asText(compared), "the list", "Copy list");
  return (
    <>
      {DIFFERENT.map(({ change, title, text }) => {
        const its = all.filter((d) => d.change === change);
        if (its.length === 0) return null;
        return (
          <div key={change}>
            <h3 className="font-semibold">{withCount(title, its.length)}</h3>
            <p className="text-xs text-muted-foreground">{text}</p>
            <Few items={its} few={FEW} label={title} idOf={(d) => `${d.kind}/${d.object}`}>{(d) => <DifferenceItem difference={d} />}</Few>
          </div>
        );
      })}
      <p>Releases do not remove these differences. Ask an assistant to create a migration for each change that you want to keep.</p>
      <div>{button}</div>
      {refused}
    </>
  );
}

interface Props {
  name: string;
  schema: string;
  onSettings: () => void;
}

function NotCompared({ compared, onAgain, onSettings }: { compared: Compared; onAgain: () => void; onSettings: () => void }) {
  const why = WHY_NOT[compared.why ?? ""] ?? { title: "The comparison failed", text: said({ message: compared.reason }), settings: false, again: true };
  return (
    <>
      <Note tone="warn" title={`The comparison failed. ${why.title}.`}>{why.text}</Note>
      {why.settings && <div><Button variant="outline" onClick={onSettings}>Open settings</Button></div>}
      {why.again && <div><Button variant="outline" onClick={onAgain}>Try again</Button></div>}
    </>
  );
}

function NoAnswer({ busy, onAgain }: { busy: boolean; onAgain: () => void }) {
  return (
    <>
      <p>The database did not respond, so it could not be compared.</p>
      <div><Button variant="outline" onClick={onAgain} disabled={busy}>{busy ? "Comparing…" : "Try again"}</Button></div>
    </>
  );
}

function Answer({ compared, old }: { compared: Compared; old: boolean }) {
  return (
    <>
      {old && <Note tone="warn">The database did not respond. Showing the previous comparison.</Note>}
      {compared.differences?.length ? <Found compared={compared} /> : (
        <>
          <p className="flex items-center gap-1.5"><CircleCheck aria-hidden className="size-4 text-ok" />None</p>
          <p className="text-xs text-muted-foreground">The database structure matches the applied migrations. Compared <When at={compared.checked_at} className={IN_LINE} />.</p>
        </>
      )}
    </>
  );
}

/** Whether somebody changed the structure without a migration. It takes some seconds to find out, and the page does not wait for it. */
export function DifferencesCard({ name, schema, onSettings }: Props) {
  const read = useCompared(name, schema, true);
  const again = () => void read.refetch();
  const { data, isFetching: busy } = read;
  if (read.isPending) return <Part title={TITLE}><Loading label="Comparing the database with the migrations" usual="This can take a few seconds." /></Part>;
  if (!data) return <Part title={TITLE}><NoAnswer busy={busy} onAgain={again} /></Part>;
  if (!data.checked) return <Part title={TITLE}><NotCompared compared={data} onAgain={again} onSettings={onSettings} /></Part>;
  return (
    <Part title={withCount(TITLE, data.differences?.length)} action={<Button variant="ghost" size="sm" className="text-link" onClick={again} disabled={busy}>{busy ? "Comparing…" : "Compare again"}</Button>}>
      <Answer compared={data} old={read.isError} />
    </Part>
  );
}
