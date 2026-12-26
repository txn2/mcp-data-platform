import * as React from "react";

import { exportEvents, type EventsFile } from "@/api/admin/hooks/events";
import { Button } from "@/components/ui/button";
import { RadioField } from "@/components/ui/choice-field";
import { Sheet } from "@/components/ui/sheet";
import { whyNot } from "@/lib/discussion";
import { saveBlob } from "@/lib/download";
import { isNarrowed, type ListState } from "@/lib/list";
import { formatCount } from "@/lib/chart";
import { toast } from "@/lib/toast";
import { plural, sayDateAndHour } from "@/lib/values";

/** The most events that one file holds; the server's exportCap. */
const MOST = 10_000;

/** What a saved file holds. */
export function sayFile({ name, saved, matching, matchingCapped, oldest }: Omit<EventsFile, "file">): string {
  if (!matchingCapped && matching <= saved) return `${name} is saved. It holds ${plural(saved, "event")}.`;
  return `${name} is saved. It holds the newest ${formatCount(saved)} of ${matchingCapped ? "more than " : ""}${formatCount(matching)} events${oldest ? `, back to ${sayDateAndHour(new Date(oldest))}` : ""}.`;
}

/** Saves every event that the list's search and filters match as a file, not only the page on the screen. */
export function ExportSheet({ state, total, atLeast, onClose }: { state: ListState; total: number; atLeast: boolean; onClose: () => void }) {
  const [kind, setKind] = React.useState<"csv" | "json">("csv");
  const [busy, setBusy] = React.useState(false);
  const [failed, setFailed] = React.useState("");
  const more = atLeast || total > MOST;
  const save = async () => {
    setBusy(true);
    setFailed("");
    try {
      const done = await exportEvents(state, kind);
      saveBlob(done.file, done.name);
      onClose();
      toast({ text: sayFile(done) });
    } catch (e) {
      setFailed(whyNot(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Sheet
      open
      kind="small"
      dirty={false}
      busy={busy}
      onClose={onClose}
      onSubmit={() => void save()}
      title={more ? "Export the newest 10,000 events" : `Export ${plural(total, "event")}`}
      failure={failed && <><b>The file was not made.</b> {failed}</>}
      footer={<><Button type="button" variant="outline" onClick={onClose}>Cancel</Button><Button type="submit" busy={busy && "Making the file…"}>{failed ? "Try again" : "Export"}</Button></>}
    >
      <p className="text-soft-foreground">
        {isNarrowed(state) ? "All events that match your search and filters" : "All events"}, not only this page.
        {more && " More than 10,000 match, and one file holds at most 10,000. Choose fewer days to get the rest."} The export is noted in the record of events.
      </p>
      <RadioField
        label="Kind of file"
        value={kind}
        onChange={setKind}
        options={[
          { value: "csv", label: "CSV, for a spreadsheet", help: "One row for each event, without what was sent." },
          { value: "json", label: "JSON, for a program", help: "Everything that was recorded, with what was sent." },
        ]}
      />
    </Sheet>
  );
}
