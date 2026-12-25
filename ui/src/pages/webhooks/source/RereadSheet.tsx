import { useState } from "react";

import { useRereadCount, useStartReread } from "@/api/admin/hooks/webhookSource";
import { Button } from "@/components/ui/button";
import { ListField } from "@/components/ui/choice-field";
import { DateField } from "@/components/ui/date-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import { sayDay } from "./RereadCard";
import { Row, Soft } from "./parts";

const FARTHEST = 365;
const BACK: [string, number][] = [["Last week", 7], ["Last month", 30], ["As far back as possible", FARTHEST]];

const two = (n: number) => String(n).padStart(2, "0");
/** The day some days ago where the reader is: 2026-12-17. */
export function dayBefore(days: number, now = new Date()): string {
  const d = new Date(now);
  d.setDate(d.getDate() - days);
  return `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
}

export function checkDay(day: string): string {
  if (day > dayBefore(0)) return "Choose a day that is not later than today.";
  return day < dayBefore(FARTHEST) ? `Choose ${sayDay(dayBefore(FARTHEST))} or later.` : "";
}

function HowMany({ source, folder, since }: { source: string; folder: string; since: string }) {
  const good = since !== "" && !checkDay(since);
  const { data, isFetching, isError } = useRereadCount(source, { folder, since }, good);
  if (!good) return null;
  if (isFetching && !data) return <Soft>Counting the messages…</Soft>;
  if (isError || !data) return <Soft>The messages could not be counted. The folder can be read all the same.</Soft>;
  if (data.messages > data.at_once) return <Note tone="warn" title={`There are ${sayCount(data.messages)} messages from this day on.`}>At most {sayCount(data.at_once)} are read, the oldest first. After that you can go on from the day it stopped at.</Note>;
  return <Soft>{data.messages ? `There ${data.messages === 1 ? "is" : "are"} ${plural(data.messages, "message")} from this day on.` : "There are no messages from this day on."}</Soft>;
}

interface Start { folder: string; since?: string }

/** One folder of its own is chosen already: the one that was read before, from the day it stopped at. */
const startWith = (folders: string[], start?: Start) => ({
  folder: start && folders.includes(start.folder) ? start.folder : (folders[0] ?? ""),
  since: start?.since ?? dayBefore(7),
});

/** Reads the messages of a folder once more, under the rules as they are now. */
export function RereadSheet({ source, folders, start, onClose }: { source: string; folders: string[]; start?: Start; onClose: () => void }) {
  const [was] = useState(() => startWith(folders, start));
  const [folder, setFolder] = useState(was.folder);
  const [since, setSince] = useState(was.since);
  const begin = useStartReread(source);
  const wrong = since === "" || checkDay(since) !== "";
  const submit = () => {
    if (wrong) return;
    begin.mutate({ folder, since }, { onSuccess: () => { onClose(); toast({ text: `${folder} is being read again` }); } });
  };
  return (
    <Sheet
      open
      kind="small"
      title="Read a folder again"
      about={source}
      dirty={folder !== was.folder || since !== was.since}
      busy={begin.isPending}
      onClose={onClose}
      onSubmit={submit}
      failure={begin.error && <Note tone="error" title="It was not started.">{begin.error.message}</Note>}
      footer={<><Button type="button" variant="outline" disabled={begin.isPending} onClick={onClose}>Cancel</Button><Button type="submit" busy={begin.isPending && "Starting…"}>Read it</Button></>}
    >
      <p>Messages that the rules allow now are stored. Nothing is stored twice, and new mail goes on arriving.</p>
      <ListField label="Folder" required value={folder} onChange={setFolder} options={folders.map((f) => ({ value: f, label: f }))} />
      <DateField label="From" required value={since} onChange={setSince} check={checkDay} help={`Up to ${FARTHEST} days back.`} />
      <Row>{BACK.map(([label, days]) => <Button key={days} type="button" variant="outline" aria-pressed={since === dayBefore(days)} onClick={() => setSince(dayBefore(days))}>{label}</Button>)}</Row>
      <HowMany source={source} folder={folder} since={since} />
    </Sheet>
  );
}
