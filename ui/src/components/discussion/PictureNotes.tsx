import { Button } from "@/components/ui/button";
import { Note } from "@/components/ui/say";
import { listed } from "@/lib/fileRows";
import type { useWriting } from "./useWriting";

/** What became of pictures and files of a message, where the writer has to do something about it. */
export function PictureNotes({ notes }: { notes?: ReturnType<typeof useWriting>["notes"] }) {
  if (!notes || (notes.lost.length === 0 && !notes.stuck)) return null;
  const { lost, stuck, onSeen, onClear } = notes;
  const one = lost.length === 1;
  return (
    <div className="grid gap-2 px-3 pb-2">
      {lost.length > 0 && (
        <Note tone="warn">
          <p role="alert">{listed(lost)} {one ? "was" : "were"} uploaded too long ago and {one ? "is" : "are"} no longer there. Add {one ? "it" : "them"} again.</p>
          <Button type="button" variant="link" className="h-auto px-0" onClick={onSeen}>Hide</Button>
        </Note>
      )}
      {stuck && (
        <Note tone="warn">
          <p role="alert">The text waits for a picture that is not being uploaded.</p>
          <Button type="button" variant="link" className="h-auto px-0" onClick={onClear}>Take it out of the text</Button>
        </Note>
      )}
    </div>
  );
}
