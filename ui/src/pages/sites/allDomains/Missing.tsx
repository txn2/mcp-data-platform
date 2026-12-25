import { Note } from "@/components/ui/say";
import { PageLink } from "../parts";
import type { Navigate } from "../words";
import { SETTINGS } from "./words";

/** What the settings do not say yet, and what that does to people who add a domain. */
export function Missing({ record, addresses, onNavigate }: { record: boolean; addresses: boolean; onNavigate: Navigate }) {
  if (record && addresses) return null;
  const link = <PageLink to={SETTINGS} onNavigate={onNavigate} className="inline underline underline-offset-2 max-md:min-h-0">Open the settings for sites</PageLink>;
  return record
    ? <Note tone="warn" title="The portal cannot tell whether a domain points to the right server.">Enter the addresses of this portal in the settings for sites. {link}</Note>
    : <Note tone="warn" title="People who add a domain do not see which DNS record to create.">Enter the name and the addresses that domains point to in the settings for sites. {link}</Note>;
}
