import { sayHour, sayWeekday } from "@/lib/values";

/** What visitors read while a site is offline and nobody wrote anything. */
export const SAY_OFFLINE = "This site is offline for now.";

export const sayBack = (at: Date) => `${sayWeekday(at)}, ${sayHour(at)}`;

/** The steps of a publish on the server. */
export const PHASE_WORDS = ["Reading the files", "Writing the files", "Making the pages", "Showing the release in dev"];
/** The same for one publish. The server reads the files of one at a time. */
export const phaseWords = (job: { phase: string }) => (job.phase === "Waiting for another publish" ? ["Waiting until another publish is done", ...PHASE_WORDS.slice(1)] : PHASE_WORDS);
