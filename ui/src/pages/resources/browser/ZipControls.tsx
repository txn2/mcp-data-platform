import { ChevronDown, Copy } from "lucide-react";
import { DownloadControl } from "@/components/download/DownloadControl";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import type { ZipControls } from "./useZipDownload";

/** Download over a selection of several items: one zip (#3089). */
export function ZipDownloadButton({ zip }: { zip: ZipControls }) {
  return (
    <DownloadControl
      size="xs"
      progress={zip.progress}
      disabled={!!zip.tooMany || !!zip.blocked}
      title={zip.tooMany ?? zip.blocked ?? undefined}
      onClick={zip.start}
    />
  );
}

/** Copy link over a selection: one link to the zip of it. */
export function ZipCopyLinkMenu({ zip }: { zip: ZipControls }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button size="xs" variant="outline" disabled={!!zip.tooMany} title={zip.tooMany ?? undefined}>
          <Copy />
          Copy link
          <ChevronDown className="opacity-70" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-60">
        <DropdownMenuItem onSelect={() => zip.copy("single_download")}>Single download</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => zip.copy("6h")}>For 6 hours</DropdownMenuItem>
        <DropdownMenuSeparator />
        <p className="px-2 py-1 text-[11.5px] leading-snug text-muted-foreground">
          Anyone with the link can download these files as one zip with no sign-in. Files added to a folder later are
          not in it.
        </p>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

/** What a zip left out, or why the selection is too big for one. */
export function ZipNotices({ zip }: { zip: ZipControls }) {
  if (zip.tooMany) {
    return (
      <Alert variant="destructive" data-testid="zip-too-many">
        <AlertDescription>{zip.tooMany}</AlertDescription>
      </Alert>
    );
  }
  const n = zip.notice;
  if (!n) return null;
  return (
    <Alert variant="warning" data-testid="zip-left-out">
      <AlertTitle className="line-clamp-none">{n.title}</AlertTitle>
      <AlertDescription>
        <p>
          {n.lead}{" "}
          {n.names.map((name, i) => (
            <span key={`${name}-${i}`}>
              {i > 0 && ", "}
              <span className="font-mono text-[11.5px]">{name}</span>
            </span>
          ))}
          . {n.tail}
        </p>
        <Button size="xs" variant="ghost" className="mt-1 -ml-2" onClick={zip.dismiss}>
          Dismiss
        </Button>
      </AlertDescription>
    </Alert>
  );
}
