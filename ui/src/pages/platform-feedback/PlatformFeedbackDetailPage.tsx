import { useState } from "react";
import { MessageSquareWarning } from "lucide-react";
import {
  usePlatformFeedbackPost,
  useResendPlatformFeedback,
  type PlatformFeedbackDelivery,
  type PlatformFeedbackDetail,
} from "@/api/admin/hooks";
import { PageHeader } from "@/components/patterns/PageHeader";
import { SectionCard } from "@/components/patterns/SectionCard";
import { relativeTime } from "@/components/provenance/parts";
import { Alert, AlertDescription } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { PlatformFeedbackStatusDialog } from "./PlatformFeedbackStatusDialog";
import {
  benefitLabel,
  closedLabel,
  deliveryLabel,
  postTitle,
  statusVariant,
} from "./platformFeedbackFormat";

// PlatformFeedbackDetailPage is one post (#2820, #2885): what the agent was
// trying to do and what blocked it, or what it observed, proposes and expects
// to gain; each report counted on it, and where it was sent.
export function PlatformFeedbackDetailPage({
  id,
  onBack,
}: {
  id: string;
  onBack: () => void;
}) {
  const { data, isLoading, error } = usePlatformFeedbackPost(id);
  const [changing, setChanging] = useState(false);

  if (isLoading)
    return <p className="text-sm text-muted-foreground">Loading...</p>;
  if (error || !data) {
    return (
      <div className="space-y-4">
        <PageHeader
          backLabel="Platform feedback"
          onBack={onBack}
          title="Platform feedback"
        />
        <Alert variant="destructive">
          <AlertDescription>
            {error?.message ?? "No such platform feedback post."}
          </AlertDescription>
        </Alert>
      </div>
    );
  }
  return (
    <div className="space-y-4">
      <PageHeader
        backLabel="Platform feedback"
        onBack={onBack}
        icon={MessageSquareWarning}
        title={postTitle(data)}
        subtitle={<Subtitle post={data} />}
        actions={
          <Button size="sm" variant="outline" onClick={() => setChanging(true)}>
            Change status
          </Button>
        }
      />
      {changing && (
        <PlatformFeedbackStatusDialog
          post={data}
          onClose={() => setChanging(false)}
        />
      )}
      <Closed post={data} />
      <div className="grid gap-4 lg:grid-cols-[1fr_22rem]">
        <SectionCard
          title={data.kind === "improvement" ? "Improvement" : "Post"}
        >
          {data.kind === "improvement" ? (
            <ImprovementFields post={data} />
          ) : (
            <BlockedFields post={data} />
          )}
          <Reports post={data} />
        </SectionCard>
        <SectionCard title="Deliveries">
          <Deliveries post={data} />
        </SectionCard>
      </div>
    </div>
  );
}

// Closed says what an agent posting this again is told: the release a done
// item shipped in, or why a declined item was declined.
function Closed({ post }: { post: PlatformFeedbackDetail }) {
  if (post.status === "done" && post.status_release) {
    return (
      <p className="rounded-md border bg-muted/40 px-3 py-2 text-sm">
        Shipped in <span className="font-mono">{post.status_release}</span>. An
        agent that posts this again is told which release has it.
      </p>
    );
  }
  if (post.status === "declined" && post.status_reason) {
    return (
      <p className="rounded-md border bg-muted/40 px-3 py-2 text-sm">
        Declined, for this reason: &ldquo;{post.status_reason}&rdquo;. An agent
        that posts this again is told the reason.
      </p>
    );
  }
  return null;
}

function ToolField({ tool }: { tool: string }) {
  return (
    <Field label="Tool">
      {tool ? <span className="font-mono text-sm">{tool}</span> : "None"}
    </Field>
  );
}

function BlockedFields({ post: data }: { post: PlatformFeedbackDetail }) {
  return (
    <dl className="grid gap-4 sm:grid-cols-2">
      <Field label="Trying to">{data.trying_to}</Field>
      <ToolField tool={data.tool} />
      <Field label="Blocked by" wide>
        {data.blocked_by}
      </Field>
      {data.suggestion && (
        <Field label="Suggestion" wide>
          {data.suggestion}
        </Field>
      )}
    </dl>
  );
}

function ImprovementFields({ post: data }: { post: PlatformFeedbackDetail }) {
  const kind = benefitLabel(data.benefit_kind);
  return (
    <dl className="grid gap-4 sm:grid-cols-2">
      <Field label="Observed" wide>
        {data.observed}
      </Field>
      <Field label="Proposal" wide>
        {data.proposal}
      </Field>
      <Field label="Benefit" wide>
        <span className="flex flex-wrap items-baseline gap-2">
          {kind && (
            <Badge variant="outline" className="font-normal">
              {kind}
            </Badge>
          )}
          <span>{data.benefit}</span>
        </span>
      </Field>
      <ToolField tool={data.tool} />
    </dl>
  );
}

function Subtitle({ post }: { post: PlatformFeedbackDetail }) {
  const first =
    post.reports.length > 0
      ? post.reports[post.reports.length - 1]!.reported_at
      : post.created_at;
  return (
    <span className="flex flex-wrap items-center gap-2">
      {post.kind === "improvement" && (
        <Badge variant="outline">Improvement</Badge>
      )}
      <Badge variant={statusVariant(post.status)}>{closedLabel(post)}</Badge>
      <span>
        Reported {post.report_count} time{post.report_count === 1 ? "" : "s"}{" "}
        from {post.personas} persona{post.personas === 1 ? "" : "s"} in{" "}
        {post.sessions} session{post.sessions === 1 ? "" : "s"}, first{" "}
        {relativeTime(first)}
      </span>
    </span>
  );
}

function Reports({ post: data }: { post: PlatformFeedbackDetail }) {
  return (
    <div className="mt-5 space-y-2">
      <h3 className="text-sm font-semibold">Reports</h3>
      <div className="overflow-x-auto">
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>When</TableHead>
              <TableHead>Persona</TableHead>
              <TableHead>Calls involved</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {data.reports.map((r, i) => (
              <TableRow key={`${r.reported_at}-${i}`}>
                <TableCell className="text-xs text-muted-foreground">
                  {relativeTime(r.reported_at)}
                </TableCell>
                <TableCell>{r.persona || "Unknown"}</TableCell>
                <TableCell className="font-mono text-xs">
                  {(r.calls ?? []).length > 0 ? (
                    (r.calls ?? []).join(", ")
                  ) : (
                    <span className="font-sans text-muted-foreground">
                      None
                    </span>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <p className="text-xs text-muted-foreground">
        Showing {data.reports.length} of {data.report_count}. Each later report
        was close enough to this post to be counted on it.
      </p>
    </div>
  );
}

function Deliveries({ post: data }: { post: PlatformFeedbackDetail }) {
  const id = data.id;
  return (
    <div className="space-y-3">
      {data.deliveries.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          Kept here only: no channel was chosen when it was posted.
        </p>
      ) : (
        data.deliveries.map((d, i) => (
          <Delivery key={`${d.channel}-${i}`} postId={id} delivery={d} />
        ))
      )}
      <p className="text-xs text-muted-foreground">
        A repeat is counted here and is not sent again. A status change is not
        sent.
      </p>
    </div>
  );
}

function Field({
  label,
  wide,
  children,
}: {
  label: string;
  wide?: boolean;
  children: React.ReactNode;
}) {
  return (
    <div className={wide ? "sm:col-span-2" : undefined}>
      <dt className="text-xs font-medium text-muted-foreground">{label}</dt>
      <dd className="mt-1 text-sm">{children}</dd>
    </div>
  );
}

function Delivery({
  postId,
  delivery: d,
}: {
  postId: string;
  delivery: PlatformFeedbackDelivery;
}) {
  const resend = useResendPlatformFeedback(postId);
  const b = deliveryLabel(d.status);
  const failed = d.status === "failed";
  return (
    <div
      className={`space-y-1 rounded-md border p-3 ${failed ? "border-red-300" : ""}`}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="text-sm font-medium">{d.channel}</span>
        <Badge variant={b.variant}>{b.label}</Badge>
      </div>
      <p className="text-xs text-muted-foreground">
        {d.sent_at ? `Sent ${relativeTime(d.sent_at)}, ` : ""}
        {d.attempts} attempt{d.attempts === 1 ? "" : "s"}.
        {d.last_error ? ` The last answer: ${d.last_error}` : ""}
      </p>
      {failed && (
        <Button
          size="sm"
          variant="outline"
          disabled={resend.isPending || resend.isSuccess}
          onClick={() => resend.mutate(d.channel)}
        >
          {resend.isSuccess ? "Queued" : "Send again"}
        </Button>
      )}
      {resend.error && (
        <p className="text-xs text-destructive">{resend.error.message}</p>
      )}
    </div>
  );
}
