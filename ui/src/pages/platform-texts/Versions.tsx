import { useState } from "react";

import { useTextOfVersion, useTextVersions, type TextName, type TextVersion } from "@/api/admin/hooks/texts";
import { useNames } from "@/api/portal/hooks/names";
import { SectionCard } from "@/components/patterns/SectionCard";
import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { Button } from "@/components/ui/button";
import { CompareText } from "@/components/ui/compare";
import { LoadingRows, NotLoaded } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { When } from "@/components/ui/values";
import { sayCount, sayDate } from "@/lib/values";
import { InnerLink } from "@/pages/connections/InnerLink";
import { WORDS } from "./words";

const FIRST = 3;

interface Props {
  name: TextName;
  /** The original, which has no change of its own to read. */
  original: string;
  /** The text on the page now. */
  value: string;
  editable: boolean;
  onUse: (text: string) => void;
  go: (path: string) => void;
}

/** The present one is on the page already. */
const earlier = (items: TextVersion[]) => items.slice(1);
const byWhom = (v: TextVersion, names: Record<string, string>) => (v.by ? names[v.by.toLowerCase()] || v.by : "");
const isOriginal = (v: TextVersion) => v.original || v.id === "original";

const FILE = "the server’s configuration file";
const dayOf = (v: TextVersion) => sayDate(new Date(v.at!));

/** The whole text of a version. The original is known already. */
function useWhole(version: TextVersion, original: string) {
  const fromLog = !isOriginal(version);
  const change = useTextOfVersion(version.id, fromLog);
  if (!fromLog) return { text: original };
  const text = change.data?.text?.after;
  return { text, failed: !change.isPending && text === undefined, retry: () => void change.refetch() };
}

function sayFrom(version: TextVersion, by: string) {
  if (by) return `By ${by}`;
  return isOriginal(version) ? `From ${FILE}` : undefined;
}

interface SheetProps extends Omit<Props, "name" | "go"> {
  version: TextVersion;
  by: string;
  onClose: () => void;
}

function Whole({ text, compared }: { text: string; compared?: string }) {
  if (compared !== undefined) return <CompareText label="From this version to the text on the page" before={text} after={compared} />;
  return text.trim() ? <MarkdownRenderer content={text} bare /> : <p className="text-muted-foreground">Nothing was written.</p>;
}

function VersionSheet({ version, by, original, value, editable, onUse, onClose }: SheetProps) {
  const [compare, setCompare] = useState(false);
  const { text, failed, retry } = useWhole(version, original);
  const loaded = text !== undefined;
  return (
    <Sheet
      open
      onClose={onClose}
      title={version.at ? `Version of ${dayOf(version)}` : "The original"}
      about={sayFrom(version, by)}
      footer={loaded && editable && <Button type="button" onClick={() => { onClose(); onUse(text); }}>Put it into the field</Button>}
    >
      {failed && <NotLoaded small what="This version" onRetry={retry} />}
      {!failed && !loaded && <LoadingRows rows={4} />}
      {loaded && (
        <div className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-2 *:w-full">
          <Button type="button" variant="link" className="-ml-1 w-auto! px-1" onClick={() => setCompare(!compare)}>{compare ? "Show its text" : "Compare with the text on the page"}</Button>
          <Whole text={text} compared={compare ? value : undefined} />
        </div>
      )}
    </Sheet>
  );
}

function Row({ version, by, onRead }: { version: TextVersion; by: string; onRead: () => void }) {
  return (
    <li className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-0.5 border-b py-2 first:pt-0 last:border-b-0">
      <p className="wrap-anywhere">{version.at ? <When at={version.at} /> : "The original"}{by && <>, <bdi>{by}</bdi></>}{version.at && version.original && <span className="text-muted-foreground"> · back to the original</span>}</p>
      <p className="line-clamp-2 text-muted-foreground wrap-anywhere">{version.start || "Nothing was written."}</p>
      <Button type="button" variant="link" className="-ml-1 min-w-11 px-1" aria-label={`Read the version ${version.at ? `of ${dayOf(version)}` : `from ${FILE}`}`} onClick={onRead}>Read</Button>
    </li>
  );
}

function Rows({ items, names, onRead }: { items: TextVersion[]; names: Record<string, string>; onRead: (version: TextVersion) => void }) {
  const [all, setAll] = useState(false);
  if (items.length === 0) return <p className="text-muted-foreground">None yet. Every text that you save here is kept.</p>;
  return (
    <>
      <ul aria-label="Earlier versions">{(all ? items : items.slice(0, FIRST)).map((v) => <Row key={v.id} version={v} by={byWhom(v, names)} onRead={() => onRead(v)} />)}</ul>
      {!all && items.length > FIRST && <Button type="button" variant="link" className="-ml-1 px-1" onClick={() => setAll(true)}>Show all {sayCount(items.length)}</Button>}
    </>
  );
}

/** Every text there was before the one in use. */
export function Versions(props: Props) {
  const versions = useTextVersions(props.name);
  const names = useNames(versions.data?.items.map((v) => v.by) ?? []);
  const [open, setOpen] = useState<TextVersion | null>(null);
  const { data } = versions;
  return (
    <SectionCard title={<>Earlier versions {data && <span className="font-normal text-muted-foreground">{sayCount(Math.max(data.total - 1, 0))}</span>}</>} action={<InnerLink to={WORDS[props.name].log} go={props.go}>Open the Change log</InnerLink>}>
      {versions.isPending && <LoadingRows rows={3} />}
      {versions.isError && <NotLoaded small what="The earlier versions" onRetry={() => void versions.refetch()} />}
      {data && <Rows items={earlier(data.items)} names={names} onRead={setOpen} />}
      {open && <VersionSheet {...props} version={open} by={byWhom(open, names)} onClose={() => setOpen(null)} />}
    </SectionCard>
  );
}
