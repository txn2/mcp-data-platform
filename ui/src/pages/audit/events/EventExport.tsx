import { useState } from "react";
import { CheckCircle2 } from "lucide-react";
import { exportAuditEvents, type AuditEventsParams, type AuditExport } from "@/api/admin/hooks";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { saveBlob } from "@/lib/download";

// The export of the events the filters match (#3557): what it will save, said
// beside the table, and what the file it saved holds. The server builds the
// file, so it is every matching event and not the page on screen.

/** The most events one export saves; the server's exportCap. */
const EXPORT_CAP = 10_000;

/** useEventExport saves the events params match and keeps what the last export came to. */
export function useEventExport(params: AuditEventsParams) {
  const [exporting, setExporting] = useState<"csv" | "json" | null>(null);
  const [saved, setSaved] = useState<AuditExport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const clear = () => {
    setSaved(null);
    setError(null);
  };
  const save = async (format: "csv" | "json") => {
    clear();
    setExporting(format);
    try {
      const done = await exportAuditEvents(params, format);
      saveBlob(done.file, done.name);
      setSaved(done);
    } catch (e) {
      setError(e instanceof Error && e.message ? e.message : "The platform could not be reached.");
    } finally {
      setExporting(null);
    }
  };
  return { exporting, saved, error, save, clear };
}

/** What Export will save, given how many events match. */
export function willSave(total: number, atLeast = false): string {
  if (total === 1) return "Export saves the 1 matching event.";
  if (atLeast || total > EXPORT_CAP) {
    return `Export saves the newest ${EXPORT_CAP.toLocaleString()} of ${total.toLocaleString()}${atLeast ? "+" : ""} matching events. Narrow the dates to save the rest.`;
  }
  return `Export saves all ${total.toLocaleString()} matching events.`;
}

/** What a saved file holds. */
export function savedText(e: Pick<AuditExport, "saved" | "matching" | "matchingCapped" | "oldest" | "name">): string {
  if (!e.matchingCapped && e.matching <= e.saved) {
    return e.saved === 1 ? "It holds the 1 matching event." : `It holds all ${e.saved.toLocaleString()} matching events.`;
  }
  const of = `${e.matchingCapped ? "more than " : ""}${e.matching.toLocaleString()}`;
  const back = e.oldest ? `, back to ${new Date(e.oldest).toLocaleString()}` : "";
  const where = e.name.endsWith(".csv") ? "The file says so in its last line." : "The file says so in its note.";
  return `It holds the newest ${e.saved.toLocaleString()} of ${of} matching events${back}. ${where}`;
}

export function ExportNote({ total, atLeast, saved, error }: { total: number; atLeast?: boolean; saved: AuditExport | null; error: string | null }) {
  return (
    <>
      {total > 0 && <p className="text-xs text-muted-foreground">{willSave(total, atLeast)}</p>}
      {saved && (
        <Alert variant="success" role="status">
          <CheckCircle2 />
          <AlertTitle>{saved.name} saved</AlertTitle>
          <AlertDescription>{savedText(saved)}</AlertDescription>
        </Alert>
      )}
      {error && (
        <Alert variant="destructive">
          <AlertTitle>The events could not be exported</AlertTitle>
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
    </>
  );
}
