import * as React from "react";
import { Check, X } from "lucide-react";

import { useFocusAfter } from "@/lib/boardFocus";
import { formatBytes } from "@/lib/format";
import { addTo, sayRules, type Picked, type UploadRules } from "@/lib/upload";
import { Button, IconButton } from "./button";
import { Field, useField, type FieldProps } from "./field";
import { FileLine, FileList, type StoredFile } from "./file";
import { Note } from "./say";
import { PickFiles, UploadArea, useFileDrop } from "./upload-area";

export interface UploadFieldProps extends FieldProps {
  rules: Omit<UploadRules, "maxCount">;
  /** The file that is chosen and not saved yet. */
  value: Picked | null;
  onChange: (file: Picked | null) => void;
  /** The file that is in use. */
  saved?: StoredFile;
  /** Saves it again, after `error`. */
  onAgain?: () => void;
}

const inUse = (file: StoredFile) => <span className="flex items-center gap-1.25 text-ok"><Check className="size-3.25 shrink-0" aria-hidden />In use, {formatBytes(file.size)}</span>;

function Chosen({ file, wrong }: { file: Picked; wrong?: string }) {
  if (wrong) return <span role="alert" className="text-destructive wrap-anywhere">{wrong}</span>;
  return <span className="text-muted-foreground">{file.size ? formatBytes(file.size) : "Empty, 0 bytes"}</span>;
}

interface TheFileProps {
  value: Picked | null;
  saved?: StoredFile;
  refused?: string;
  error?: string;
  onAgain?: () => void;
  onClear: () => void;
}

/** The file that is chosen, or the one in use until another is. */
function TheFile({ value, saved, refused, error, onAgain, onClear }: TheFileProps) {
  const list = "w-full rounded-md border bg-card px-2.5";
  if (!value) return saved ? <FileList className={list}><FileLine name={saved.name} say={inUse(saved)} /></FileList> : null;
  const again = error && !refused && onAgain;
  return (
    <>
      <FileList className={list}>
        <FileLine
          name={value.name}
          say={<Chosen file={value} wrong={refused ? `${refused}.` : error} />}
          actions={<>{again && <Button type="button" variant="outline" onClick={again}>Try again</Button>}<IconButton label={`Take ${value.name} off the list`} onClick={onClear}><X /></IconButton></>}
        />
      </FileList>
      {saved && <p className="text-muted-foreground wrap-anywhere">{saved.name} stays in use until you save.</p>}
    </>
  );
}

/** What is wrong with the one that is chosen: the same check as a list of files makes. */
function useFile({ rules, value, saved, ...field }: Omit<UploadFieldProps, "onChange" | "rules"> & { rules: UploadRules }) {
  const refused = value ? addTo([], [value], rules, () => "f").files[0]?.why : undefined;
  const check = () => (refused ? `${refused}. Choose another file.` : "");
  const { id, message, control } = useField({ ...field, error: undefined, blank: !value && !saved, missing: "Choose a file.", check });
  // What is wrong with a chosen file is said beside it.
  return { id, message: value ? "" : message, refused, off: Boolean(control.disabled), described: control["aria-describedby"] };
}

/** One file that is one answer among others in a form: a certificate, a schema. */
export function UploadField({ rules, value, onChange, saved, onAgain, ...field }: UploadFieldProps) {
  const one = { ...rules, maxCount: 1 };
  const [extra, setExtra] = React.useState(false);
  const box = React.useRef<HTMLDivElement>(null);
  const focus = useFocusAfter(box);
  const { id, message, refused, off, described } = useFile({ ...field, rules: one, value, saved });
  const take = (files: Picked[]) => {
    setExtra(files.length > 1);
    onChange(files[0] ?? null);
    focus("choose");
  };
  const { over, drop } = useFileDrop(take, off);
  const held = Boolean(value ?? saved);
  return (
    <Field {...field} help={held ? <>{field.help} {sayRules(one)}</> : field.help} id={id} message={message} group>
      <div ref={box} {...drop} role="group" aria-labelledby={`${id}-label`} aria-describedby={described} className="grid grid-cols-[minmax(0,1fr)] justify-items-start gap-2 *:data-[slot=upload-area]:w-full">
        {extra && <Note tone="warn" title="Only the first file was taken." className="w-full">This field holds one.</Note>}
        {held && <TheFile value={value} saved={saved} refused={refused} error={field.error} onAgain={onAgain} onClear={() => take([])} />}
        {!off && (held
          ? <PickFiles onFiles={take} accept={rules.endings?.map((e) => `.${e}`).join(",")} focus="choose">{value ? "Choose another file" : "Replace it"}</PickFiles>
          : <UploadArea rules={one} onFiles={take} over={over} />)}
      </div>
    </Field>
  );
}
