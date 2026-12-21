import { useState } from "react";
import { PhoneCall } from "lucide-react";
import { useAuditEvent, useCall, usePromoteCall, useRejectCall } from "@/api/admin/hooks";
import type { CallRecord } from "@/api/admin/types";
import { EmptyState } from "@/components/patterns/EmptyState";
import { CallDetailHeader } from "./CallDetailHeader";
import { CallDetailView } from "./CallDetailView";

// useFormArguments reads the fields of a form that sent a file, which are the
// audit event's to give; any other call has none to ask for.
function useFormArguments(record?: CallRecord): Record<string, unknown> | undefined {
  const sentForm = record?.files_sent?.some((f) => f.part) ?? false;
  return useAuditEvent(sentForm && record ? record.event_id : null).data?.parameters;
}

// CallDetailPage is one recorded call opened by an operator: what ran, what it
// was for, what came of it, and the decision to publish or decline it.

export function CallDetailPage({
  callId,
  onNavigate,
  onBack,
}: {
  callId: string;
  onNavigate: (path: string) => void;
  onBack: () => void;
}) {
  const { data, isLoading, error } = useCall(callId);
  const args = useFormArguments(data);
  const promote = usePromoteCall();
  const reject = useRejectCall();
  const [actionError, setActionError] = useState<string | undefined>();

  const header = (
    <CallDetailHeader
      record={data}
      backLabel="Calls"
      onBack={onBack}
      icon={PhoneCall}
    />
  );

  if (error) {
    return (
      <div className="space-y-4">
        {header}
        <EmptyState>
          This record does not exist, or the catalog no longer holds it.
        </EmptyState>
      </div>
    );
  }

  return (
    <div className="space-y-4">
      {header}
      {isLoading || !data ? (
        <p className="text-sm text-muted-foreground">Loading...</p>
      ) : (
        <CallDetailView
          record={data}
          args={args}
          sessionPath={(sessionId) => `/admin/sessions/${encodeURIComponent(sessionId)}`}
          assetPath={(assetId) => `/admin/assets/${encodeURIComponent(assetId)}`}
          onNavigate={onNavigate}
          isActing={promote.isPending || reject.isPending}
          actionError={actionError}
          onPromote={() => {
            setActionError(undefined);
            promote.mutate(data.id, {
              onError: (err: Error) => setActionError(err.message),
            });
          }}
          onReject={(note) => {
            setActionError(undefined);
            reject.mutate(
              { id: data.id, note },
              { onError: (err: Error) => setActionError(err.message) },
            );
          }}
        />
      )}
    </div>
  );
}
