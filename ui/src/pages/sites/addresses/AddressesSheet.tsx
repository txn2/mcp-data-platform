import { useState } from "react";

import { readText, searchTexts, useCheckAddresses, type AddressCheck } from "@/api/sites/addresses";
import { stopJob, useSiteJob, type SiteJob } from "@/api/sites/jobs";
import { DEV, environmentOf, statusOf, type Site, type SiteEnvironment } from "@/api/sites/site";
import { Button } from "@/components/ui/button";
import { SegmentField } from "@/components/ui/choice-field";
import { JobPanel, type JobResult } from "@/components/ui/job";
import { PickOneField } from "@/components/ui/picker";
import { Loading, LoadingRows, Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextAreaField } from "@/components/ui/text-field";
import type { PickItem } from "@/lib/picker";
import { plural, sayCount } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import type { DialogProps } from "../frame/dialogs";
import { quoted, wordsOf } from "../words";
import { MOST, readList } from "./addressList";
import { AddressResults } from "./AddressResults";

/** The last check of each site and environment, to show again until the page is left. Only its maker can read it. */
const last = new Map<string, string>();

/** Which addresses of an old website lead somewhere here (#3386). */
export function AddressesSheet({ site, asked, onClose }: DialogProps) {
  const e = environmentOf(site, asked.environment ?? DEV);
  const [job, setJob] = useState<string | null>(null);
  const [list, setList] = useState<List>({ from: "text", text: "", file: null });
  if (!e) return null;
  const key = `${site.name}/${e.name}`;
  const started = (id: string) => {
    last.set(key, id);
    setJob(id);
  };
  if (job) return <Check site={site} environment={e} id={job} onClose={onClose} onAgain={() => setJob(null)} />;
  return <ListForm site={site} environment={e} list={list} onList={setList} last={last.get(key)} onStarted={started} onClose={onClose} />;
}

interface List {
  from: "text" | "file";
  text: string;
  file: PickItem | null;
}

function ListForm({ site, environment: e, list, onList, last: before, onStarted, onClose }: { site: Site; environment: SiteEnvironment; list: List; onList: (l: List) => void; last?: string; onStarted: (job: string) => void; onClose: () => void }) {
  const check = useCheckAddresses(site.name, e.name);
  const [reading, setReading] = useState(false);
  const [unread, setUnread] = useState<Error | null>(null);
  const send = async () => {
    setUnread(null);
    setReading(true);
    try {
      const text = list.from === "text" ? list.text : await readText(list.file!.id);
      check.mutate(text, { onSuccess: (job) => onStarted(job.id) });
    } catch (err) {
      setUnread(err instanceof Error ? err : new Error(wordsOf(err)));
    } finally {
      setReading(false);
    }
  };
  return (
    <FormSheet title="Check a list of addresses" about={`${quoted(site.name)}, ${e.name}, release ${sayCount(e.release)}`} act="Check addresses" acting="Starting…" fault="The list was not checked" dirty={list.text !== "" || list.file !== null} busy={reading || check.isPending} error={unread ?? check.error} onSubmit={() => void send()} onClose={onClose}>
      <p>See which addresses of an old website lead to a page here, and which are not found.</p>
      <NotShown environment={e} />
      {before && <p>You checked a list here already. <Button type="button" variant="link" className="px-1" onClick={() => onStarted(before)}>Show the result</Button></p>}
      <SegmentField label="List" value={list.from} onChange={(from) => onList({ ...list, from })} options={[{ value: "text", label: "Paste a list" }, { value: "file", label: "File in Resources" }]} />
      {list.from === "text"
        ? <div className="grid gap-1.5"><TextAreaField label="Addresses, one on each line" required missing="Paste at least one address." rows={9} help="For example /about-us or https://www.example.org/about-us. You can also paste a sitemap." check={problemOf} value={list.text} onChange={(text) => onList({ ...list, text })} /><Seen text={list.text} /></div>
        : <FromFile file={list.file} onFile={(file) => onList({ ...list, file })} />}
    </FormSheet>
  );
}

const FromFile = ({ file, onFile }: { file: PickItem | null; onFile: (file: PickItem | null) => void }) => (
  <PickOneField label="File" required missing="Choose a file." help="A text file or a CSV file with one address on each line, or a sitemap." source={{ word: ["file", "files"], placeholder: "Search text files in Resources", search: searchTexts, whenEmpty: "Resources has no text file that you can open. Paste the list instead." }} value={file?.id ?? null} known={file ? [file] : []} onChange={(_, item) => onFile(item)} />
);

/** Visitors get something else now than what the check finds. */
function NotShown({ environment: e }: { environment: SiteEnvironment }) {
  const status = statusOf(e);
  if (status === "offline") return <Note tone="info" title={`${e.name} is offline.`}>The result shows what visitors get when it is online again.</Note>;
  return status === "redirect" ? <Note tone="info" title={`${e.name} redirects all visitors to another website.`}>The result shows what they get without this redirect.</Note> : null;
}

function problemOf(text: string): string {
  const n = readList(text).addresses;
  if (n > MOST) return `The list has ${sayCount(n)} addresses. One check can have up to 5,000. Remove ${sayCount(n - MOST)}, or check the list in two parts.`;
  return n ? "" : "The list has no addresses.";
}

/** What was read of the list, while it is typed. */
function Seen({ text }: { text: string }) {
  const { addresses, twice, wrong, full, sitemap } = readList(text);
  if (addresses === 0) return <p className="text-muted-foreground">Up to 5,000 addresses.</p>;
  const n = plural(addresses, "address", "addresses");
  return (
    <p role="status" className="text-muted-foreground">
      {sitemap ? `This is a sitemap with ${n}.` : `${n}.`}
      {twice > 0 && ` ${plural(twice, "line is", "lines are")} in the list twice and ${twice === 1 ? "is" : "are"} checked once.`}
      {wrong > 0 && ` ${plural(wrong, "line is not an address", "lines are not addresses")}.`}
      {full && " For full addresses, the part after the domain is checked."}
    </p>
  );
}

/** How a check ended that has no result to show. */
function endOf(job: SiteJob<AddressCheck> | undefined, error: Error | null): { state: "running" | "stopped" | "failed"; result?: JobResult } {
  const still = "Your list is still here.";
  if (job?.status === "stopped") return { state: "stopped", result: { title: "You stopped the check", text: job.error, still } };
  if (job?.status !== "running") return { state: "failed", result: { title: "The list was not checked", text: job?.error ?? wordsOf(error), still } };
  return { state: "running" };
}

function Check({ site, environment, id, onClose, onAgain }: { site: Site; environment: SiteEnvironment; id: string; onClose: () => void; onAgain: () => void }) {
  const read = useSiteJob<AddressCheck>(site.name, id);
  const job = read.data;
  if (job?.status === "done" && job.result) return <AddressResults site={site} check={job.result} onClose={onClose} onAgain={onAgain} />;
  const starting = !job && !read.isError;
  return (
    <Sheet open kind="small" onClose={onClose} title="Check a list of addresses" about={`${quoted(site.name)}, ${environment.name}`} dirty={false} footer={<Button type="button" variant="outline" onClick={onClose}>Close</Button>}>
      {starting ? <Loading label="Starting"><LoadingRows rows={3} /></Loading> : <Progress site={site} id={id} job={job} end={endOf(job, read.error)} onStopped={() => void read.refetch()} onAgain={onAgain} />}
    </Sheet>
  );
}

function Progress({ site, id, job, end, onStopped, onAgain }: { site: Site; id: string; job?: SiteJob<AddressCheck>; end: ReturnType<typeof endOf>; onStopped: () => void; onAgain: () => void }) {
  return (
    <JobPanel
      id={id}
      className="border-0 p-0"
      {...end}
      name="Checking the addresses"
      steps={[{ name: "Looking up each address", total: job?.total || undefined, unit: "address" }]}
      at={0}
      done={job?.done}
      startedAt={job?.created_at}
      stop={{ title: "Stop the check?", text: "The results until now are not kept. Your list is still here.", act: "Stop the check", run: () => stopJob(site.name, id).then(onStopped) }}
      actions={end.state !== "running" && <Button type="button" onClick={onAgain}>Back to the list</Button>}
    />
  );
}
