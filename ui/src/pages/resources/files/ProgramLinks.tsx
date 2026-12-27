import { useState } from "react";
import { Link, Plus } from "lucide-react";

import type { LibraryScope } from "@/api/portal/hooks/fileActions";
import { useLibraries } from "@/api/portal/hooks/resourceList";
import { useCreateUploadLink, useRevokeUploadLink, useUploadLinks, type IssuedUploadLink, type NewUploadLink, type UploadLink } from "@/api/resources/links";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { OnceSheet } from "@/components/patterns/OnceSheet";
import { Button } from "@/components/ui/button";
import { ChecksField, RadioField } from "@/components/ui/choice-field";
import { DurationField, NumberField, SizeField } from "@/components/ui/quantity-field";
import { Loading, LoadingRows, NotLoaded, Say } from "@/components/ui/say";
import { Sheet } from "@/components/ui/sheet";
import { TextField } from "@/components/ui/text-field";
import { When } from "@/components/ui/values";
import { toast } from "@/lib/toast";
import { useSending } from "@/lib/useSending";
import { plural } from "@/lib/values";
import { FormSheet } from "./FileForms";
import { libraryName, sayPlace } from "./libraries";
import { goesTo, PlaceFields, type Chosen } from "./PlaceFields";
import { nameOf, type FilePlace } from "./place";

// Links that let a program, such as a scanner, put files into a folder without
// signing in. A link is shown once, when it is made.

const KINDS = [
  { value: "img", label: "Images", help: "PNG, JPEG, WebP, GIF", types: ["image/png", "image/jpeg", "image/webp", "image/gif"] },
  { value: "pdf", label: "PDF", types: ["application/pdf"] },
  { value: "tab", label: "Tables", help: "CSV, Excel", types: ["text/csv", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"] },
  { value: "doc", label: "Text and data", help: "Text, Markdown, JSON, HTML", types: ["text/plain", "text/markdown", "application/json", "text/html"] },
  { value: "vid", label: "Video and audio", help: "MP4, WebM, MP3, WAV", types: ["video/mp4", "video/webm", "audio/mpeg", "audio/wav"] },
];

const typesOf = (l: Pick<UploadLink, "content_type" | "content_types">) => (l.content_types?.length ? l.content_types : [l.content_type]);

/** "Pictures and PDF": what a link takes, in words. One made by an assistant may take something else. */
function sayTypes(link: UploadLink): string {
  const types = typesOf(link);
  const known = KINDS.filter((k) => k.types.some((t) => types.includes(t)));
  const other = types.filter((t) => !KINDS.some((k) => k.types.includes(t)));
  return [...known.map((k) => k.label), ...other].join(", ");
}

/** What a folder is called, or the library for its top level. */
function usePlaceName() {
  const libraries = useLibraries().data;
  const home = (library: string) => libraryName(library, libraries?.find((l) => l.library === library)?.name);
  return { home, name: ({ library, path }: FilePlace) => nameOf(path) || home(library) };
}

const MB = 1024 * 1024;
const HOUR = 3600;

interface NewProps {
  start: FilePlace;
  only?: string;
  scope: (library: string) => LibraryScope;
  onClose: () => void;
}

/** Makes a link, and shows it the one time. */
export function NewProgramLink({ start, only, scope, onClose }: NewProps) {
  const [made, setMade] = useState<{ link: IssuedUploadLink; place: FilePlace } | null>(null);
  const { home, name } = usePlaceName();
  if (!made) return <LinkForm start={start} only={only} scope={scope} onClose={onClose} onMade={(link, place) => setMade({ link, place })} />;
  const { link, place } = made;
  return (
    <OnceSheet title="Upload link created" about={`To “${name(place)}”`} what="the link" values={[{ label: "The link", value: link.upload_url }]} warning="Copy the link now. It will not be shown again." onClose={onClose}>
      <p>Enter this link in the program that sends the files. It can upload up to {plural(link.max_files, "file")} to {place.path ? <>“{nameOf(place.path)}”, in {home(place.library)}</> : <>“{home(place.library)}”</>}, until <When at={link.expires_at} />. You are shown as the uploader.</p>
      {link.name_in_url && <p>The program has to append the file name to the link and send the file with PUT.</p>}
    </OnceSheet>
  );
}

type Names = "own" | "one";

function useLinkForm(start: FilePlace, only?: string) {
  const [to, setTo] = useState<Chosen>({ library: only ?? start.library, path: start.path });
  const [kinds, setKinds] = useState<string[]>(["img", "pdf"]);
  const [size, setSize] = useState<number | null>(100 * MB);
  const [many, setMany] = useState<number | null>(10);
  const [life, setLife] = useState<number | null>(HOUR);
  const [names, setNames] = useState<Names>("own");
  const [name, setName] = useState("");
  const [same, setSame] = useState<"fail" | "replace">("fail");
  return { to, setTo, kinds, setKinds, size, setSize, many, setMany, life, setLife, names, setNames, name, setName, same, setSame };
}

type Form = ReturnType<typeof useLinkForm>;

function requestOf({ kinds, size, many, life, names, name, same }: Form, place: FilePlace, at: LibraryScope): NewUploadLink {
  const types = KINDS.filter((k) => kinds.includes(k.value)).flatMap((k) => k.types);
  const one = names === "one";
  return {
    scope: at.scope,
    scope_id: at.scope_id,
    path: place.path,
    ...(types.length === 1 ? { content_type: types[0]! } : { content_types: types }),
    ...(one && { filename: name.trim() }),
    size_bytes: size!,
    max_files: one ? 1 : many!,
    ttl_seconds: life!,
    if_exists: same,
  };
}

function LinkForm({ start, only, scope, onClose, onMade }: NewProps & { onMade: (link: IssuedUploadLink, place: FilePlace) => void }) {
  const form = useLinkForm(start, only);
  const { to, kinds, names } = form;
  const create = useCreateUploadLink();
  const state = useSending("The link could not be created");
  const place = goesTo(to);
  const send = () => { if (place) state.run(() => create.mutateAsync(requestOf(form, place, scope(to.library))), { onDone: (link) => onMade(link, place) }); };
  return (
    <FormSheet title="New upload link" about="Programs, such as a scanner, can use this link to upload files without signing in. You are shown as the uploader." act="Create link" doing="Creating…" state={state} dirty={form.name !== "" || to.path !== start.path} onClose={onClose} onSubmit={send}>
      <PlaceFields value={to} onChange={form.setTo} library={only} />
      <ChecksField label="File types" required options={KINDS.map(({ value, label, help }) => ({ value, label, help }))} value={kinds} onChange={form.setKinds} />
      <SizeField label="Maximum file size" required units={["MB", "GB"]} min={MB} max={1024 * MB} help="Up to 1 GB." value={form.size} onChange={form.setSize} />
      {names === "own" && <NumberField label="Maximum number of files" required min={1} max={100} help="Up to 100." value={form.many} onChange={form.setMany} />}
      <DurationField label="Link is valid for" required units={["m", "h"]} min={HOUR / 4} max={24 * HOUR} help="From 15 minutes to 24 hours." value={form.life} onChange={form.setLife} />
      <RadioField
        label="File names"
        value={names}
        onChange={form.setNames}
        options={[{ value: "own", label: "Set by the program" }, { value: "one", label: "Fixed name", help: "With a fixed name, the link accepts one file." }]}
        under={{ one: <TextField label="File name" required max={200} example="scan.pdf" value={form.name} onChange={form.setName} /> }}
      />
      <RadioField label="If the file already exists" value={form.same} onChange={form.setSame} options={[{ value: "fail", label: "Reject the upload", help: "The existing file is kept." }, { value: "replace", label: "Save as new version", help: "The previous version is kept in the version history." }]} />
    </FormSheet>
  );
}

const libraryOf = ({ scope, scope_id }: UploadLink) => (scope === "user" ? "mine" : scope_id ? `${scope}:${scope_id}` : scope);
const placeOf = (l: UploadLink): FilePlace => ({ library: libraryOf(l), path: l.path });

/** The reader's links that still take files, and the way to end one. */
export function ProgramLinks({ onNew, onClose }: { onNew?: () => void; onClose: () => void }) {
  const { data, isError, refetch } = useUploadLinks();
  const [ending, setEnding] = useState<UploadLink | null>(null);
  const { home, name } = usePlaceName();
  const none = data?.length === 0;
  return (
    <>
      <Sheet
        open
        onClose={onClose}
        kind="small"
        title="Upload links"
        about="Your active links for uploads by programs."
        footer={<>{onNew && <Button type="button" variant="outline" className="mr-auto" onClick={onNew}><Plus />New link</Button>}<Button type="button" onClick={onClose}>Close</Button></>}
      >
        {isError && <NotLoaded what="Your upload links" onRetry={() => void refetch()} />}
        {!data && !isError && <Loading label="Loading upload links"><LoadingRows rows={2} /></Loading>}
        {none && <Say icon={Link} title="No upload links">An upload link lets a program, such as a scanner, add files here without signing in.</Say>}
        {data && data.length > 0 && (
          <ul className="grid divide-y rounded-md border">
            {data.map((l) => (
              <li key={l.id} className="flex items-center gap-3 px-3 py-2">
                <div className="min-w-0 flex-1">
                  <div className="font-semibold wrap-anywhere" title={sayPlace(libraryOf(l), l.path, home(libraryOf(l)))}>To “{name(placeOf(l))}”</div>
                  <div className="text-muted-foreground">{sayTypes(l)}. {l.files_used} of {plural(l.max_files, "file")} used</div>
                  <div className="text-muted-foreground">Valid until <When at={l.expires_at} /></div>
                </div>
                <Button type="button" variant="outline" aria-label={`Revoke the link to “${name(placeOf(l))}”`} onClick={() => setEnding(l)}>Revoke…</Button>
              </li>
            ))}
          </ul>
        )}
      </Sheet>
      {ending && <EndLink link={ending} onClose={() => setEnding(null)} />}
    </>
  );
}

function EndLink({ link, onClose }: { link: UploadLink; onClose: () => void }) {
  const revoke = useRevokeUploadLink();
  const { name } = usePlaceName();
  const state = useSending("The link could not be revoked");
  const kept = link.files_used ? ` The ${plural(link.files_used, "file")} it uploaded ${link.files_used === 1 ? "is" : "are"} kept.` : "";
  const end = () => state.run(() => revoke.mutateAsync(link.id), { onDone: () => { toast({ text: "Link revoked" }); onClose(); } });
  return <ConfirmDialog open onOpenChange={onClose} destructive title="Revoke this link?" description={`The program can no longer upload files to “${name(placeOf(link))}”.${kept}`} confirmLabel="Revoke link" cancelLabel="Cancel" loading={state.busy} error={state.failure || undefined} onConfirm={end} />;
}
