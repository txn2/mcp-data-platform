import { AccessRequests, type AskedAccess } from "@/components/ui/access-request";
import {
  useAccessRequests,
  useDecideAccessRequest,
  type AccessRequest,
  type AccessTargetType,
} from "@/api/portal/hooks";

const KIND: Record<AccessRequest["target_type"], string> = { asset: "Asset", collection: "Collection", prompt: "Prompt", resource: "Resource", site: "Site", portal: "The portal", section: "A section of the portal" };

function asked(r: AccessRequest, named: boolean): AskedAccess {
  return {
    id: r.id,
    email: r.requester_email,
    at: r.created_at,
    message: r.message,
    wanted: r.wanted === "editor" ? "editor" : "viewer",
    gone: r.gone,
    viewOnly: r.target_type === "site",
    item: named ? { kind: KIND[r.target_type], name: r.target_name || `this ${r.target_type}` } : undefined,
  };
}

/**
 * AccessRequestsList is the requests for access waiting on the reader (#2090),
 * all of them or one item's, each answered in one step.
 */
export function AccessRequestsList({ target }: { target?: { type: AccessTargetType; id: string } }) {
  const { data } = useAccessRequests(target);
  const { mutateAsync } = useDecideAccessRequest();
  return (
    <AccessRequests
      quiet
      tellsWhy
      id="access-requests"
      title="Asking for access"
      requests={(data?.requests ?? []).map((r) => asked(r, !target))}
      onDecide={(r, decision, reason) => mutateAsync({ id: r.id, decision, reason })}
    />
  );
}
