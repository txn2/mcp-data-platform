import { useState } from "react";
import { Database, FolderClosed, Plug } from "lucide-react";

import type { SiteJob } from "@/api/sites/jobs";
import { searchArchives, searchBucketFolders, usePublishFrom, useSourceBuckets, useSourceConnections } from "@/api/sites/publish";
import { DEV, environmentOf, type Site } from "@/api/sites/site";
import { RadioField } from "@/components/ui/choice-field";
import { PickOneField } from "@/components/ui/picker";
import { Note } from "@/components/ui/say";
import { TextAreaField } from "@/components/ui/text-field";
import { useIsMobile } from "@/hooks/useIsMobile";
import type { PickItem, PickSource } from "@/lib/picker";
import { sayCount } from "@/lib/values";
import { FormSheet } from "../FormSheet";
import { NOTE_MAX, quoted } from "../words";
import { FilesZone, useChosen, whyNot } from "./FilesZone";
import { send } from "./sending";

type From = "here" | "resources" | "bucket";

/** Where the files are, and what changed. */
export function PublishForm({ site, onClose, onStarted }: { site: Site; onClose: () => void; onStarted: (job: string) => void }) {
  const phone = useIsMobile();
  const [from, setFrom] = useState<From>("here");
  const [note, setNote] = useState("");
  const [archive, setArchive] = useState<PickItem | null>(null);
  const [bucket, setBucket] = useState<Bucket>({ connection: "", bucket: "", prefix: "" });
  const [tried, setTried] = useState(false);
  const local = useChosen(site.name);
  const publish = usePublishFrom(site.name);
  const release = environmentOf(site, DEV)?.release ?? 0;
  const why = from === "here" ? whyNot(local.chosen, phone) : "";
  const started = (job: SiteJob) => onStarted(job.id);
  const submit = () => {
    if (from === "resources") return archive && publish.mutate({ note: note.trim(), archive: archive.id }, { onSuccess: started });
    if (from === "bucket") return publish.mutate({ note: note.trim(), from_bucket: bucket }, { onSuccess: started });
    setTried(true);
    return why === "" && local.chosen.files && void send(site.name, local.chosen.files, note.trim());
  };
  const live = site.environments.some((e) => e.name !== DEV && e.release > 0);
  return (
    <FormSheet
      title="Publish files to dev"
      about={quoted(site.name)}
      act="Publish to dev"
      acting="Starting…"
      fault="Nothing was published"
      dirty={note !== "" || local.chosen.files !== undefined || archive !== null || bucket.connection !== ""}
      busy={publish.isPending}
      error={publish.error}
      onSubmit={submit}
      onClose={onClose}
    >
      <p>This makes release {sayCount(release + 1)} and shows it in dev. {live ? "Other environments do not change." : "Visitors see it after you promote it."}</p>
      <RadioField
        label="Where the files are"
        value={from}
        onChange={(v) => { setFrom(v); publish.reset(); }}
        error={tried ? why : undefined}
        options={[{ value: "here", label: phone ? "On this phone" : "On this computer" }, { value: "resources", label: "In Resources", help: "A .zip file" }, { value: "bucket", label: "In cloud storage", help: "A folder in a bucket" }]}
        under={{
          here: <FilesZone chosen={local.chosen} limits={local.limits} onTake={(f) => { setTried(false); void local.take(f); }} onCompare={(f) => void local.compare(f)} onClear={local.clear} />,
          resources: <Archive value={archive} onChange={setArchive} release={release} />,
          bucket: <BucketFields site={site.name} value={bucket} onChange={setBucket} release={release} />,
        }}
      />
      <TextAreaField label="What changed" rows={2} max={NOTE_MAX} help="People see this note next to the release." example="New opening hours" value={note} onChange={setNote} />
    </FormSheet>
  );
}

/** Files that are not on this computer are compared only after they arrive. */
function Swap({ release, what }: { release: number; what: string }) {
  if (!release) return null;
  return <Note tone="info">Files of release {sayCount(release)} that are not in {what} are removed from the site. You can go back to release {sayCount(release)} at any time.</Note>;
}

function Archive({ value, onChange, release }: { value: PickItem | null; onChange: (item: PickItem | null) => void; release: number }) {
  const source: PickSource = { word: [".zip file", ".zip files"], placeholder: "Search .zip files in Resources", search: searchArchives, whenEmpty: "Resources has no .zip file that you can open. Upload one there first, or choose files on this computer." };
  return (
    <div className="grid gap-2">
      <PickOneField label=".zip file" required missing="Choose a .zip file." source={source} value={value?.id ?? null} known={value ? [value] : []} onChange={(_, item) => onChange(item)} />
      {value && <Swap release={release} what="this .zip file" />}
    </div>
  );
}

interface Bucket {
  connection: string;
  bucket: string;
  prefix: string;
}

interface BucketProps { site: string; value: Bucket; onChange: (value: Bucket) => void }

function BucketFields({ release, ...props }: BucketProps & { release: number }) {
  const { site, value: { connection, bucket, prefix }, onChange } = props;
  const connections = useSourceConnections(site);
  return (
    <div className="grid gap-3">
      <PickOneField
        label="Connection" required missing="Choose a connection." value={connection || null} onChange={(id) => onChange({ connection: id ?? "", bucket: "", prefix: "" })}
        source={{ word: ["connection", "connections"], placeholder: "Search connections", items: (connections.data?.items ?? []).map((c) => ({ id: c.name, name: c.name, detail: c.description || undefined, icon: Plug })), loading: connections.isLoading, failed: connections.isError, onRetry: () => void connections.refetch(), whenEmpty: "There is no connection to cloud storage that you can use. An administrator can add one." }}
      />
      {connection && <BucketField key={connection} {...props} />}
      {bucket && <PrefixField key={`${connection}/${bucket}`} {...props} />}
      {bucket && <Swap release={release} what={prefix ? "this folder" : "this bucket"} />}
    </div>
  );
}

function BucketField({ site, value: { connection, bucket }, onChange }: BucketProps) {
  const buckets = useSourceBuckets(site, connection);
  return (
    <PickOneField
      label="Bucket" required missing="Choose a bucket." value={bucket || null} onChange={(id) => onChange({ connection, bucket: id ?? "", prefix: "" })}
      source={{ word: ["bucket", "buckets"], placeholder: "Search buckets", items: (buckets.data?.items ?? []).map((id) => ({ id, name: id, icon: Database })), loading: buckets.isLoading, failed: buckets.isError, onRetry: () => void buckets.refetch() }}
    />
  );
}

function typedPath(text: string): PickItem | null {
  const path = text.trim().replace(/^\/+/, "");
  return path ? { id: path, name: path, detail: "Use this path" } : null;
}

function PrefixField({ site, value: { connection, bucket, prefix }, onChange }: BucketProps) {
  return (
    <PickOneField
      label="Folder" help="Without a folder, everything in the bucket is published." value={prefix || null} known={prefix ? [{ id: prefix, name: prefix }] : []} onChange={(id) => onChange({ connection, bucket, prefix: id ?? "" })}
      source={{ word: ["folder", "folders"], placeholder: "Search folders, or type a path", search: (text) => searchBucketFolders(site, connection, bucket, text).then((r) => ({ items: r.items.map((i) => ({ ...i, icon: FolderClosed })) })), accept: typedPath }}
    />
  );
}
