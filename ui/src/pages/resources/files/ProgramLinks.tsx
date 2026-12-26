import { useState } from "react";
import { Link, Plus } from "lucide-react";

import type { LibraryScope } from "@/api/portal/hooks/fileActions";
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
  { value: "img", label: "Pictures", help: "PNG, JPEG, WebP, GIF", types: ["image/png", "image/jpeg", "image/webp", "image/gif"] },
  { value: "pdf", label: "PDF", types: ["application/pdf"] },
  { value: "tab", label: "Tables", help: "CSV, Excel", types: ["text/csv", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"] },
  { value: "doc", label: "Text and data", help: "Text, Markdown, JSON, HTML", types: ["text/plain", "text/markdown", "application/json", "text/html"] },
  { value: "vid", label: "Video and sound", help: "MP4, WebM, MP3, WAV", types: ["video/mp4", "video/webm", "audio/mpeg", "audio/wav"] },
];

const typesOf = (l: Pick<UploadLink, "content_type" | "content_types">) => (l.content_types?.length ? l.content_types : [l.content_type]);

/** "Pictures and PDF": what a link takes, in words. One made by an assistant may take something else. */
function sayTypes(link: UploadLink): string {
  const types = typesOf(link);
  const known = KINDS.filter((k) => k.types.some((t) => types.includes(t)));
  const other = types.filter((t) => !KINDS.some((k) => k.types.includes(t)));
  return [...known.map((k) => k.label), ...other].join(", ");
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
  if (!made) return <LinkForm start={start} only={only} scope={scope} onClose={onClose} onMade={(link, place) => setMade({ link, place })} />;
  const { link, place } = made;
  return (
    <OnceSheet title="The link is ready" about={`Into “${nameOf(place.path)}”`} what="the link" values={[{ label: "The link", value: link.upload_url }]} warning="The portal will not show the link again. You would have to make a new link." onClose={onClose}>
      <p>Enter this link in the program that sends the files. The program can upload up to {plural(link.max_files, "file")} to “{nameOf(place.path)}”, in {libraryName(place.library)}, until <When at={link.expires_at} />. The files show you as the person who uploaded them.</p>
      {link.name_in_url && <p>The program puts the name of each file after the link, and sends the file with PUT.</p>}
    </OnceSheet>
  );
}

type Names = "own" | "one";

function useLinkForm(start: FilePlace, only?: string) {
  const [to, setTo] = useState<Chosen>({ library: only ?? start.library, path: start.path || null });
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
  const state = useSending("The link was not made");
  const place = goesTo(to);
  const send = () => { if (place) state.run(() => create.mutateAsync(requestOf(form, place, scope(to.library))), { onDone: (link) => onMade(link, place) }); };
  return (
    <FormSheet title="New link for a program" about="A program such as a scanner can use this link to upload files here without signing in. The files show you as the person who uploaded them." act="Make the link" doing="Making it…" state={state} dirty={form.name !== "" || to.path !== (start.path || null)} onClose={onClose} onSubmit={send}>
      <PlaceFields value={to} onChange={form.setTo} library={only} />
      <ChecksField label="Kinds of files" required options={KINDS.map(({ value, label, help }) => ({ value, label, help }))} value={kinds} onChange={form.setKinds} />
      <SizeField label="Largest file" required units={["MB", "GB"]} min={MB} max={1024 * MB} help="Up to 1 GB." value={form.size} onChange={form.setSize} />
      {names === "own" && <NumberField label="How many files" required min={1} max={100} help="Up to 100. The link stops after that many." value={form.many} onChange={form.setMany} />}
      <DurationField label="Link is valid for" required units={["m", "h"]} min={HOUR / 4} max={24 * HOUR} help="From 15 minutes to 24 hours." value={form.life} onChange={form.setLife} />
      <RadioField
        label="Names of the files"
        value={names}
        onChange={form.setNames}
        options={[{ value: "own", label: "The names the program gives" }, { value: "one", label: "A name you give", help: "With a fixed name, the link accepts one file." }]}
        under={{ one: <TextField label="The name" required max={200} example="scan.pdf" value={form.name} onChange={form.setName} /> }}
      />
      <RadioField label="If a file with that name is here" value={form.same} onChange={form.setSame} options={[{ value: "fail", label: "Refuse the new one", help: "Nothing is changed." }, { value: "replace", label: "Make it the next version", help: "The previous version stays in the file’s history." }]} />
    </FormSheet>
  );
}

const folderOf = ({ path }: UploadLink) => nameOf(path);
const placeOfLink = ({ scope, scope_id, path }: UploadLink) => sayPlace(scope === "user" ? "mine" : scope_id ? `${scope}:${scope_id}` : scope, path);

/** The reader's links that still take files, and the way to end one. */
export function ProgramLinks({ onNew, onClose }: { onNew?: () => void; onClose: () => void }) {
  const { data, isError, refetch } = useUploadLinks();
  const [ending, setEnding] = useState<UploadLink | null>(null);
  const none = data?.length === 0;
  return (
    <>
      <Sheet
        open
        onClose={onClose}
        kind="small"
        title="Links for programs"
        about="Your active upload links. A program can use each one to add files here."
        footer={<>{onNew && <Button type="button" variant="outline" className="mr-auto" onClick={onNew}><Plus />New link</Button>}<Button type="button" onClick={onClose}>Close</Button></>}
      >
        {isError && <NotLoaded what="Your links" onRetry={() => void refetch()} />}
        {!data && !isError && <Loading label="Loading your links"><LoadingRows rows={2} /></Loading>}
        {none && <Say icon={Link} title="No links">A link lets a program, such as a scanner or another system, put files here without signing in.</Say>}
        {data && data.length > 0 && (
          <ul className="grid divide-y rounded-md border">
            {data.map((l) => (
              <li key={l.id} className="flex items-center gap-3 px-3 py-2">
                <div className="min-w-0 flex-1">
                  <div className="font-semibold wrap-anywhere" title={placeOfLink(l)}>Into “{folderOf(l)}”</div>
                  <div className="text-muted-foreground">{sayTypes(l)}. {l.files_used} of {plural(l.max_files, "file")} used</div>
                  <div className="text-muted-foreground">Works until <When at={l.expires_at} /></div>
                </div>
                <Button type="button" variant="outline" aria-label={`End the link into “${folderOf(l)}”`} onClick={() => setEnding(l)}>End it…</Button>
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
  const state = useSending("The link still works");
  const kept = link.files_used ? ` The ${plural(link.files_used, "file")} it sent ${link.files_used === 1 ? "stays" : "stay"}.` : "";
  const end = () => state.run(() => revoke.mutateAsync(link.id), { onDone: () => { toast({ text: "The link does not work any more" }); onClose(); } });
  return <ConfirmDialog open onOpenChange={onClose} destructive title="End this link?" description={`The program can no longer put files into “${folderOf(link)}”.${kept}`} confirmLabel="End the link" cancelLabel="Cancel" loading={state.busy} error={state.failure || undefined} onConfirm={end} />;
}
