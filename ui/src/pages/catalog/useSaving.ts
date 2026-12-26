import { useState } from "react";

import { apiFetchRaw } from "@/api/admin/client";
import { failureMessage, saveBlob } from "@/lib/download";
import { toast } from "@/lib/toast";

/** "catalog-scans-2026-12-24.csv" */
export const fileOfToday = (what: string) => `${what}-${new Date().toISOString().slice(0, 10)}.csv`;

/** Saves files of the catalog on the reader's computer, and says when one could not be read. */
export function useSaving() {
  const [saving, setSaving] = useState(false);
  const save = async (path: string, name: string) => {
    setSaving(true);
    try {
      const answer = await apiFetchRaw(path).catch(() => null);
      if (answer?.ok) saveBlob(await answer.blob(), name);
      else toast({ text: `“${name}” could not be downloaded. ${failureMessage(answer?.status ?? null)}` });
    } finally {
      setSaving(false);
    }
  };
  return { saving, save: (path: string, name: string) => void save(path, name) };
}
