import { sortNames } from "@/lib/sortByName";

// An application's exported bundle (#2411), as the import dialog reads it.
// Re-exported by ./applications.

/** The names a bundle refers to that may differ on the importing deployment. */
export interface ApplicationBundleNames {
  connections?: string[];
  secrets?: string[];
  sources?: string[];
  bot_checks?: string[];
}

/** The part of an exported bundle the import dialog reads. */
export interface ApplicationBundle {
  application?: { name?: string; description?: string };
  release?: number;
  names?: ApplicationBundleNames;
  [key: string]: unknown;
}

/** attachmentName reads the filename a Content-Disposition header names. */
export function attachmentName(header: string | null): string | undefined {
  if (!header) return undefined;
  const match = header.match(/filename="?([^";]+)"?/i);
  return match?.[1];
}

/** bundleNames lists every name a bundle refers to, sorted and once. */
export function bundleNames(bundle: ApplicationBundle): string[] {
  const n = bundle.names ?? {};
  const all = [
    ...(n.connections ?? []),
    ...(n.secrets ?? []),
    ...(n.sources ?? []),
    ...(n.bot_checks ?? []),
  ];
  return sortNames(new Set(all));
}
