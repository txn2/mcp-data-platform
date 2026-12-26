import { Button } from "@/components/ui/button";
import { DocumentCard } from "@/components/ui/document-parts";
import { Loading, LoadingRows, Note } from "@/components/ui/say";

/** What changes is not there: a decision has to wait until it is. */
export function Unseen({ title, waits, trying, onAgain }: { title: string; waits: boolean; trying: boolean; onAgain: () => void }) {
  return (
    <DocumentCard title={title}>
      <Note tone="error" title="The details could not be loaded.">
        {waits && "Review the details before you decide. "}
        <Button type="button" variant="link" className="px-1" busy={trying && "Loading…"} onClick={onAgain}>Try again</Button>
      </Note>
    </DocumentCard>
  );
}

export const Reading = ({ title }: { title: string }) => (
  <DocumentCard title={title}><Loading label={`Loading: ${title}`}><LoadingRows rows={3} /></Loading></DocumentCard>
);
