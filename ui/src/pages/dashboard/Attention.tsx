import * as React from "react";
import { CircleCheck, TriangleAlert } from "lucide-react";

import type { Attention as Checked, useAttention } from "@/api/admin/hooks/dashboard";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { sayWhen } from "@/lib/values";
import { sayChecked, sayNotChecked, type Trouble } from "./troubles";

const CARD = "grid grid-cols-[minmax(0,1fr)] gap-2 rounded-lg border bg-card p-3.5";

const CheckedAt = ({ at }: { at: string }) => <time dateTime={at}>Last checked {sayWhen(new Date(at))}</time>;

function Line({ trouble: { icon: Icon, title, says, go, path }, onNavigate }: { trouble: Trouble; onNavigate: (path: string) => void }) {
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)] items-start gap-x-3 gap-y-2 border-t py-2.5 first:border-t-0 last:pb-0 md:grid-cols-[auto_minmax(0,1fr)_auto] md:items-center">
      <Icon aria-hidden className="mt-0.5 size-4 text-warn md:mt-0" />
      <div className="min-w-0 wrap-anywhere">
        <b className="font-semibold">{title}</b>
        <p className="text-muted-foreground">{says}</p>
      </div>
      <Button type="button" variant="outline" className="max-md:col-start-2 max-md:justify-self-start" onClick={() => onNavigate(path)}>{go}</Button>
    </li>
  );
}

function Calm({ checked, onAgain, checking }: { checked: Checked; onAgain: () => void; checking: boolean }) {
  const missed = sayNotChecked(checked.not_checked);
  return (
    <div className={cn(CARD, "flex min-h-control flex-wrap items-center gap-x-2 gap-y-1")}>
      <span className="inline-flex items-baseline gap-1.5 font-semibold"><CircleCheck aria-hidden className="size-4 self-center text-ok" />No problems found.</span>
      <span className="text-muted-foreground"><CheckedAt at={checked.checked_at} />: {sayChecked(checked.not_checked)}. {missed}</span>
      <Button type="button" variant="link" className="px-0" busy={checking && "Checking…"} onClick={onAgain}>Check again</Button>
    </div>
  );
}

function Found({ checked, troubles, open, setOpen, onAgain, checking, onNavigate }: {
  checked: Checked;
  troubles: Trouble[];
  open: boolean;
  setOpen: (open: boolean) => void;
  onAgain: () => void;
  checking: boolean;
  onNavigate: (path: string) => void;
}) {
  const n = troubles.length;
  const missed = sayNotChecked(checked.not_checked);
  return (
    <section aria-label="Needs attention" className={CARD}>
      <div className="flex min-h-control flex-wrap items-center gap-x-3 gap-y-1">
        <h2 className="inline-flex items-center gap-2 text-base font-semibold"><TriangleAlert aria-hidden className="size-4 text-warn" />{n === 1 ? "1 item needs" : `${n} items need`} attention</h2>
        {!open && <span className="min-w-0 flex-1 basis-60 truncate text-muted-foreground">{troubles.map((t) => t.title).join(" · ")}</span>}
        <span className="text-xs text-muted-foreground"><CheckedAt at={checked.checked_at} /></span>
        <Button type="button" variant="link" className="px-0" busy={checking && "Checking…"} onClick={onAgain}>Check again</Button>
        <Button type="button" variant="link" className="ml-auto px-0 max-md:min-w-11 max-md:justify-end" aria-expanded={open} onClick={() => setOpen(!open)}>{open ? "Hide" : "Show"}</Button>
      </div>
      {open && <ul>{troubles.map((t) => <Line key={t.key} trouble={t} onNavigate={onNavigate} />)}</ul>}
      {open && missed && <p className="text-xs text-muted-foreground">{missed}</p>}
    </section>
  );
}

/**
 * What is wrong with the platform now, above all tabs: one line that names it,
 * and one press for what to do about it.
 */
export function Attention({ read, troubles, onNavigate }: {
  read: ReturnType<typeof useAttention>;
  troubles: Trouble[];
  onNavigate: (path: string) => void;
}) {
  const [shown, setShown] = React.useState(false);
  const [checking, setChecking] = React.useState(false);
  const again = () => {
    setChecking(true);
    void read.again().finally(() => setChecking(false));
  };
  const { data } = read;
  if (read.isError) {
    return (
      <section role="alert" aria-label="Needs attention" className={CARD}>
        <div className="flex flex-wrap items-center gap-3">
          <TriangleAlert aria-hidden className="size-4 shrink-0 text-destructive" />
          <div className="min-w-0 flex-1 basis-60">
            <b className="font-semibold">The platform status could not be loaded</b>
            <p className="text-muted-foreground">There may be problems that are not shown here. The tabs below still work.</p>
          </div>
          <Button type="button" variant="outline" busy={checking && "Checking…"} onClick={again}>Try again</Button>
        </div>
      </section>
    );
  }
  if (!data) return <section aria-label="Needs attention" className={CARD}><p role="status" className="flex min-h-control items-center text-muted-foreground">Checking platform status…</p></section>;
  if (troubles.length === 0) return <Calm checked={data} onAgain={again} checking={checking} />;
  return <Found checked={data} troubles={troubles} open={shown} setOpen={setShown} onAgain={again} checking={checking} onNavigate={onNavigate} />;
}
