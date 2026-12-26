import { useState } from "react";
import { Check } from "lucide-react";

import { useAsset } from "@/api/portal/hooks";
import type { GroupMember } from "@/api/portal/hooks/duplicateGroups";
import { useItemUses, useWhoCanOpen, type WhoCanOpen } from "@/api/portal/hooks/whoCanOpen";
import type { Asset } from "@/api/portal/types";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { fileKindName } from "@/lib/fileKindName";
import { formatBytes } from "@/lib/format";
import { plural, sayCount, sayDate } from "@/lib/values";
import { AssetThumb } from "../parts/AssetThumb";
import { statusWord } from "../parts/words";

type Side = "a" | "b";

function sayWho(who: WhoCanOpen | undefined): string {
  if (!who) return "Not known";
  if (who.link) return "Anyone with the link";
  if (who.everyone) return "Everyone signed in";
  if (!who.counted) return "Not known";
  const others = who.total - 1;
  return others <= 0 && who.personas.length === 0 ? "Only the owner" : [others > 0 && `${plural(others, "other person", "other people")}`, who.personas.length > 0 && plural(who.personas.length, "persona")].filter(Boolean).join(" and ");
}

/** One asset with everything that is compared of it. */
function useFacts(member: GroupMember) {
  const asset = useAsset(member.id);
  const who = useWhoCanOpen("assets", member.id);
  const uses = useItemUses("assets", member.id);
  const read = [asset, who, uses];
  return { member, asset: asset.data, who: who.data, links: uses.data?.used_by.total, waiting: read.some((r) => r.isPending), failed: asset.isError, again: () => read.forEach((r) => void r.refetch()) };
}
type Facts = ReturnType<typeof useFacts>;

const date = (at: string) => sayDate(new Date(at));

const LINES: [label: string, of: (asset: Asset, facts: Facts) => string][] = [
  ["Name", (a) => a.name],
  ["Description", (a) => a.description || "None"],
  ["Kind", (a) => fileKindName({ contentType: a.content_type, fileName: a.name })],
  ["Status", (a) => statusWord(a.status?.value) || "None"],
  ["Tags", (a) => a.tags.join(", ") || "None"],
  ["Owner", (a) => a.owner_email || "Not known"],
  ["Who can open it", (_, f) => sayWho(f.who)],
  ["Linked from", (_, f) => (f.links === undefined ? "Not known" : f.links ? plural(f.links, "item") : "Nothing")],
  ["Opens", (_, f) => sayCount(f.member.opens)],
  ["Changed", (a) => date(a.updated_at)],
  ["Created", (a) => date(a.created_at)],
  ["Versions", (a) => sayCount(a.current_version)],
  ["Size", (a) => formatBytes(a.size_bytes)],
];

function Lines({ title, lines, none, names }: { title: string; lines: [string, string, string][]; none: string; names: [string, string] }) {
  return (
    <section className="grid gap-1">
      <h3 className="font-semibold">{title}</h3>
      {lines.length === 0 ? <p className="text-muted-foreground">{none}</p> : (
        <dl>
          {lines.map(([label, a, b]) => (
            <div key={label} className="grid grid-cols-2 gap-x-4 border-t py-2 md:grid-cols-[9rem_minmax(0,1fr)_minmax(0,1fr)]">
              <dt className="text-muted-foreground max-md:col-span-2">{label}</dt>
              <dd className="min-w-0 wrap-anywhere"><span className="sr-only">{names[0]}: </span>{a}</dd>
              <dd className="min-w-0 wrap-anywhere"><span className="sr-only">{names[1]}: </span>{b}</dd>
            </div>
          ))}
        </dl>
      )}
    </section>
  );
}

function Head({ side, facts, members, other, kept, onChoose, onKeep }: { side: Side; facts: Facts; members: GroupMember[]; other: string; kept: boolean; onChoose: (id: string) => void; onKeep: () => void }) {
  const { member, asset } = facts;
  return (
    <div className="grid min-w-0 content-start gap-2">
      {members.length > 2
        ? <ListField required label={side === "a" ? "First asset" : "Second asset"} value={member.id} onChange={onChoose} options={members.map((m) => ({ value: m.id, label: `${m.name}, changed ${date(m.updated_at)}`, reason: m.id === other ? "It is on the other side" : undefined }))} />
        : <p className="font-semibold wrap-anywhere">{member.name}</p>}
      {asset ? <AssetThumb asset={asset} className="rounded-md border" /> : <span className="block aspect-4/3 rounded-md bg-muted" />}
      <div><Button type="button" variant="outline" aria-pressed={kept} onClick={onKeep}>{kept && <Check aria-hidden />}{kept ? "Keeping this one" : "Keep this one"}</Button></div>
    </div>
  );
}

type Line = [label: string, a: string, b: string];

/** What is known of both, once both are read. */
const linesOf = (a: Facts, b: Facts): Line[] | undefined =>
  (a.failed || b.failed || a.waiting || b.waiting || !a.asset || !b.asset ? undefined : LINES.map(([label, of]) => [label, of(a.asset!, a), of(b.asset!, b)]));
const differs = ([, x, y]: Line) => x !== y;

function Compared({ a, b, lines }: { a: Facts; b: Facts; lines?: Line[] }) {
  if (a.failed || b.failed) return <NotLoaded what="One of the assets" onRetry={() => { a.again(); b.again(); }} />;
  if (!lines) return <LoadingRows rows={6} />;
  const names: [string, string] = [a.member.name, b.member.name];
  return (
    <>
      <Lines title="Different" lines={lines.filter(differs)} names={names} none="No differences in these facts. Preview each asset to compare the content." />
      <Lines title="The same" lines={lines.filter((l) => !differs(l))} names={names} none="Nothing is the same." />
    </>
  );
}

/** Two assets of a group side by side, what differs first. */
export function CompareSheet({ members, keep, onKeep, onClose }: { members: GroupMember[]; keep: string; onKeep: (id: string) => void; onClose: () => void }) {
  const [at, setAt] = useState<Record<Side, string>>({ a: keep, b: members.find((m) => m.id !== keep)!.id });
  const memberOf = (side: Side) => members.find((m) => m.id === at[side])!;
  const [a, b] = [useFacts(memberOf("a")), useFacts(memberOf("b"))];
  const lines = linesOf(a, b);
  const head = (side: Side, facts: Facts, other: string) => <Head side={side} facts={facts} members={members} other={other} kept={facts.member.id === keep} onChoose={(id) => setAt({ ...at, [side]: id })} onKeep={() => onKeep(facts.member.id)} />;
  return (
    <Sheet open wide startAt="title" dirty={false} onClose={onClose} title="Compare" about={lines && plural(lines.filter(differs).length, "difference")} footer={<Button type="button" onClick={onClose}>Done</Button>}>
      <div className="grid grid-cols-2 gap-4">{head("a", a, at.b)}{head("b", b, at.a)}</div>
      <Compared a={a} b={b} lines={lines} />
    </Sheet>
  );
}
