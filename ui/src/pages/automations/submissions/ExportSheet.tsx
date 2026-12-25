import { useState } from "react";

import { readExport, type FormFacts } from "@/api/automations/submissions";
import { useWork } from "@/api/automations/one";
import { Button } from "@/components/ui/button";
import { CheckField, RadioField } from "@/components/ui/choice-field";
import { Note } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { saveBlob } from "@/lib/download";
import { toast } from "@/lib/toast";
import { plural, sayCount } from "@/lib/values";
import type { One } from "../page/useOne";
import { titleOf, whyNot } from "../words";

const MOST = 10_000;

type Format = "xlsx" | "csv";

interface Props {
  one: One;
  facts: FormFacts;
  /** What the list is narrowed to, as the server is asked for it, and how many that is. */
  search: string;
  found: number;
  onClose: () => void;
}

const KINDS = [
  { value: "xlsx" as Format, label: "Excel" },
  { value: "csv" as Format, label: "CSV", help: "For other programs. An answer that starts like a formula gets an apostrophe in front, so that it is not run." },
];

/** What will be in the file. */
function Contents({ rows, facts, encrypted }: { rows: number; facts: FormFacts; encrypted: boolean }) {
  const sealed = facts.questions.filter((q) => q.encrypted).length;
  const columns = facts.questions.length - (encrypted ? 0 : sealed);
  const out = sealed > 0 && !encrypted ? ` The encrypted ${sealed === 1 ? "question is" : "questions are"} left out.` : "";
  return (
    <>
      {rows > MOST && <Note tone="warn" title={`Only the newest ${sayCount(MOST)} of ${sayCount(rows)} fit in one file`}>For the others, choose the days in the list and export those.</Note>}
      <p className="text-muted-foreground">{plural(Math.min(rows, MOST), "row")}, with {plural(columns, "question")} as columns.{out} Times are in UTC. Uploaded files are there with their name and address, not the files themselves.</p>
    </>
  );
}

/** Takes the submissions away as a spreadsheet, and says before what is in it. */
export function ExportSheet({ one, facts, search, found, onClose }: Props) {
  const narrowed = found > 0 && found !== facts.total;
  const [format, setFormat] = useState<Format>("xlsx");
  const [which, setWhich] = useState<"list" | "all">(narrowed ? "list" : "all");
  const [encrypted, setEncrypted] = useState(false);
  const work = useWork();
  const busy = work.isPending;
  const download = () =>
    work.mutate(async () => {
      const file = await readExport(one.id, format, which === "list" ? search : "", encrypted);
      const name = file.name || `${one.row.name}.${format}`;
      saveBlob(file.blob, name);
      onClose();
      toast({ text: `Downloaded: ${name}` });
    });
  return (
    <Sheet
      open
      kind="small"
      title="Export the submissions"
      about={titleOf(one.row)}
      busy={busy}
      onClose={onClose}
      onSubmit={download}
      failure={work.isError && <Note tone="error" title="The file was not made">{whyNot(work.error)}</Note>}
      footer={<><Button type="button" variant="outline" disabled={busy} onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Making the file…"}>Download</Button></>}
    >
      <RadioField label="Kind of file" value={format} onChange={setFormat} options={KINDS} />
      {narrowed && <RadioField label="Which submissions" value={which} onChange={setWhich} options={[{ value: "list", label: `Only those in the list, ${sayCount(found)}` }, { value: "all", label: `All ${sayCount(facts.total)}` }]} />}
      {facts.questions.some((q) => q.encrypted) && <CheckField label="Include the encrypted answers" help="They are readable in the file, for everyone who gets it. The portal records that you exported them." value={encrypted} onChange={setEncrypted} />}
      <Contents rows={which === "list" ? found : facts.total} facts={facts} encrypted={encrypted} />
    </Sheet>
  );
}
