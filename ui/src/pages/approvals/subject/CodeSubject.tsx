import type { RequestPage } from "@/api/portal/hooks/requests";
import { useSources } from "@/api/portal/hooks/requestSubject";
import { CodeBlock } from "@/components/ui/code";
import { CompareCode } from "@/components/ui/compare";
import { Reading, Unseen } from "./parts";

/** The version of an automation that somebody asks for, beside the one that was approved before. */
export function CodeSubject({ page: { status, request, facts } }: { page: RequestPage }) {
  const waits = status === "pending";
  // For a decided request the version in use today can be the one it asked for.
  const before = waits ? facts.now.version ?? 0 : request.changes.approved_version;
  const read = useSources(request.script_id, before, request.version);
  const title = before ? `Changes since version ${before}, the last approved version` : `Version ${request.version}`;
  if (read.failed) return <Unseen title={title} waits={waits} trying={read.trying} onAgain={read.again} />;
  if (read.after === undefined || (before > 0 && read.before === undefined)) return <Reading title={title} />;
  if (before) return <CompareCode title={title} before={read.before ?? ""} after={read.after} none="No differences between the versions." />;
  return (
    <>
      <CodeBlock title={title} text={read.after} />
      <p className="text-xs text-muted-foreground">This is the first version submitted for approval, so there is nothing to compare.</p>
    </>
  );
}
