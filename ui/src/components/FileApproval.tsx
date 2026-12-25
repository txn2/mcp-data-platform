import { useFileApprovals, type FileApprovalState } from "@/api/portal/hooks/approvals";
import type { StoredFileKind } from "@/api/portal/hooks/fileVersions";
import { PersonName } from "@/components/patterns/Person";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { When } from "@/components/ui/values";
import { refOf } from "@/lib/refScheme";

// Where a version of a file stands when an automation asked to have it approved
// before reading it (#2439), on the version lists of a resource and an asset. A
// version nobody asked about shows nothing, and one still waiting opens its request.

const WORDS: Record<FileApprovalState["status"], { label: string; variant: "warning" | "success" | "danger" }> = {
  pending: { label: "Waiting for approval", variant: "warning" },
  approved: { label: "Approved", variant: "success" },
  denied: { label: "Declined", variant: "danger" },
};

/** useVersionApprovals is where each version of a file stands, by its number. */
export function useVersionApprovals(kind: StoredFileKind, id: string): Map<number, FileApprovalState> {
  const { data } = useFileApprovals(id ? refOf(kind, id) : "");
  return new Map((data ?? []).map((s) => [s.version, s]));
}

export function FileApproval({ state: s, onNavigate }: { state?: FileApprovalState; onNavigate?: (path: string) => void }) {
  if (!s) return null;
  const words = WORDS[s.status];
  const request = s.status === "pending" && s.request_id;
  return (
    <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs text-muted-foreground" data-testid={`version-approval-${s.version}`}>
      <Badge variant={words.variant}>{words.label}</Badge>
      {s.decided_by && <span className="min-w-0 wrap-anywhere">by <PersonName email={s.decided_by} you="you" />{s.decided_at && <>, <When at={s.decided_at} /></>}</span>}
      {request && onNavigate && (
        <Button type="button" variant="link" className="px-0" onClick={() => onNavigate(`/approvals/${encodeURIComponent(request)}`)}>Open the request</Button>
      )}
    </div>
  );
}
