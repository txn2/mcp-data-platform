import type { Post } from "@/api/admin/hooks/platformFeedback";
import { toolPath } from "@/lib/toolPath";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Part } from "@/pages/knowledge/parts/ThingPage";
import { sayBenefit, type Go } from "../words";
import { LongText } from "./LongText";

const TEXTS = {
  blocked: [["Goal of the agent", "trying_to"], ["Problem", "blocked_by"], ["Suggested solution", "suggestion"]],
  improvement: [["Suggestion", "proposal"], ["Observation", "observed"], ["Expected benefit", "benefit"]],
} as const;

/** The words of the first report. */
export function Says({ post, go }: { post: Post; go: Go }) {
  return (
    <Part title={post.kind === "blocked" ? "Problem report" : "Suggestion"}>
      {TEXTS[post.kind].map(([label, field]) => post[field] && <div key={field}><h3 className="font-medium text-soft-foreground">{label}</h3><LongText text={post[field]} what={label} /></div>)}
      <dl className="grid grid-cols-[6rem_minmax(0,1fr)] items-baseline gap-x-3 gap-y-1">
        {post.kind === "improvement" && <><dt className="text-muted-foreground">Benefit</dt><dd>{sayBenefit(post)}</dd></>}
        <dt className="text-muted-foreground">Tool</dt>
        <dd>{post.tool ? <InnerLink to={toolPath(post.tool)} go={go}><code className="font-mono text-code">{post.tool}</code></InnerLink> : "None specified"}</dd>
      </dl>
      {post.report_count > 1 && <p className="text-muted-foreground">This is the text of the first report. For later reports of the same problem, only the time, persona and calls are stored.</p>}
    </Part>
  );
}
