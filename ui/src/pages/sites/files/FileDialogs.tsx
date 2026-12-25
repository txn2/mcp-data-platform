import type { Site } from "@/api/sites/site";
import type { Navigate } from "../words";
import { DeleteFile } from "./DeleteFile";
import { MoveFile } from "./MoveFile";
import { NewFile } from "./NewFile";
import { ReplaceFile } from "./ReplaceFile";
import { UploadFiles } from "./UploadFiles";

/** What is done to a file or a folder. The path of a folder ends in "/", and "" is the top. */
export interface FileAsked {
  kind: "new" | "upload" | "replace" | "move" | "delete";
  path: string;
  size?: number;
  /** How many a folder has. */
  files?: number;
}

export interface FileDialogProps {
  site: Site;
  asked: FileAsked;
  onClose: () => void;
  onNavigate: Navigate;
  /** Shows the folder where the result is. */
  onFolder: (folder: string) => void;
  /** On the page of the file: it is gone, or has another name. */
  onGone?: (now: string | null) => void;
}

const DIALOGS = { new: NewFile, upload: UploadFiles, replace: ReplaceFile, move: MoveFile, delete: DeleteFile };

export function FileDialogs(props: FileDialogProps) {
  const Dialog = DIALOGS[props.asked.kind];
  return <Dialog {...props} />;
}
