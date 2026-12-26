import { useInsightPages } from "@/api/portal/hooks/insights";
import { Button } from "@/components/ui/button";
import { openHere } from "@/components/ui/list-name";
import { inBase } from "@/lib/inApp";
import { useSeen } from "@/pages/assets/parts/useSeen";
import { Actions, Why, Words } from "./parts";
import type { RowProps } from "./useAnswer";

/** Something proposed for Knowledge. It is decided on its own page, where it can be compared and corrected. */
export function InsightRow({ entry, who, onNavigate }: RowProps) {
  const { insight_text, source } = entry.record as { insight_text?: string; source?: string };
  const at = `/knowledge/insights/${encodeURIComponent(entry.id)}?of=review`;
  // The title is its first line already.
  const rest = (insight_text ?? "").split("\n").slice(1).join("\n").trim();
  // The server compares the text with every page, so it is asked only for what is on the screen.
  const [row, seen] = useSeen<HTMLDivElement>();
  const page = useInsightPages(entry.id, seen).data?.items[0];
  return (
    <div ref={row} className="grid grid-cols-[minmax(0,1fr)] gap-1.5">
      <Why who={who} agent={source !== "user"}>suggested an insight for review.</Why>
      {rest && <Words text={rest} />}
      {page && <p className="wrap-anywhere">If approved, it is added to “<bdi>{page.title}</bdi>”.</p>}
      <Actions><Button asChild><a href={inBase(at)} onClick={openHere(() => onNavigate(at))}>Review insight</a></Button></Actions>
    </div>
  );
}
