import type { Post } from "@/api/admin/hooks/platformFeedback";
import { toolPath } from "@/lib/toolPath";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Part } from "@/pages/knowledge/parts/ThingPage";
import { sayBenefit, type Go } from "../words";
import { LongText } from "./LongText";

const TEXTS = {
  blocked: [["The agent was trying to", "trying_to"], ["What stopped it", "blocked_by"], ["What it suggests", "suggestion"]],
  improvement: [["What it proposes", "proposal"], ["What it noticed", "observed"], ["What that would change", "benefit"]],
} as const;

/** The words of the first report. */
export function Says({ post, go }: { post: Post; go: Go }) {
  return (
    <Part title={post.kind === "blocked" ? "What happened" : "The proposal"}>
      {TEXTS[post.kind].map(([label, field]) => post[field] && <div key={field}><h3 className="font-medium text-soft-foreground">{label}</h3><LongText text={post[field]} what={label} /></div>)}
      <dl className="grid grid-cols-[6rem_minmax(0,1fr)] items-baseline gap-x-3 gap-y-1">
        {post.kind === "improvement" && <><dt className="text-muted-foreground">Benefit</dt><dd>{sayBenefit(post)}</dd></>}
        <dt className="text-muted-foreground">Tool</dt>
        <dd>{post.tool ? <InnerLink to={toolPath(post.tool)} go={go}><code className="font-mono text-code">{post.tool}</code></InnerLink> : "None named"}</dd>
      </dl>
      {post.report_count > 1 && <p className="text-muted-foreground">This is the text of the first report. The later ones say the same or nearly the same, so only their time, persona and calls are kept.</p>}
    </Part>
  );
}
