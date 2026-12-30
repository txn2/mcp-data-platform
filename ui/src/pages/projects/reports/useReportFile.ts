import { useState } from "react";

import { readReportFile, type ReportAsked } from "@/api/portal/hooks/logReport";
import { saveBlob } from "@/lib/download";
import { toast } from "@/lib/toast";
import { fileName } from "./reportAddress";

/** Saves the entries behind a report as a CSV, one a line. `busy` is the log being written. */
export function useReportFile() {
  const [busy, setBusy] = useState("");
  const save = async (asked: ReportAsked, name: string) => {
    setBusy(asked.log);
    try {
      saveBlob(await readReportFile(asked), fileName(name));
    } catch (error) {
      toast({ text: `The CSV could not be downloaded. ${error instanceof Error ? error.message : "Try again."}` });
    } finally {
      setBusy("");
    }
  };
  return { busy, save };
}
