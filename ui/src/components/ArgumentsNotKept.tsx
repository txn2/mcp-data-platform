import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Note } from "@/components/ui/say";

/**
 * ArgumentsNotKept is the note on a record of a call whose connection does not
 * keep what callers send (#3183), which tells it from a call that sent nothing.
 */
export function ArgumentsNotKept({ connection }: { connection?: string }) {
  return (
    <div data-testid="arguments-not-kept">
      <Note title="The request was not recorded">
        {connection ? `The ${connection} connection` : "Its connection"} is set up not to record requests.
      </Note>
    </div>
  );
}

/** listNames joins connection names as a sentence does. */
function listNames(names: string[]): string {
  if (names.length < 2) return names.join("");
  return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

/** RecordingLeavesOutArguments is the same note on a script's run, for the recording a test replays. */
export function RecordingLeavesOutArguments({ connections }: { connections?: string[] }) {
  if (!connections || connections.length === 0) return null;
  return (
    <Alert role="note" data-testid="recording-leaves-out-arguments">
      <AlertTitle className="line-clamp-none">Some arguments of this run were not recorded</AlertTitle>
      <AlertDescription>
        Calls on {listNames(connections)} are recorded without their arguments. Tests that replay this run match these calls by their order.
      </AlertDescription>
    </Alert>
  );
}
