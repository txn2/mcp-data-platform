import { Note } from "@/components/ui/say";
import { PageLink } from "../parts";
import type { Navigate } from "../words";
import { SETTINGS } from "./words";

/** What the settings do not say yet, and what that does to people who add a domain. */
export function Missing({ record, addresses, onNavigate }: { record: boolean; addresses: boolean; onNavigate: Navigate }) {
  if (record && addresses) return null;
  const link = <PageLink to={SETTINGS} onNavigate={onNavigate} className="inline underline underline-offset-2 max-md:min-h-0">Open site settings</PageLink>;
  return record
    ? <Note tone="warn" title="DNS records cannot be verified">Enter the addresses of this portal in the settings for sites. {link}</Note>
    : <Note tone="warn" title="DNS instructions are missing">Enter the host name and addresses for DNS records in the settings for sites. {link}</Note>;
}
