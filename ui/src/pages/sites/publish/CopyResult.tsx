import { useState } from "react";

import { undoChange } from "@/api/changes";
import { useSiteDone } from "@/api/sites/base";
import type { SiteJob } from "@/api/sites/jobs";
import { usePortalForms, useReplaceForms } from "@/api/sites/publish";
import { DEV, environmentOf, type Site } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { plural, sayCount } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import { quoted } from "../words";

const FIRST = 5;
const MORE = 20;

/** What a copy leaves to do: forms that still send elsewhere, and what is missing. */
export function CopyResult({ site, job }: { site: Site; job: SiteJob }) {
  const [chosen, setChosen] = useState<Record<string, string | undefined>>({});
  const [asking, setAsking] = useState<string | null>(null);
  const open = job.forms.filter((f) => !chosen[f.page]);
  return (
    <>
      {(job.left_over ?? 0) > 0 && <Note tone="warn" title={`${plural(job.left_over!, "address", "addresses")} ${job.left_over === 1 ? "was" : "were"} not copied, because the limit is reached.`}>An administrator can raise the limit.</Note>}
      {job.forms.length > 0 && (
        <section className="grid gap-1">
          <h3 className="font-semibold">{plural(job.forms.length, "page has", "pages have")} a form</h3>
          <p className="text-muted-foreground">{open.length === 0 ? "Submissions are now received in this portal." : open.length < job.forms.length ? `Submissions of ${open.length} of ${job.forms.length} forms are still sent to the old website.` : "Submissions are still sent to the old website. Select a form in this portal to receive them here. Each change creates a new release in dev."}</p>
          <ul>{job.forms.map(({ page }) => (
            <li key={page} className="flex flex-wrap items-center gap-2 border-b py-1.5 last:border-b-0">
              <span className="min-w-0 flex-1 font-mono text-code wrap-anywhere">{page}</span>
              <span className="text-muted-foreground">{chosen[page] ?? "Old website"}</span>
              <Button type="button" variant="outline" aria-label={`${chosen[page] ? "Change" : "Select"} form for ${page}`} onClick={() => setAsking(page)}>{chosen[page] ? "Change…" : "Select form…"}</Button>
            </li>
          ))}</ul>
        </section>
      )}
      <Skipped job={job} />
      {asking && <ChooseForm site={site} page={asking} value={chosen[asking]} onClose={() => setAsking(null)} onDone={(form) => setChosen((was) => ({ ...was, [asking]: form }))} />}
    </>
  );
}

function Skipped({ job }: { job: SiteJob }) {
  const [most, setMost] = useState(FIRST);
  const { skipped, skipped_count: n } = job;
  if (n === 0) return <p>All pages and files were copied.</p>;
  const rest = skipped.length - most;
  return (
    <section className="grid gap-1">
      <h3 className="font-semibold">{plural(n, "address", "addresses")} could not be copied</h3>
      <p className="text-muted-foreground">Check whether the site needs {n === 1 ? "this address" : "these addresses"}.</p>
      <ul>{skipped.slice(0, most).map((s) => <li key={s.address} className="border-b py-1.5 wrap-anywhere last:border-b-0"><span className="font-mono text-code">{s.address}</span><span className="block text-muted-foreground">{s.reason}</span></li>)}</ul>
      {rest > 0 && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" onClick={() => setMost(most + MORE)}>Show {Math.min(MORE, rest)} more{rest > MORE ? ` (${sayCount(rest)} remaining)` : ""}</Button>}
      {rest <= 0 && n > skipped.length && <p className="text-muted-foreground">The first {sayCount(skipped.length)} are listed.</p>}
    </section>
  );
}

function ChooseForm({ site, page, value, onClose, onDone }: { site: Site; page: string; value?: string; onClose: () => void; onDone: (form: string | undefined) => void }) {
  const [form, setForm] = useState<string | null>(value ?? null);
  const forms = usePortalForms(site.name);
  const replace = useReplaceForms(site.name);
  const done = useSiteDone(site.name);
  const base = environmentOf(site, DEV)?.release ?? 0;
  const save = () => form && replace.mutate({ base, forms: { [page]: form } }, {
    onSuccess: (a) => { onDone(form); onClose(); done(`${page} now uses the form ${quoted(form)}. dev has release ${sayCount(a.release)}`, a.undo && (() => undoChange(a.undo!).then(() => onDone(value)))); },
  });
  return (
    <FormSheet title="Select a form" about={page} act="Use form" acting="Saving…" fault="The form could not be changed" dirty={form !== (value ?? null)} busy={replace.isPending} error={replace.error} onSubmit={save} onClose={onClose}>
      <p>This form replaces the form on the copied page.</p>
      <PickOneField label="Form in this portal" required missing="Select a form." value={form} onChange={setForm} source={{ word: ["form", "forms"], placeholder: "Search forms", items: (forms.data?.forms ?? []).map((name) => ({ id: name, name })), loading: forms.isLoading, failed: forms.isError, onRetry: () => void forms.refetch(), whenEmpty: "There are no forms yet. An administrator can create one in Automations." }} />
    </FormSheet>
  );
}
