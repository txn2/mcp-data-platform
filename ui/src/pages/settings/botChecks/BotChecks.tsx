import { useRef, useState } from "react";
import { Plus, ShieldCheck } from "lucide-react";

import { useDeleteBotCheck } from "@/api/admin/hooks/botCheck";
import type { BotCheck, BotCheckList } from "@/api/admin/types";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Say } from "@/components/ui/say";
import { useFocusAfter } from "@/lib/boardFocus";
import { finds } from "@/lib/picker";
import { toast } from "@/lib/toast";
import { plural } from "@/lib/values";
import { Section } from "../section/Section";
import { Shortened } from "../section/Shortened";
import { useListSection } from "../section/useListSection";
import { BotCheckRow } from "./BotCheckRow";
import { BotCheckSheet } from "./BotCheckSheet";
import { KINDS, type CheckUse } from "./rules";
import { useTry } from "./useTry";

type Facts = Record<string, CheckUse[]>;

export function BotChecks() {
  const s = useListSection<BotCheckList, Facts>("bot-checks");
  const noKey = s.form?.key_available === false;
  return (
    <Section
      of={s}
      title="Bot checks"
      about="Keep programs from flooding public forms and endpoints."
      note={noKey && <><b>Proof of work cannot be used on this platform.</b> A signing key is missing in the configuration file: <code className="font-mono text-code wrap-anywhere">auth.browser_session.signing_key</code>. Whoever installed the platform can add it. Turnstile and hCaptcha work without it.</>}
    >
      {({ checks = [] }) => <Checks checks={checks} noKey={noKey} facts={s.facts} still={s.still} versionOf={s.versionOf} />}
    </Section>
  );
}

/** Its forms with the names people gave them, or the bare names where those could not be read. */
const usesOf = (c: BotCheck, facts: Facts | undefined): CheckUse[] => facts?.[c.name] ?? c.used_by.map((name) => ({ kind: "endpoint", id: name, name }));

const SEARCHED_FROM = 7;

interface Props {
  checks: BotCheck[];
  noKey: boolean;
  facts: Facts | undefined;
  still: boolean;
  versionOf: (name: string) => string | undefined;
}

function Checks({ checks, noKey, facts, still, versionOf }: Props) {
  const box = useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const { tried, run, forget } = useTry();
  const [open, setOpen] = useState<{ check?: BotCheck } | null>(null);
  const [asked, setAsked] = useState<BotCheck | null>(null);
  const [text, setText] = useState("");
  const fits = checks.filter((c) => !text.trim() || finds({ id: c.name, name: c.name, words: [KINDS[c.provider].name, ...usesOf(c, facts).map((u) => u.name)].join(" ") }, text));
  const add = !still && <Button type="button" data-focus="add" onClick={() => setOpen({})}><Plus aria-hidden />Add a bot check</Button>;
  const close = (name?: string) => {
    focus(name ? `edit:${name}` : "add", "add");
    setOpen(null);
  };
  return (
    <div ref={box} className="grid grid-cols-[minmax(0,1fr)] gap-4">
      {checks.length === 0 ? (
        <Say icon={ShieldCheck} title="There are no bot checks yet" actions={add}>A bot check keeps programs from flooding a public form. Add one here, and choose it in the form or endpoint afterwards.</Say>
      ) : (
        <Card role="region" aria-label="Bot checks" className="@container grid grid-cols-[minmax(0,1fr)] gap-3 p-3 md:p-4">
          <div className="flex flex-wrap items-center justify-between gap-2"><h2 className="text-base font-semibold">{plural(checks.length, "bot check")}</h2>{add}</div>
          {checks.length >= SEARCHED_FROM && <SearchInput type="search" className="max-w-100" aria-label="Search the bot checks" placeholder="Search by name, kind or form" value={text} onChange={(e) => setText(e.target.value)} />}
          {fits.length === 0 && <p role="status">No bot check matches “{text.trim().slice(0, 60)}”.</p>}
          <Shortened key={text} items={fits} first={25} step={25}>
            {(shown) => (
              <ul>
                {shown.map((c) => <BotCheckRow key={c.name} check={c} uses={usesOf(c, facts)} tried={tried[c.name]} still={still} acts={{ edit: () => setOpen({ check: c }), tryIt: () => void run(c), remove: () => setAsked(c) }} />)}
              </ul>
            )}
          </Shortened>
        </Card>
      )}
      {open && (
        <BotCheckSheet
          check={open.check}
          version={open.check && versionOf(open.check.name)}
          taken={checks.map((c) => c.name)}
          noKey={noKey}
          onClose={() => close(open.check?.name)}
          onSaved={(name) => { forget(name); setText(""); close(name); }}
        />
      )}
      <Deleting check={asked} version={asked ? versionOf(asked.name) : undefined} onClose={() => { focus(asked ? `edit:${asked.name}` : "add", "add"); setAsked(null); }} />
    </div>
  );
}

function Deleting({ check, version, onClose }: { check: BotCheck | null; version?: string; onClose: () => void }) {
  const del = useDeleteBotCheck();
  const last = useRef(check);
  if (check) last.current = check;
  const c = last.current;
  if (!c) return null;
  const remove = async () => {
    await del.mutateAsync({ name: c.name, version });
    toast({ text: `${c.name} is deleted` });
    onClose();
  };
  return (
    <ConfirmDialog
      open={check !== null}
      onOpenChange={(yes) => { if (!yes) onClose(); }}
      title={`Delete ${c.name}?`}
      description={`Nothing uses it.${c.secret_name ? ` The secret ${c.secret_name} stays under Secrets.` : ""} This cannot be undone.`}
      confirmLabel="Delete the bot check"
      cancelLabel="Keep it"
      destructive
      onConfirm={remove}
    />
  );
}
