import { changedSince } from "@/api/changes";
import { toast } from "@/lib/toast";

/** Says what came of a decision about something that waits. Another administrator may have made it first. */
export const decided = (made: Promise<unknown>, said: string) =>
  made.then(
    () => void toast({ text: said }),
    (err: Error) => {
      const since = changedSince(err);
      if (!since) throw new Error(`Nothing was changed: ${err.message}`);
      toast({ text: since.by ? "Someone else just decided this. The page shows what is in use now." : "Nothing was changed, because a newer update arrived. Review the new update, then decide." });
    },
  );
