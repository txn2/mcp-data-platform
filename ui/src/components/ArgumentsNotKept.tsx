import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";

/**
 * ArgumentsNotKept is the note on a record of a call whose connection does not
 * keep what callers send (#3183), which tells it from a call that sent nothing.
 */
export function ArgumentsNotKept({ connection }: { connection?: string }) {
  return (
    <Alert role="note" data-testid="arguments-not-kept">
      <AlertTitle>Arguments not kept</AlertTitle>
      <AlertDescription>
        {connection ? `The ${connection} connection does` : "Its connection does"} not keep what callers send.
      </AlertDescription>
    </Alert>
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
      <AlertTitle className="line-clamp-none">This run&apos;s recording leaves out some arguments</AlertTitle>
      <AlertDescription>
        Calls on {listNames(connections)} are recorded without what was sent. A test that replays this run matches those calls by
        their order.
      </AlertDescription>
    </Alert>
  );
}
