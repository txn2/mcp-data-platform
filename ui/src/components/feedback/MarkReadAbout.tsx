import { useMarkReadAbout } from "@/api/portal/hooks";

/** MarkReadAbout marks the reader's notifications about an item read (#2906).
 *  A page renders it once the item has loaded, beside RecordOpen. */
export function MarkReadAbout({ id }: { id: string }) {
  useMarkReadAbout(id);
  return null;
}
