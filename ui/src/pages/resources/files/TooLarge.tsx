import type { FolderTooLarge } from "@/api/resources/types";
import { Note } from "@/components/ui/say";
import { plural, sayNumber } from "@/lib/values";
import { nameOf } from "./place";

/** A folder with more files than one move carries: the folders in it that can be moved, and what to do with the files directly in it (#3730). */
export function TooLarge({ of: { files, limit, direct, at_once, folders, more_folders = 0 } }: { of: FolderTooLarge }) {
  const some = folders.length > 0;
  return (
    <Note tone="error" title={`This folder has ${sayNumber(files)} files. One move takes up to ${sayNumber(limit)}.`}>
      <div className="grid gap-2">
        {some && (
          <>
            <p>Move the folders in it one at a time:</p>
            <ul className="grid gap-1">
              {folders.map((f) => (
                <li key={f.path} className="flex flex-wrap justify-between gap-x-3">
                  <span className="min-w-0 font-medium wrap-anywhere">{nameOf(f.path)}</span>
                  <span className="tabular-nums">{plural(f.files, "file")}{f.files > limit && ", more than one move takes"}</span>
                </li>
              ))}
              {more_folders > 0 && <li>{plural(more_folders, "more folder")}</li>}
            </ul>
          </>
        )}
        {direct > 0 && <p>{some ? `${plural(direct, "file is", "files are")} not in any of these folders.` : "It has no folders in it."} Open the folder, select the files and move them, up to {sayNumber(at_once)} at a time, or ask an assistant to move all of them.</p>}
      </div>
    </Note>
  );
}
