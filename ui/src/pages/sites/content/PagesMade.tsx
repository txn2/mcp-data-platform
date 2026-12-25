import { useState } from "react";
import { CircleCheck, LoaderCircle, TriangleAlert } from "lucide-react";

import type { PageFailure, PagesMade as Made } from "@/api/sites/folders";
import type { Site } from "@/api/sites/site";
import { SectionCard } from "@/components/patterns/SectionCard";
import { SegmentedControl } from "@/components/patterns/SegmentedControl";
import { Button } from "@/components/ui/button";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { When } from "@/components/ui/values";
import { useIsMobile } from "@/hooks/useIsMobile";
import { plural, sayCount } from "@/lib/values";
import { Quiet } from "../parts";
import { asSentence, type Navigate } from "../words";

const FEW = 5;

/** What the pages of the folders look like now, in each environment. Nothing where no folder makes pages. */
export function PagesMade({ site, pages, onNavigate }: { site: Site; pages: Made[]; onNavigate: Navigate }) {
  const [picked, setPicked] = useState<string | null>(null);
  const small = useIsMobile();
  const here = pages.find((p) => p.environment === picked) ?? pages[pages.length - 1];
  if (!here) return null;
  const choose = pages.length > (small ? 3 : 4)
    ? (
      <Select value={here.environment} onValueChange={setPicked}>
        <SelectTrigger aria-label="Environment"><SelectValue /></SelectTrigger>
        <SelectContent>{pages.map((p) => <SelectItem key={p.environment} value={p.environment}>{p.environment}{p.failures.length > 0 && `, ${plural(p.failures.length, "mistake")}`}</SelectItem>)}</SelectContent>
      </Select>
    )
    : <SegmentedControl label="Environment" value={here.environment} onChange={setPicked} options={pages.map((p) => ({ value: p.environment, label: p.failures.length > 0 ? `${p.environment} has ${plural(p.failures.length, "mistake")}` : p.environment, text: p.environment, icon: p.failures.length > 0 ? TriangleAlert : undefined }))} />;
  return (
    <SectionCard title="Pages made from folders" action={pages.length > 1 ? choose : <Quiet>{here.environment}</Quiet>}>
      <div className="grid grid-cols-[minmax(0,1fr)] gap-2.5"><State made={here} /><Failures key={`${site.id}/${here.environment}`} failures={here.failures} onNavigate={onNavigate} /></div>
    </SectionCard>
  );
}

function State({ made }: { made: Made }) {
  if (made.updating) {
    return <p role="status" className="flex items-start gap-2"><LoaderCircle aria-hidden className="mt-0.75 size-3.75 shrink-0 animate-spin motion-reduce:animate-none" /><span>Making the pages again.{made.made_at && <> Visitors see the pages from <When at={made.made_at} /> until this is finished.</>}</span></p>;
  }
  if (!made.made_at) return <p>The pages have not been made yet. This starts within a minute.</p>;
  if (made.files === 0) return <p>The folder is empty. Add a file to make the first page.</p>;
  return (
    <>
      <p><b className="font-semibold">{plural(made.files, "file makes", "files make")} {plural(made.pages, "page")}.</b> Last updated <When at={made.made_at} />.</p>
      {made.failures.length === 0 && <p className="flex items-center gap-1.5 text-muted-foreground"><CircleCheck aria-hidden className="size-3.75 shrink-0 text-ok" />All files are correct.</p>}
    </>
  );
}

/** The files a page could not be made from. Their names and the reasons are only ever text. */
function Failures({ failures, onNavigate }: { failures: PageFailure[]; onNavigate: Navigate }) {
  const [all, setAll] = useState(false);
  if (failures.length === 0) return null;
  const one = failures.length === 1;
  return (
    <div className="grid grid-cols-[minmax(0,1fr)] gap-1">
      <h3 className="font-semibold">{plural(failures.length, "file has", "files have")} a mistake</h3>
      <p className="text-muted-foreground">Visitors see the last version of {one ? "this page" : "these pages"} that worked. {one ? "The page is" : "The pages are"} made again after you correct the {one ? "file" : "files"}.</p>
      <ul>
        {(all ? failures : failures.slice(0, FEW)).map((f) => (
          <li key={f.record} className="flex items-start gap-2.5 border-b py-2.5 last:border-b-0">
            <TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0 text-warn" />
            <span className="min-w-0 flex-1 wrap-anywhere"><b className="font-semibold">{f.record}</b><span className="block">{f.line ? `Line ${sayCount(f.line)}: ` : ""}{f.line ? f.message : asSentence(f.message)}</span><Quiet>Since <When at={f.since} /></Quiet></span>
            {f.resource && <Button type="button" variant="outline" aria-label={`Open ${f.record}`} onClick={() => onNavigate(`/resources/${encodeURIComponent(f.resource!)}`)}>Open file</Button>}
          </li>
        ))}
      </ul>
      {failures.length > FEW && <Button type="button" variant="link" className="-ml-1 justify-self-start px-1" aria-expanded={all} onClick={() => setAll(!all)}>{all ? "Show fewer" : `Show all ${sayCount(failures.length)}`}</Button>}
    </div>
  );
}
