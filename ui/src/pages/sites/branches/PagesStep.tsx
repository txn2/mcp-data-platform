import { useState } from "react";
import { useMutation } from "@tanstack/react-query";

import { useSiteDone } from "@/api/sites/base";
import { pageSource } from "@/api/sites/addresses";
import { chooseRedirects, leaveGone, type BranchCheck, type MissingPage } from "@/api/sites/branches";
import { DEV, type Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import { Quiet } from "../parts";
import { wordsOf } from "../words";
import { isMissing } from "./openItems";
import { FIRST_ROWS, goToStep, Of, ShowMore, ShowFinished, Step } from "./Step";

const STEP = "pages-step";

/** Puts pages back to the answer they had. */
async function putBack(site: string, pages: MissingPage[]) {
  await chooseRedirects(site, pages.map((p) => ({ page: p.page, to: p.chosen ?? "" })));
  for (const p of pages.filter((x) => x.left_gone)) await leaveGone(site, p.page, true);
}

function titleOf(check: BranchCheck, open: number): string {
  if (check.missing_total === 0) return "No pages are missing";
  return open ? `${plural(open, "page is", "pages are")} missing in this branch` : "All old links are redirected";
}

/** Step 2: the addresses of the original that the branch has no page for. */
export function PagesStep({ site, check, may }: { site: Site; check: BranchCheck; may: boolean }) {
  const [all, setAll] = useState(false);
  const [shown, setShown] = useState(FIRST_ROWS);
  const [choosing, setChoosing] = useState<MissingPage | null>(null);
  const done = useSiteDone(site.name);
  const use = useMutation({ mutationFn: (pages: MissingPage[]) => chooseRedirects(site.name, pages.map((p) => ({ page: p.page, to: p.similar! }))) });
  const open = check.missing_pages.filter(isMissing);
  const suggested = open.filter((p) => p.similar);
  const rows = all ? check.missing_pages : open;
  const accept = (pages: MissingPage[]) => use.mutate(pages, {
    onSuccess: () => {
      done(pages.length === 1 ? `${pages[0]!.page} redirects to ${pages[0]!.similar}` : `${plural(pages.length, "redirect")} added`, () => putBack(site.name, pages));
      goToStep(STEP);
    },
  });
  const saving = use.isPending && use.variables.length > 1;
  const useAll = may && suggested.length > 1 && <Button type="button" variant="outline" busy={saving && "Saving…"} disabled={use.isPending} onClick={() => accept(suggested)}>Use {plural(suggested.length, "suggestion")}</Button>;
  return (
    <Step number={2} id={STEP} title={titleOf(check, open.length)} finished={open.length === 0} action={useAll}>
      <PagesIntro check={check} open={open.length} />
      {use.error && <Note tone="error" title="Your choice could not be saved">{wordsOf(use.error)}</Note>}
      {rows.length > 0 && <ul aria-label="Missing pages" className="divide-y border-y">{rows.slice(0, shown).map((p) => <Row key={p.page} page={p} may={may} waiting={use.isPending} onUse={() => accept([p])} onChoose={() => setChoosing(p)} />)}</ul>}
      <ShowMore total={rows.length} shown={shown} onShown={setShown} />
      {check.missing_total > check.missing_pages.length && <p className="text-muted-foreground">The first {sayCount(check.missing_pages.length)} of {sayCount(check.missing_total)} pages are listed.</p>}
      <ShowFinished n={check.missing_pages.length - open.length} word="page" shown={all} onShown={setAll} />
      {choosing && <OldLinkSheet site={site} page={choosing} onClose={() => setChoosing(null)} onDone={(text) => { done(text, () => putBack(site.name, [choosing])); setChoosing(null); goToStep(STEP); }} />}
    </Step>
  );
}

function PagesIntro({ check, open }: { check: BranchCheck; open: number }) {
  if (check.missing_total === 0) return <p>Every page of {check.original} exists in this branch or has a redirect.</p>;
  return open > 0 && <p className="text-muted-foreground">These pages exist in {check.original} but not in this branch. Choose what old links to these pages show.</p>;
}

function sayAnswer(p: MissingPage): string {
  if (p.chosen) return `Redirects to ${p.chosen}`;
  if (p.left_gone) return "Shows “Not found”";
  return p.similar ? `Suggestion: ${p.similar}` : "No similar page was found";
}

function Row({ page: p, may, waiting, onUse, onChoose }: { page: MissingPage; may: boolean; waiting: boolean; onUse: () => void; onChoose: () => void }) {
  const open = isMissing(p);
  return (
    <li className="flex flex-wrap items-center gap-x-3 gap-y-1.5 py-2">
      <div className="min-w-40 flex-1">
        <span className="font-mono text-code wrap-anywhere">{p.page}</span>
        <Quiet className="block wrap-anywhere">{sayAnswer(p)}</Quiet>
      </div>
      {may && (
        <span className="flex flex-wrap gap-2">
          {open && p.similar && <Button type="button" variant="outline" disabled={waiting} onClick={onUse}>Use suggestion<Of path={p.page} /></Button>}
          <Button type="button" variant="outline" disabled={waiting} onClick={onChoose}>{open ? "Choose…" : "Change…"}<Of path={p.page} /></Button>
        </span>
      )}
    </li>
  );
}

type Way = "to" | "gone";

function OldLinkSheet({ site, page: p, onClose, onDone }: { site: Site; page: MissingPage; onClose: () => void; onDone: (text: string) => void }) {
  const first: { way: Way; to: string | null } = { way: p.left_gone ? "gone" : "to", to: p.chosen ?? p.similar ?? null };
  const [form, setForm] = useState(first);
  const save = useMutation({ mutationFn: () => (form.way === "gone" ? leaveGone(site.name, p.page, true) : chooseRedirects(site.name, [{ page: p.page, to: form.to! }])) });
  const send = () => save.mutate(undefined, { onSuccess: () => onDone(form.way === "gone" ? `${p.page} shows “Not found”` : `${p.page} redirects to ${form.to}`) });
  return (
    <FormSheet title="Old link" about={p.page} act="Save" acting="Saving…" fault="Your choice could not be saved" dirty={form.way !== first.way || form.to !== first.to} busy={save.isPending} error={save.error} onSubmit={send} onClose={onClose}>
      <RadioField<Way> label="Visitors to this address" value={form.way} onChange={(way) => setForm({ ...form, way })} options={[{ value: "to", label: "Redirect to another page" }, { value: "gone", label: "Show “Not found”", help: "Use this if there is no equivalent page." }]} />
      {form.way === "to" && <PickOneField label="Page" required missing="Select a page." value={form.to} known={form.to ? [{ id: form.to, name: form.to }] : []} onChange={(to) => setForm({ ...form, to })} source={{ word: ["page", "pages"], placeholder: "Search pages in this branch", search: pageSource(site.name, DEV) }} />}
    </FormSheet>
  );
}
