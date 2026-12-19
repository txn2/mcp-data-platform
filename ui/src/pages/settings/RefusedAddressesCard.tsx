import { ShieldBan } from "lucide-react";
import { useSystemInfo } from "@/api/admin/hooks";
import { SettingsCard } from "./panels";
import { ErrorBanner } from "./settingsChrome";

// RefusedAddressesCard lists the address ranges the deployment refuses to
// fetch from (#3181). It is file configuration, egress.deny_cidrs, so the
// card only reads it.
export function RefusedAddressesCard() {
  const { data: info, isLoading, error, refetch } = useSystemInfo();
  return (
    <SettingsCard
      icon={ShieldBan}
      title="Refused addresses"
      description="Address ranges the platform never connects to when it fetches something for a person, script, document or site."
    >
      {error && <ErrorBanner message={error.message} onRetry={() => void refetch()} />}
      {isLoading && <p className="text-sm text-muted-foreground">Loading…</p>}
      {info && (
        <div className="space-y-3 text-sm text-muted-foreground">
          <Ranges ranges={info.egress_deny_cidrs ?? []} />
          <details open>
            <summary className="cursor-pointer text-foreground">Always refused</summary>
            <p className="mt-1.5">
              Loopback, private, carrier-grade NAT, link-local, multicast and cloud metadata addresses, and internal host
              names. A feature&apos;s own allow list can admit some of these.
            </p>
          </details>
          <p>Connections an administrator registers are not checked against this list.</p>
          <p>
            Set in the configuration file as <span className="font-mono">egress.deny_cidrs</span>. A change there applies
            after a restart.
          </p>
        </div>
      )}
    </SettingsCard>
  );
}

function Ranges({ ranges }: { ranges: string[] }) {
  if (ranges.length === 0) return <p className="text-foreground">No ranges are listed.</p>;
  return (
    <>
      <h3 className="font-semibold text-foreground">Refused by this deployment ({ranges.length})</h3>
      <ul aria-label="Refused ranges" className="divide-y rounded-md border text-foreground">
        {ranges.map((range) => (
          <li key={range} className="break-all px-3.5 py-2 font-mono">
            {range}
          </li>
        ))}
      </ul>
      <p>These win over every allow list.</p>
    </>
  );
}
