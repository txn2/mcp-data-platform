import type { ApprovalRequest } from "@/api/portal/hooks/approvals";
import { folderChanges } from "@/api/portal/hooks/sites";
import { Badge } from "@/components/ui/badge";
import { formatWhen } from "@/pages/scripts/runFormat";
import { FromAgent, StatusBadges } from "./ApprovalViews";

// SiteFolderRequest is a request to serve another Resources folder at an
// address of a site environment (#2956).
export function SiteFolderRequest({ request: r }: { request: ApprovalRequest }) {
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{r.site_name}</span>
        <span className="text-sm text-muted-foreground">{r.target}</span>
        <Badge variant="warning">Folder</Badge>
        <FromAgent request={r} />
        <StatusBadges request={r} />
      </div>
      <p className="text-sm">
        Change what {r.target} of {r.site_name} shows from Resources. Asked by {r.requester_email} {formatWhen(r.created_at)}.
      </p>
      {r.reason && <p className="text-sm text-muted-foreground">“{r.reason}”</p>}
      <dl className="grid grid-cols-[minmax(4rem,auto)_1fr] gap-x-3 gap-y-1 text-sm">
        {folderChanges(r.rendering).map((c) => (
          <div key={c.prefix} className="contents">
            <dt className="font-mono text-muted-foreground">{c.prefix}</dt>
            <dd className="break-all">
              <span className="font-mono">{c.from}</span> to <span className="font-mono">{c.to}</span>
            </dd>
          </div>
        ))}
      </dl>
    </>
  );
}
