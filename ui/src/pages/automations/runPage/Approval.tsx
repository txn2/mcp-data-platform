import type { ReactNode } from "react";

import { useApproval, type ApprovalRequest } from "@/api/portal/hooks/approvals";
import { useRuns } from "@/api/automations/runs";
import type { AskedFile, Plan, RunDetail } from "@/api/automations/run";
import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { ItemLink, When } from "@/components/ui/values";
import { pathOfRef } from "@/lib/entityRefs";
import { EMPTY_LIST } from "@/lib/list";
import { plural, sayCount, sayWhen } from "@/lib/values";
import type { One } from "../page/useOne";
import { usePeople } from "../parts/useYou";
import { linkTo, toRun } from "../routes";
import { quoted } from "../words";

// A run that stopped until somebody approved something: what it wanted, who
// was asked, what they said, and the run that did the work.

const WAITED = ["waiting", "approved", "declined", "withdrawn", "expired"];
const ANSWERED: Record<string, string> = { approved: "approved it", declined: "declined it", withdrawn: "took the request back" };

const Step = ({ says, children }: { says: ReactNode; children?: ReactNode }) => (
  <li className="ml-5 list-decimal pl-1 marker:text-muted-foreground">
    <b className="font-medium wrap-anywhere">{says}</b>
    {children && <div className="text-xs text-muted-foreground wrap-anywhere">{children}</div>}
  </li>
);

function whatItSends(p: Plan, connection?: string): string {
  const sent = p.sent > 0 ? `It had sent ${sayCount(p.sent)} of them already.` : "Nothing was sent.";
  return p.calls ? `${plural(p.items || p.calls, "change")}${connection ? ` to ${quoted(connection)}` : ""}. ${sent}` : `It would write files or messages. ${sent}`;
}

function Wanted({ file, plan, connection, go }: { file?: AskedFile; plan?: Plan; connection?: string; go: One["go"] }) {
  if (file) {
    const to = pathOfRef(file.reference);
    return <Step says={<>It wants to read {to ? <ItemLink name={file.name} href={linkTo(to)} onOpen={() => go(to)} /> : quoted(file.name)}</>}>Version {sayCount(file.version)} is new and nobody had approved it.</Step>;
  }
  return <Step says="It worked out what to send">{plan && whatItSends(plan, connection)}</Step>;
}

function whoDecides(r: ApprovalRequest | undefined, nameOf: (e: string) => string): string {
  const named = (r?.approvers ?? []).filter((a) => a !== "administrators").map(nameOf);
  return named.length ? `${named.join(", ")} or an administrator` : "An administrator";
}

interface AnswerProps {
  run: RunDetail;
  request?: ApprovalRequest;
  nameOf: (e: string) => string;
}

function Decided({ run, request: r, nameOf }: AnswerProps) {
  const who = r?.decided_by ? nameOf(r.decided_by) : "Somebody";
  return <Step says={`${who} ${ANSWERED[run.status]}`}>{r?.decided_at && <When at={r.decided_at} />}{r?.decision_comment && `: “${r.decision_comment}”`}</Step>;
}

function Answer(props: AnswerProps) {
  const { run, request: r, nameOf } = props;
  if (run.status === "waiting") return <Step says="It waits for approval">{whoDecides(r, nameOf)} can decide{r?.expires_at ? `, until ${sayWhen(new Date(r.expires_at))}` : ""}.</Step>;
  if (run.status === "expired") return <Step says="Nobody decided in time">Nothing was sent.</Step>;
  return <Decided {...props} />;
}

/** The run that went on after the approval. */
function useNext(run: RunDetail, request?: ApprovalRequest): string | undefined {
  const known = request?.plan?.result?.run_id;
  const list = useRuns({ ...EMPTY_LIST, filters: { started_by: ["approval"] } }, run.script_id, run.status === "approved" && request !== undefined && !known);
  return known ?? list.rows.find((r) => r.created_at > run.created_at)?.id;
}

function sayDone(result: NonNullable<ApprovalRequest["plan"]>["result"]): string {
  if (!result) return "Another run did the work";
  const all = plural(result.of, "change");
  return `Another run sent ${result.sent === result.of ? `the ${all}` : `${sayCount(result.sent)} of ${all}`}`;
}

function Went({ to, request, go }: { to: string; request?: ApprovalRequest; go: One["go"] }) {
  return <Step says={sayDone(request?.plan?.result)}><ItemLink name="Open that run" href={linkTo(to)} onOpen={() => go(to)} /></Step>;
}

/** What the run waited for. Nothing for one that waited for nobody. */
export function Approval(props: { run: RunDetail; one: One }) {
  return WAITED.includes(props.run.status) ? <Waited {...props} /> : null;
}

function Waited({ run, one }: { run: RunDetail; one: One }) {
  const { go, base } = one;
  const request = useApproval(run.request_id ?? "").data;
  const next = useNext(run, request);
  const nameOf = usePeople([request?.decided_by, ...(request?.approvers ?? [])]);
  return (
    <DocumentCard title="Approval">
      <ol className="grid gap-2">
        <Wanted file={run.files?.find((f) => !f.approved)} plan={run.plan} connection={request?.connection} go={go} />
        <Answer run={run} request={request} nameOf={nameOf} />
        {next && <Went to={toRun(run.script_id, next, base)} request={request} go={go} />}
      </ol>
      {request && <div><Button type="button" variant="outline" onClick={() => go(`/approvals/${encodeURIComponent(request.id)}`)}>{run.status === "waiting" ? "Open the request" : "Open the decided request"}</Button></div>}
    </DocumentCard>
  );
}
