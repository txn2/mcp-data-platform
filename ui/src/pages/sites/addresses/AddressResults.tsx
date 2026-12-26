import { useState, type ReactNode } from "react";
import { CircleCheck, Download } from "lucide-react";

import { undoChange } from "@/api/changes";
import { pageSource, useAddRedirects, useCheckAddresses, type AddressCheck, type AddressResult, type CheckedAddress } from "@/api/sites/addresses";
import { useSiteDone } from "@/api/sites/base";
import { useSiteJob } from "@/api/sites/jobs";
import { DEV, environmentAfter, environmentOf, mayChange, type Site } from "@/api/sites/site";
import { SearchInput } from "@/components/patterns/SearchInput";
import { Button } from "@/components/ui/button";
import { CheckField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { AskSheet } from "@/pages/projects/frame/AskSheet";
import { saveBlob } from "@/lib/download";
import type { PickItem } from "@/lib/picker";
import { cn } from "@/lib/utils";
import { plural, sayCount } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import { useSiteDialog } from "../frame/dialogs";
import { quoted, wordsOf } from "../words";
import { asCSV, isOpen, KINDS, sayResult } from "./addressList";

const PAGE = 50;
type Pair = { address: string; to: string };
/** The redirects that were added here, by address. */
type Added = Record<string, string>;

const count = (n: number) => plural(n, "address", "addresses");

function titleOf(items: CheckedAddress[], added: Added): string {
  const missing = items.filter((a) => isOpen(a, added)).length;
  if (missing > 0) return `${sayCount(missing)} of ${count(items.length)} ${missing === 1 ? "is" : "are"} not found`;
  if (items.every((a) => a.result === "page")) return items.length === 1 ? "The address leads to a page" : `All ${sayCount(items.length)} addresses lead to a page`;
  return `${count(items.length)} checked`;
}

type Asking = { is: "many"; addresses: string[] } | { is: "similar"; pairs: Pair[] };

/** What each address leads to, with a way to redirect the ones that lead nowhere. */
export function AddressResults({ site, check, onClose, onAgain }: { site: Site; check: AddressCheck; onClose: () => void; onAgain: () => void }) {
  const [items, setItems] = useState(check.items);
  const [added, setAdded] = useState<Added>({});
  const [asking, setAsking] = useState<Asking | null>(null);
  const [picked, setPicked] = useState<AddressResult | null>(null);
  const redirects = useRedirects(site, setAdded);
  const kinds = KINDS.map((k) => ({ ...k, n: items.filter((a) => a.result === k.result).length })).filter((k) => k.n > 0);
  const kind = (kinds.find((k) => k.result === picked) ?? kinds[0])?.result ?? "page";
  const download = () => saveBlob(new Blob([asCSV({ ...check, items }, added)], { type: "text/csv" }), `${site.name}-addresses.csv`);
  return (
    <Sheet
      open
      onClose={onClose}
      title={titleOf(items, added)}
      about={`${quoted(site.name)}, ${check.environment}, release ${sayCount(check.release)}`}
      dirty={false}
      footer={<><Button type="button" variant="outline" onClick={onAgain}>Check another list…</Button><Button type="button" onClick={onClose}>Close</Button></>}
    >
      <Repeated n={check.repeated ?? 0} />
      <AddedNote site={site} environment={check.environment} n={Object.keys(added).length} />
      <div className="flex flex-wrap items-center gap-1.5">
        {kinds.length > 1 && <Kinds kinds={kinds} kind={kind} onKind={setPicked} />}
        <Button type="button" variant="ghost" className="ml-auto" onClick={download}><Download aria-hidden />Download all as CSV</Button>
      </div>
      {kind === "unreadable" && <Again site={site} environment={check.environment} items={items} onItems={setItems} />}
      <Addresses key={kind} items={items.filter((a) => a.result === kind)} added={added} may={mayChange(site) && kind === "not_found"} onAsk={(addresses) => setAsking({ is: "many", addresses })} onSimilar={(pairs) => setAsking({ is: "similar", pairs })} />
      {asking && <Ask asking={asking} site={site} environment={check.environment} items={items} redirects={redirects} onClose={() => setAsking(null)} />}
    </Sheet>
  );
}

const Repeated = ({ n }: { n: number }) => n > 0 && <p className="text-muted-foreground">{plural(n, "line was", "lines were")} in the list twice and {n === 1 ? "was" : "were"} checked once.</p>;

function Kinds({ kinds, kind, onKind }: { kinds: { result: AddressResult; word: string; n: number }[]; kind: AddressResult; onKind: (kind: AddressResult) => void }) {
  return (
    <div role="group" aria-label="Results" className="flex flex-wrap gap-1.5">
      {kinds.map((k) => <Button key={k.result} type="button" variant="outline" aria-pressed={k.result === kind} className={cn(k.result === kind && "border-primary bg-selected text-link")} onClick={() => onKind(k.result)}>{k.word} <span className="text-muted-foreground">{sayCount(k.n)}</span></Button>)}
    </div>
  );
}

function Ask({ asking, site, environment, items, redirects, onClose }: { asking: Asking; site: Site; environment: string; items: CheckedAddress[]; redirects: ReturnType<typeof useRedirects>; onClose: () => void }) {
  if (asking.is === "similar") return <SimilarForm site={site} environment={environment} pairs={asking.pairs} redirects={redirects} onClose={onClose} />;
  const { addresses } = asking;
  const similar = addresses.length === 1 ? items.find((a) => a.address === addresses[0])?.similar : undefined;
  return <RedirectForm site={site} environment={environment} addresses={addresses} first={similar ? { id: similar, name: similar } : null} redirects={redirects} onClose={onClose} />;
}

/** The pages with a similar name, shown before one press uses them all. */
function SimilarForm({ site, environment, pairs, redirects, onClose }: { site: Site; environment: string; pairs: Pair[]; redirects: ReturnType<typeof useRedirects>; onClose: () => void }) {
  return (
    <AskSheet title={`Add ${plural(pairs.length, "redirect")}?`} act={pairs.length === 1 ? "Add redirect" : "Add redirects"} no="Cancel" busy={redirects.busy && "Adding…"} failure={redirects.error && `No redirect was added. ${wordsOf(redirects.error)}`} onClose={onClose} onAct={() => redirects.add(pairs, onClose)}>
      <ul>{pairs.slice(0, 8).map((p) => <li key={p.address} className="border-b py-1.5 wrap-anywhere last:border-b-0"><span className="font-mono text-code">{p.address}</span><span className="block text-muted-foreground">to <span className="font-mono text-code">{p.to}</span></span></li>)}</ul>
      {pairs.length > 8 && <p className="text-muted-foreground">And {sayCount(pairs.length - 8)} more.</p>}
      <p>{where(site, environment)}</p>
    </AskSheet>
  );
}

function where(site: Site, environment: string): string {
  const next = sayCount((environmentOf(site, DEV)?.release ?? 0) + 1);
  return environment === DEV ? `This makes release ${next} in dev.` : `This makes release ${next} in dev. The redirect works in ${environment} after you promote that release.`;
}

function useRedirects(site: Site, setAdded: (change: (was: Added) => Added) => void) {
  const send = useAddRedirects(site.name);
  const done = useSiteDone(site.name);
  const base = environmentOf(site, DEV)?.release ?? 0;
  const add = (pairs: Pair[], onDone: () => void) =>
    send.mutate({ base, redirects: pairs }, {
      onSuccess: (a) => {
        setAdded((was) => ({ ...was, ...Object.fromEntries(pairs.map((p) => [p.address, p.to])) }));
        onDone();
        const back = () => undoChange(a.undo!).then(() => setAdded((was) => Object.fromEntries(Object.entries(was).filter(([address]) => !pairs.some((p) => p.address === address)))));
        done(`${pairs.length === 1 ? "Redirect" : `${sayCount(pairs.length)} redirects`} added in release ${sayCount(a.release)} of dev`, a.undo && back);
      },
    });
  return { add, busy: send.isPending, error: send.error };
}

function AddedNote({ site, environment, n }: { site: Site; environment: string; n: number }) {
  const ask = useSiteDialog();
  if (n === 0 || environment === DEV) return null;
  const after = environmentAfter(site, DEV);
  return (
    <Note tone="info" title={`${plural(n, "of them has a redirect", "of them have a redirect")} in dev.`}>
      <p>Promote dev to use {n === 1 ? "it" : "them"} in {environment}.</p>
      {after && <Button type="button" variant="outline" className="mt-1.5" onClick={() => ask({ kind: "promote", environment: after.name })}>Promote release {sayCount(environmentOf(site, DEV)?.release ?? 0)} to {after.name}…</Button>}
    </Note>
  );
}

/** Looks again at the ones whose folder did not answer. */
function Again({ site, environment, items, onItems }: { site: Site; environment: string; items: CheckedAddress[]; onItems: (items: CheckedAddress[]) => void }) {
  const check = useCheckAddresses(site.name, environment);
  const unread = items.filter((a) => a.result === "unreadable").map((a) => a.address);
  const [job, setJob] = useState<string | null>(null);
  useSiteJob<AddressCheck>(site.name, job, (ended) => {
    setJob(null);
    const now = ended.result?.items ?? [];
    onItems(items.map((a) => now.find((b) => b.address === a.address) ?? a));
  });
  return (
    <div className="grid justify-items-start gap-1">
      <p>{unread.length === 1 ? "This address" : "These addresses"} could not be checked just now.</p>
      <Button type="button" variant="outline" busy={(check.isPending || job !== null) && "Checking…"} onClick={() => check.mutate(unread.join("\n"), { onSuccess: (j) => setJob(j.id) })}>Check again</Button>
      {check.isError && <p role="alert">{wordsOf(check.error)}</p>}
    </div>
  );
}

const holds = (a: CheckedAddress, q: string) => a.address.toLowerCase().includes(q.trim().toLowerCase());

function Addresses({ items, added, may, onAsk, onSimilar }: { items: CheckedAddress[]; added: Added; may: boolean; onAsk: (addresses: string[]) => void; onSimilar: (pairs: Pair[]) => void }) {
  const [q, setQ] = useState("");
  const [most, setMost] = useState(PAGE);
  const [chosen, setChosen] = useState<string[]>([]);
  const found = items.filter((a) => holds(a, q));
  const shown = found.slice(0, most);
  const selected = chosen.filter((a) => added[a] === undefined);
  const left = found.length - most;
  return (
    <section className="grid grid-cols-[minmax(0,1fr)] gap-2">
      {items.length > 10 && <SearchInput value={q} onChange={(e) => { setQ(e.target.value); setMost(PAGE); }} placeholder="Search these addresses" aria-label="Search these addresses" />}
      {may && <Together found={found} shown={shown} added={added} selected={selected} onChosen={setChosen} onAsk={onAsk} onSimilar={onSimilar} />}
      <ul>
        {shown.map((a) => <Line key={a.address} item={a} to={added[a.address]} may={may} chosen={selected.includes(a.address)} onChoose={(on) => setChosen(on ? [...selected, a.address] : selected.filter((x) => x !== a.address))} onAsk={() => onAsk([a.address])} />)}
        {found.length === 0 && <li className="py-1.5 text-muted-foreground">No address has {quoted(q.trim())}.</li>}
      </ul>
      {left > 0 && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setMost(most + PAGE)}>Show {Math.min(PAGE, left)} more{left > PAGE && `. ${sayCount(left)} are left`}</Button>}
    </section>
  );
}

/** What can be done with several at once. */
function Together({ found, shown, added, selected, onChosen, onAsk, onSimilar }: { found: CheckedAddress[]; shown: CheckedAddress[]; added: Added; selected: string[]; onChosen: (addresses: string[]) => void; onAsk: (addresses: string[]) => void; onSimilar: (pairs: Pair[]) => void }) {
  const open = shown.filter((a) => isOpen(a, added)).map((a) => a.address);
  const near = found.filter((a) => isOpen(a, added) && a.similar).map((a) => ({ address: a.address, to: a.similar! }));
  return (
    <>
      {selected.length > 0
        ? <Bar words={`${sayCount(selected.length)} selected`}><Button type="button" onClick={() => onAsk(selected)}>Add a redirect…</Button><Button type="button" variant="outline" onClick={() => onChosen([])}>Clear selection</Button></Bar>
        : <Near pairs={near} onSimilar={onSimilar} />}
      {open.length > 1 && <CheckField label={open.length < found.length ? `Select the ${sayCount(open.length)} shown` : `Select all ${sayCount(open.length)}`} value={open.every((a) => selected.includes(a))} onChange={(on) => onChosen(on ? open : [])} />}
    </>
  );
}

function Near({ pairs, onSimilar }: { pairs: Pair[]; onSimilar: (pairs: Pair[]) => void }) {
  if (pairs.length === 0) return null;
  const n = sayCount(pairs.length);
  const [words, act] = pairs.length === 1 ? ["For 1 address, there is a page with a similar name.", "Add this redirect…"] : [`For ${n} addresses, there is a page with a similar name.`, `Add ${n} redirects…`];
  return <Bar words={words}><Button type="button" variant="outline" onClick={() => onSimilar(pairs)}>{act}</Button></Bar>;
}

const Bar = ({ words, children }: { words: string; children: ReactNode }) => <div className="flex flex-wrap items-center gap-2 rounded-md border bg-muted px-3 py-2"><span role="status" className="min-w-40 flex-1">{words}</span>{children}</div>;

function Line({ item: a, to, may, chosen, onChoose, onAsk }: { item: CheckedAddress; to?: string; may: boolean; chosen: boolean; onChoose: (on: boolean) => void; onAsk: () => void }) {
  const near = may && a.similar ? `. Similar page: ${a.similar}` : "";
  return (
    <li className="flex items-center gap-2 border-b py-1 last:border-b-0">
      {may && !to
        ? <><CheckField className="min-w-0 flex-1 wrap-anywhere" label={a.address} help={`${sayResult(a)}${near}`} value={chosen} onChange={onChoose} /><Button type="button" variant="outline" aria-label={`Add a redirect for ${a.address}`} onClick={onAsk}>Redirect…</Button></>
        : <div className="min-w-0 flex-1 py-1 wrap-anywhere">{a.address}<span className="block text-muted-foreground">{to ? <><CircleCheck aria-hidden className="mr-1 inline size-3.5 text-ok" />Redirects to {to}</> : sayResult(a)}</span></div>}
    </li>
  );
}

const leadsAway = (text: string) => text.length <= 2048 && /^(https:\/\/[^\s/.]+(\.[^\s/.]+)+\S*|\/\S*)$/i.test(text);

/** What was typed instead of a page, where it is an address people can be sent to. */
function typedTarget(text: string): PickItem | null {
  const to = text.trim();
  return leadsAway(to) ? { id: to, name: to, detail: "Use this address" } : null;
}

function RedirectForm({ site, environment, addresses, first, redirects, onClose }: { site: Site; environment: string; addresses: string[]; first: PickItem | null; redirects: ReturnType<typeof useRedirects>; onClose: () => void }) {
  const [to, setTo] = useState(first);
  const words = addresses.length === 1 ? { title: "Add a redirect", about: addresses[0], act: "Add redirect" } : { title: `Add a redirect for ${count(addresses.length)}`, act: "Add redirects" };
  return (
    <FormSheet {...words} acting="Adding…" fault="No redirect was added" dirty={to?.id !== first?.id} busy={redirects.busy} error={redirects.error} onSubmit={() => to && redirects.add(addresses.map((address) => ({ address, to: to.id })), onClose)} onClose={onClose}>
      <p>{where(site, environment)}</p>
      <PickOneField label="Redirect to" required missing="Choose a page, or type an address." help="Visitors and search engines are sent there." value={to?.id ?? null} known={to ? [to] : []} onChange={(_, item) => setTo(item)} source={{ word: ["page", "pages"], placeholder: "Search pages, or type an address", search: pageSource(site.name, DEV), accept: typedTarget }} />
    </FormSheet>
  );
}
