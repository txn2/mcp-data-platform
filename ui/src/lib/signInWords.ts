import type { SessionProblem } from "@/stores/auth";

/** Why the way back from the organization's sign-in ended without one. */
export type SignInFault = "denied" | "invalid" | "slow" | "failed";

// The codes the server puts in the address (pkg/browsersession/oidcflow.go). A
// Map, since the code comes from the address and an object would answer
// "constructor".
const FAULTS: ReadonlyMap<string, SignInFault> = new Map([
  ["access_denied", "denied"],
  ["invalid_request", "invalid"],
  ["invalid_state", "slow"],
  ["auth_failed", "failed"],
]);

/** The fault an error code names. A code nobody knows is a failure like any other. */
export function faultOf(code: string | null): SignInFault | null {
  return code ? (FAULTS.get(code) ?? "failed") : null;
}

const WHY: Record<SignInFault, string> = {
  denied: "Your organization’s sign-in stopped before the end. The sign-in was cancelled, or this account does not have access. Try again.",
  invalid: "Signing in is not set up correctly. An administrator has to correct it.",
  slow: "It took too long, or this browser does not keep cookies. Try again.",
  failed: "Something went wrong on the way back from your organization. Try again.",
};

/** Whom to write to about it. Too late or no cookies is the reader's own to solve. */
function tell(fault: SignInFault, help: string | undefined, at: Date): string {
  if (!help || fault === "slow") return "";
  const time = at.toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });
  const start = fault === "invalid" ? "Write" : "If it stays like this, write";
  return ` ${start} to ${help} and name the time, ${time}.`;
}

export function whyNotSignedIn(fault: SignInFault, help?: string, at: Date = new Date()): string {
  return WHY[fault] + tell(fault, help, at);
}

/** What the page says when the portal itself cannot answer. */
export function whyNoAnswer(problem: Exclude<SessionProblem, "">, name: string, help?: string): { title: string; text: string[] } {
  const stays = help ? ` If it stays like this, write to ${help}.` : "";
  if (problem === "failed") return { title: "Something went wrong here", text: [`You were not signed in. Try again in a few minutes.${stays}`] };
  return { title: `${name} cannot be reached just now`, text: ["This is a problem with the service, not with your account.", `Try again in a few minutes.${stays}`] };
}
