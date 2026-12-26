import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { toastWithUndo } from "@/api/changes";
import { updateFile, type FileUpdate } from "@/api/portal/hooks/fileActions";
import { againFiles, type FileRow } from "@/api/portal/hooks/resourceList";
import { useResource } from "@/api/resources/hooks";
import type { IndexPolicy, Resource } from "@/api/resources/types";
import { DateTimeField } from "@/components/ui/date-field";
import { PickManyField } from "@/components/ui/picker";
import { TextAreaField, TextField } from "@/components/ui/text-field";
import { homeZone, momentOf, wallTime } from "@/lib/fieldTime";
import { useSending } from "@/lib/useSending";
import { useTagSource } from "@/pages/assets/parts/tagSource";
import { hasSiteTimes, sitesSentence } from "../parts/siteTimesFormat";
import { FormSheet, IncludeField, SEARCH_CHOICES } from "./FileForms";

const ENDING = /\.[a-z0-9]{1,5}$/i;

const sameTags = (a: string[], b: string[]) => a.length === b.length && a.every((t) => b.includes(t));

/** When sites show the file, on the reader's own clock. "" is no time. */
interface Times {
  from: string;
  until: string;
}

const onClock = (at?: string | null) => (at ? wallTime(new Date(at), homeZone()) : "");
const instant = (typed: string) => momentOf(typed, homeZone())?.at.toISOString() ?? "";
const timesOf = (file?: Pick<Resource, "visible_from" | "visible_until">): Times => ({ from: onClock(file?.visible_from), until: onClock(file?.visible_until) });

/** Only the times that were changed are sent: a stored one can be more exact than the field shows. */
const timesSent = (now: Times, was: Times): FileUpdate => ({
  ...(now.from !== was.from && { visible_from: instant(now.from) }),
  ...(now.until !== was.until && { visible_until: instant(now.until) }),
});
const endsBefore = ({ from, until }: Times) => Boolean(from && until) && instant(until) <= instant(from);

interface More {
  index: IndexPolicy;
  times: Times;
}
const moreOf = (file?: Resource): More => ({ index: file?.index_policy ?? "full", times: timesOf(file) });

const sentOf = (now: More, was: More): FileUpdate => ({ ...(now.index !== was.index && { index: now.index }), ...timesSent(now.times, was.times) });
/** The same fields as they were. */
const backOf = (update: FileUpdate, was: More, file?: Resource): FileUpdate => ({
  ...("index" in update && { index: was.index }),
  ...("visible_from" in update && { visible_from: file?.visible_from ?? "" }),
  ...("visible_until" in update && { visible_until: file?.visible_until ?? "" }),
});

/** What is changed about a file besides its name, description and tags. */
function useMore(whole: Resource | undefined) {
  const [index, setIndex] = useState<IndexPolicy | null>(null);
  const [typed, setTyped] = useState<Times | null>(null);
  const was = moreOf(whole);
  const now: More = { index: index ?? was.index, times: typed ?? was.times };
  const update = sentOf(now, was);
  const back = backOf(update, was, whole);
  return { ...now, setIndex, setTimes: setTyped, update, back, changed: Object.keys(update).length > 0, wrong: endsBefore(now.times) };
}

function OnSites({ file, times, wrong, onChange }: { file: Resource; times: Times; wrong: boolean; onChange: (times: Times) => void }) {
  return (
    <fieldset className="grid grid-cols-[minmax(0,1fr)] gap-3">
      <legend className="mb-1 font-semibold">On sites</legend>
      <p className="text-muted-foreground">{file.on_sites ? sitesSentence(file.on_sites) : "No site currently uses this file as a page."} Set times to limit when the page is visible. Changes take effect within a minute.</p>
      <DateTimeField label="Visible from" help="Leave empty to show the page immediately." value={times.from} onChange={(from) => onChange({ ...times, from })} />
      <DateTimeField label="Visible until" help="Leave empty for no end date." value={times.until} onChange={(until) => onChange({ ...times, until })} error={wrong ? "This is before “Visible from”. Choose a later time." : undefined} />
    </fieldset>
  );
}

const ending = (name: string) => ENDING.exec(name)?.[0];
const checkEnding = (name: string) => (v: string) => {
  const kept = ending(name);
  return kept && !v.trim().toLowerCase().endsWith(kept.toLowerCase()) ? `Keep the extension “${kept}”. Programs use it to recognize the file type.` : "";
};

/** The name, description and tags of one file, how search finds it, and when sites show it. */
export function EditFileSheet({ item: { row }, onClose, onDone }: { item: { row: Pick<FileRow, "id" | "name" | "description" | "tags" | "updated_at"> }; onClose: () => void; onDone: () => void }) {
  const qc = useQueryClient();
  const { data: whole } = useResource(row.id);
  const [name, setName] = useState(row.name);
  const [text, setText] = useState(row.description ?? "");
  const [tags, setTags] = useState(row.tags);
  const more = useMore(whole);
  const source = useTagSource();
  const state = useSending("Your changes could not be saved");
  const was = { display_name: row.name, description: row.description ?? "", tags: row.tags };
  const now = { display_name: name.trim(), description: text.trim(), tags };
  const done = () => {
    againFiles(qc);
    toastWithUndo("Saved", () => updateFile(row.id, { ...was, ...more.back }), () => againFiles(qc));
    onDone();
  };
  const save = () => {
    if (!more.wrong) state.run(() => updateFile(row.id, { ...now, ...more.update }, row.updated_at), { onDone: done });
  };
  const dirty = [name !== row.name, text !== was.description, !sameTags(tags, row.tags), more.changed].some(Boolean);
  return (
    <FormSheet title="Name, description and tags" about={<span className="wrap-anywhere">{row.name}</span>} act="Save" doing="Saving…" state={state} dirty={dirty} onClose={onClose} onSubmit={save}>
      <TextField label="Name" required max={200} value={name} onChange={setName} check={checkEnding(row.name)} />
      <TextAreaField label="Description" required help="Describe the contents of the file. The description appears in search results." max={2000} rows={4} value={text} onChange={setText} />
      <PickManyField label="Tags" help="Select existing tags or enter new ones. Up to 20." max={20} source={source} value={tags} onChange={setTags} />
      {whole && <IncludeField value={more.index} onChange={more.setIndex} options={SEARCH_CHOICES} />}
      {whole && hasSiteTimes(whole) && <OnSites file={whole} times={more.times} wrong={more.wrong} onChange={more.setTimes} />}
    </FormSheet>
  );
}
