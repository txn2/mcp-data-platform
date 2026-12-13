import { useInsightPages } from "@/api/admin/hooks";
import type { InsightPage, InsightPageSection } from "@/api/admin/types";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { entityHref } from "@/lib/entityRefs";
import { formatBytes } from "@/lib/format";
import { LabeledBlock } from "./fields";

/**
 * CandidatePages lists the knowledge pages an insight could change, each with
 * the part of it the insight is about (#3042), so a reviewer sees what the
 * page says now beside what the insight says.
 */
export function CandidatePages({
  insightId,
  onNavigate,
}: {
  insightId: string;
  onNavigate?: (path: string) => void;
}) {
  const { data, isError } = useInsightPages(insightId);
  return (
    <LabeledBlock label="Pages this could change">
      {data ? (
        <PageList pages={data.candidate_pages} sections={data.sections} onNavigate={onNavigate} />
      ) : (
        <p className="text-sm text-muted-foreground">
          {isError ? "The pages could not be read." : "Looking for related pages…"}
        </p>
      )}
    </LabeledBlock>
  );
}

function PageList({
  pages,
  sections,
  onNavigate,
}: {
  pages: InsightPage[];
  sections: InsightPageSection[];
  onNavigate?: (path: string) => void;
}) {
  if (pages.length === 0) {
    return <p className="text-sm text-muted-foreground">No page looks related.</p>;
  }
  return (
    <ul className="space-y-2">
      {pages.map((p) => (
        <li key={p.id} className="rounded-lg border p-3 text-sm">
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <PageTitle page={p} onNavigate={onNavigate} />
            <span className="text-xs text-muted-foreground">
              version {p.version} · {formatBytes(p.size_bytes)}
            </span>
          </div>
          <Passage section={sections.find((s) => s.key === p.section)} />
        </li>
      ))}
    </ul>
  );
}

function PageTitle({ page, onNavigate }: { page: InsightPage; onNavigate?: (path: string) => void }) {
  const href = entityHref("knowledge_page", page.id);
  if (!href || !onNavigate) return <span className="font-medium">{page.title}</span>;
  return (
    <Button
      variant="link"
      className="h-auto whitespace-normal p-0 text-left"
      onClick={() => onNavigate(href)}
    >
      {page.title}
    </Button>
  );
}

// Passage is the part of the page the insight is about: its heading as a
// label, then the text under it.
function Passage({ section }: { section?: InsightPageSection }) {
  if (!section) return null;
  const { heading, text } = readable(section);
  return (
    <div className="mt-2">
      {heading && <p className="text-xs text-muted-foreground">{heading}</p>}
      <MarkdownRenderer content={section.truncated ? `${text}…` : text} bare />
      {section.truncated && (
        <p className="text-xs text-muted-foreground">(section continues)</p>
      )}
    </div>
  );
}

const HEADING_LINE = /^ {0,3}#{1,6}[ \t]+(.*)(?:\r?\n|$)/;

// readable splits a section into its title and the text under it: the text
// starts with the heading line as written, and the heading a patch takes is
// that line or the path to it.
function readable(section: InsightPageSection): { heading: string; text: string } {
  const line = section.heading ? section.text.match(HEADING_LINE) : null;
  return {
    heading: line?.[1] ? line[1].replace(/[ \t]+#+[ \t]*$/, "") : section.heading,
    text: section.text.slice(line?.[0].length ?? 0).trim(),
  };
}
