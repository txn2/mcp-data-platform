import type { ComponentProps } from "react";
import { Download, FileCode } from "lucide-react";
import { SplitButton } from "@/components/ui/action-menu";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import type { DownloadProgress } from "@/lib/download";

type ButtonProps = ComponentProps<typeof Button>;

/**
 * The Download button, the same wherever a file can be downloaded (#3298).
 * While its download runs it cannot be pressed again; the card in the corner
 * (DownloadStatus) says how far it has got. Where the offline copy and the
 * original are two files, the arrow beside it offers both.
 */
export function DownloadControl({ progress, onClick, onOriginal, disabled, title, size = "sm", variant = "outline", icon, className }: {
  progress: DownloadProgress | null;
  onClick: () => void;
  /** Downloads the file exactly as it was saved, where that is not what Download gives. */
  onOriginal?: () => void;
  /** Off for another reason than this download running; title says why. */
  disabled?: boolean;
  title?: string;
  size?: ButtonProps["size"];
  variant?: ButtonProps["variant"];
  /** Only the sign, where a phone has no room for the word. */
  icon?: boolean;
  className?: string;
}) {
  const shared = { type: "button", variant, className: cn("max-md:min-w-11", className), title, disabled, "aria-label": icon ? "Download" : undefined, "data-testid": "download", onClick } as const;
  const busy = progress && "Downloading…";
  const face = <><Download aria-hidden />{!icon && "Download"}</>;
  if (!onOriginal) return <Button {...shared} size={icon ? "icon" : size} busy={icon ? undefined : busy} aria-disabled={busy ? true : undefined}>{face}</Button>;
  return (
    <SplitButton
      {...shared}
      busy={busy}
      menuLabel="Download options"
      groups={[[
        { id: "offline", label: "Offline copy", hint: "A single file with images and fonts included. Works without an internet connection.", icon: Download, onSelect: onClick },
        { id: "original", label: "Original file", hint: "The file as it was saved. Best for editing.", icon: FileCode, onSelect: onOriginal },
      ]]}
    >
      {face}
    </SplitButton>
  );
}
