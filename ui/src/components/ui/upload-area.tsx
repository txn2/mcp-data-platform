import * as React from "react";
import { Camera, Image, Upload as UploadIcon } from "lucide-react";

import { useIsMobile } from "@/hooks/useIsMobile";
import { sayRules, type Picked, type UploadRules } from "@/lib/upload";
import { cn } from "@/lib/utils";
import { fromDrop, fromFileList } from "@/pages/resources/bulk/collect";
import { Button } from "./button";

const LET_GO_MS = 120;

const holdsFiles = (e: React.DragEvent) => Array.from(e.dataTransfer.types).includes("Files");
const picked = (sources: { file: File; relPath: string }[]): Picked[] => sources.map(({ file, relPath }) => ({ file, name: file.name, size: file.size, path: relPath }));

/**
 * Takes files that are dropped anywhere on what this is spread on, such as a
 * whole page. A dropped folder gives its files.
 */
export function useFileDrop(onFiles: (files: Picked[]) => void, off = false) {
  const [over, setOver] = React.useState(false);
  const timer = React.useRef<ReturnType<typeof setTimeout>>(undefined);
  React.useEffect(() => () => clearTimeout(timer.current), []);
  const drop = off ? {} : {
    onDragOver: (e: React.DragEvent) => {
      if (!holdsFiles(e)) return;
      e.preventDefault();
      clearTimeout(timer.current);
      setOver(true);
    },
    // Going from one part of the page to the next is told as leaving.
    onDragLeave: () => {
      clearTimeout(timer.current);
      timer.current = setTimeout(() => setOver(false), LET_GO_MS);
    },
    onDrop: (e: React.DragEvent) => {
      if (!holdsFiles(e)) return;
      clearTimeout(timer.current);
      setOver(false);
      // An area inside the page has taken them.
      if (e.defaultPrevented) return;
      e.preventDefault();
      void fromDrop(e.dataTransfer).then((files) => onFiles(picked(files)));
    },
  };
  return { over, drop };
}

interface PickProps {
  children: React.ReactNode;
  onFiles: (files: Picked[]) => void;
  accept?: string;
  many?: boolean;
  /** A folder with all that is in it. */
  folder?: boolean;
  /** Opens the camera of a phone. */
  camera?: boolean;
  variant?: "outline" | "link";
  /** Names the place, so the cursor can be put back on it. */
  focus?: string;
}

/** A button that opens the browser's file chooser. */
export function PickFiles({ children, onFiles, accept, many, folder, camera, variant = "outline", focus }: PickProps) {
  const input = React.useRef<HTMLInputElement>(null);
  const take = (e: React.ChangeEvent<HTMLInputElement>) => {
    const files = picked(fromFileList(e.target.files ?? []));
    // The same file can be chosen again after it was taken off.
    e.target.value = "";
    if (files.length) onFiles(files);
  };
  return (
    <>
      <Button type="button" variant={variant} data-focus={focus} className={variant === "link" ? "no-underline hover:underline" : undefined} onClick={() => input.current?.click()}>{children}</Button>
      <input
        ref={input}
        type="file"
        hidden
        tabIndex={-1}
        accept={accept}
        multiple={many}
        onChange={take}
        {...(camera ? { capture: "environment" } : {})}
        {...(folder ? { webkitdirectory: "" } : {})}
      />
    </>
  );
}

/** The browser's file chooser, opened by something else, such as a menu. */
export function FileInput({ ref, label, onFiles }: { ref: React.Ref<HTMLInputElement>; label: string; onFiles: (files: Picked[]) => void }) {
  return (
    <input
      ref={ref}
      type="file"
      hidden
      multiple
      tabIndex={-1}
      aria-label={label}
      onChange={(e) => {
        const files = picked(fromFileList(e.target.files ?? []));
        e.target.value = "";
        if (files.length) onFiles(files);
      }}
    />
  );
}

export interface UploadAreaProps {
  rules: UploadRules;
  onFiles: (files: Picked[]) => void;
  /** Under a list that has files. */
  small?: boolean;
  /** Folders are taken with all that is in them. */
  folders?: boolean;
  /** On a phone, the camera and the photos are offered first. */
  camera?: boolean;
  /** Files are held over the page. */
  over?: boolean;
}

function dropWords({ small, folders, rules }: UploadAreaProps): string {
  if (small) return "Add more files: drag them here, or";
  if (rules.maxCount === 1) return "Drag a file here, or";
  return folders ? "Drag files or a folder here, or" : "Drag files here, or";
}

/** The ways to choose files. A phone has no pointer to drop them with. */
function Ways({ rules, onFiles, folders, camera, phone }: UploadAreaProps & { phone: boolean }) {
  const one = rules.maxCount === 1;
  const accept = rules.endings?.map((e) => `.${e}`).join(",");
  return (
    <span className="flex flex-wrap items-center justify-center gap-2">
      {camera && phone && (
        <>
          <PickFiles onFiles={onFiles} accept="image/*" camera><Camera aria-hidden />Take a photo</PickFiles>
          <PickFiles onFiles={onFiles} accept="image/*" many={!one}><Image aria-hidden />Choose photos</PickFiles>
        </>
      )}
      <PickFiles onFiles={onFiles} accept={accept} many={!one} focus="choose">{one ? "Select a file" : "Select files"}</PickFiles>
      {folders && !phone && <PickFiles onFiles={onFiles} folder variant="link">Select a folder</PickFiles>}
    </span>
  );
}

/** Where files are dropped or chosen, with what may be added said first. */
export function UploadArea(props: UploadAreaProps) {
  const { rules, small, over } = props;
  const phone = useIsMobile();
  return (
    <div data-slot="upload-area" className={cn("grid gap-2 rounded-md border border-dashed border-input text-center text-soft-foreground", small ? "justify-items-start px-3 py-2" : "justify-items-center px-3.5 py-5.5", over && "border-primary bg-selected text-foreground")}>
      {!small && <UploadIcon className="size-6" aria-hidden />}
      {over
        ? <b role="status" className="py-1.5">Drop to add</b>
        : <div className="flex flex-wrap items-center justify-center gap-2">{!phone && <b className="text-foreground">{dropWords(props)}</b>}<Ways {...props} phone={phone} /></div>}
      {!small && <p className="text-muted-foreground">{sayRules(rules)}</p>}
    </div>
  );
}
