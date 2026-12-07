import { useState } from "react";
import { Check, ChevronDown } from "lucide-react";
import {
  PLATFORM_FEEDBACK_STATUSES,
  useSetPlatformFeedbackStatus,
  type PlatformFeedbackItem,
  type PlatformFeedbackStatus,
} from "@/api/admin/hooks";
import { relativeTime } from "@/components/provenance/parts";
import { badgeVariants } from "@/components/ui/badge";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { cn } from "@/lib/utils";
import { PlatformFeedbackStatusDialog } from "./PlatformFeedbackStatusDialog";
import { STATUS_LABELS, benefitLabel, closedLabel, plural, postTitle, statusVariant } from "./platformFeedbackFormat";

// The columns beside a post's text once the page area is wide enough for them;
// narrower, they are lines under it.
const COLUMNS = "@3xl:grid @3xl:grid-cols-[minmax(0,1fr)_9.5rem_9rem_3.5rem_7rem] @3xl:gap-x-5";

// PlatformFeedbackPosts is a page of posts (#2923): what each agent was trying
// to do or observed, what blocked it or what it proposes, and its status, which
// is changed here. A row opens its post, which shows the text in full.
export function PlatformFeedbackPosts({ posts, onOpen }: { posts: PlatformFeedbackItem[]; onOpen: (id: string) => void }) {
  return (
    <div className="rounded-md border bg-card">
      <div aria-hidden className={cn("hidden border-b px-4 py-2 text-xs font-medium text-muted-foreground", COLUMNS)}>
        <span>Post</span>
        <span>Tool</span>
        <span>Status</span>
        <span className="text-right">Reports</span>
        <span>Last reported</span>
      </div>
      <ul className="divide-y" aria-label="Posts">
        {posts.map((p) => (
          <PostRow key={p.id} post={p} onOpen={() => onOpen(p.id)} />
        ))}
      </ul>
    </div>
  );
}

function PostRow({ post: p, onOpen }: { post: PlatformFeedbackItem; onOpen: () => void }) {
  const when = relativeTime(p.last_reported_at);
  return (
    <li data-testid={`post-${p.id}`} className={cn("relative space-y-2 px-4 py-3 hover:bg-muted/50", COLUMNS, "@3xl:space-y-0")}>
      <div data-cell className="min-w-0 space-y-1">
        {/* The button covers the row, so anywhere on it opens the post. */}
        <button type="button" className="block w-full text-left text-sm font-medium after:absolute after:inset-0" onClick={onOpen}>
          <span className="line-clamp-2 wrap-anywhere">{postTitle(p)}</span>
        </button>
        <p className="line-clamp-2 text-sm wrap-anywhere text-muted-foreground">
          {p.kind === "improvement" ? p.proposal : p.blocked_by}
        </p>
        {p.kind === "improvement" && (
          <p className="text-xs text-muted-foreground">
            {p.benefit_kind ? `Benefit: ${benefitLabel(p.benefit_kind)} · ` : ""}
            {plural(p.personas, "persona")}, {plural(p.sessions, "session")}
          </p>
        )}
      </div>
      <div data-cell className="min-w-0 text-xs wrap-anywhere">
        {p.tool ? <span className="font-mono">{p.tool}</span> : <span className="text-muted-foreground">No tool</span>}
        <span className="text-muted-foreground @3xl:hidden"> · {when}</span>
      </div>
      <div data-cell className="relative z-[1] flex min-w-0 items-center justify-between gap-2 self-start">
        <StatusMenu post={p} />
        <span className="text-sm font-semibold tabular-nums @3xl:hidden">{plural(p.report_count, "report")}</span>
      </div>
      <div data-cell className="hidden text-right text-sm font-semibold tabular-nums @3xl:block">{p.report_count}</div>
      <div data-cell className="hidden text-sm text-muted-foreground @3xl:block">{when}</div>
    </li>
  );
}

// StatusMenu is a post's status, and changes it: open and planned at once,
// shipped and declined through the dialog that asks for the release or reason.
function StatusMenu({ post }: { post: PlatformFeedbackItem }) {
  const save = useSetPlatformFeedbackStatus(post.id);
  const [asking, setAsking] = useState<PlatformFeedbackStatus>();
  const pick = (s: PlatformFeedbackStatus) => {
    if (s === "done" || s === "declined") setAsking(s);
    else if (s !== post.status) save.mutate({ status: s });
  };
  const label = closedLabel(post);
  return (
    <div className="min-w-0">
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={`Change status, ${label}`}
          disabled={save.isPending}
          className={cn(badgeVariants({ variant: statusVariant(post.status) }), "max-w-full cursor-pointer max-md:my-2")}
        >
          <span className="truncate">{label}</span>
          <ChevronDown aria-hidden />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start">
          {PLATFORM_FEEDBACK_STATUSES.map((s) => (
            <DropdownMenuItem key={s} onSelect={() => pick(s)} className="max-md:min-h-11">
              <span className="flex-1">
                {STATUS_LABELS[s]}
                {(s === "done" || s === "declined") && "..."}
              </span>
              {s === post.status && <Check aria-label="Current" />}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      {save.error && (
        <p role="alert" className="mt-1 text-xs wrap-anywhere text-destructive">
          {save.error.message}
        </p>
      )}
      {asking && <PlatformFeedbackStatusDialog post={post} initial={asking} onClose={() => setAsking(undefined)} />}
    </div>
  );
}
