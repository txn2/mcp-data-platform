import type { CheckResult, SignInService } from "@/api/applications/signIn";
import type { Difference } from "@/components/patterns/SavedFirst";
import { filled, newRow, textOf, type Row, type RowColumn } from "@/lib/rows";
import { sayDuration } from "@/lib/values";

// The settings of a sign-in service as they are typed (#3372).

export const TEXT_MOST = 512;
export const SCOPES_MOST = 20;
export const MINUTE = 60;
export const LONGEST = 30 * 24 * 3_600;

const SCOPES = ["openid", "profile", "email"];

export const NEW_SERVICE: SignInService = {
  issuer: "", client_id: "", client_secret: "", scopes: SCOPES, claim_subject: "sub", claim_email: "email", claim_name: "name", claim_roles: "", require_verified_email: true, session_seconds: 8 * 3_600, idle_seconds: 3_600, signed_out_redirect: "",
};

export const SCOPE: RowColumn[] = [{ id: "name", label: "Information", required: true, max: 100, placeholder: "groups" }];

export interface Draft extends Omit<SignInService, "scopes" | "session_seconds" | "idle_seconds" | "client_secret" | "signed_out_redirect"> {
  scopes: Row[];
  session: number | null;
  idle: number | null;
  secret: string | null;
  /** What people see after they sign out. */
  out: "page" | "start" | "other";
  outPath: string;
}

export function draftOf(service: SignInService): Draft {
  const { scopes, session_seconds, idle_seconds, client_secret, signed_out_redirect: to = "", ...rest } = service;
  return {
    ...rest, claim_roles: rest.claim_roles ?? "", scopes: scopes.map((s) => newRow(SCOPE, [s])), session: session_seconds, idle: idle_seconds, secret: client_secret || null,
    out: to === "" ? "page" : to === "/" ? "start" : "other", outPath: to === "/" ? "" : to,
  };
}

export function serviceOf({ scopes, session, idle, secret, out, outPath, ...rest }: Draft): SignInService {
  return {
    issuer: rest.issuer.trim().replace(/\/$/, ""), client_id: rest.client_id.trim(), client_secret: secret ?? "", scopes: filled(SCOPE, scopes).map((r) => textOf(r, "name").trim()),
    claim_subject: rest.claim_subject, claim_email: rest.claim_email, claim_name: rest.claim_name, claim_roles: rest.claim_roles, require_verified_email: rest.require_verified_email,
    session_seconds: session ?? 0, idle_seconds: idle ?? 0, signed_out_redirect: out === "page" ? "" : out === "start" ? "/" : outPath.trim(),
  };
}

export const checkIssuer = (text: string) => (/^https:\/\/[^\s/]+\.[^\s/]+/.test(text.trim()) ? "" : "Enter an address that starts with https://");
export const checkPath = (text: string) => (/^\/(?!\/)\S*$/.test(text.trim()) ? "" : "Enter a path that starts with one /, such as /goodbye.");

/** Which settings a person has to look at before an administrator allows them. */
export const needsApproval = (old: SignInService | undefined, now: SignInService) =>
  !old || old.issuer !== now.issuer || old.client_id !== now.client_id || old.client_secret !== now.client_secret || old.scopes.join(" ") !== now.scopes.join(" ");

const SHOWN: [keyof SignInService, string][] = [["issuer", "Address of the sign-in service"], ["client_id", "Client ID"], ["client_secret", "Client secret"]];
const TIMES: [keyof SignInService, string][] = [["session_seconds", "Longest time"], ["idle_seconds", "Without activity"]];

/** What somebody else saved while the form was open. */
export function differentIn(was: SignInService = NEW_SERVICE, theirs: SignInService = NEW_SERVICE): Difference[] {
  const other = (s: SignInService) => JSON.stringify(serviceOf({ ...draftOf(s), issuer: "", client_id: "", secret: null, session: 0, idle: 0 }));
  return [
    ...SHOWN.filter(([k]) => was[k] !== theirs[k]).map(([k, label]) => ({ label, theirs: String(theirs[k]) || "None" })),
    ...TIMES.filter(([k]) => was[k] !== theirs[k]).map(([k, label]) => ({ label, theirs: sayDuration(Number(theirs[k]) * 1000) })),
    ...(other(was) === other(theirs) ? [] : [{ label: "Other settings", theirs: "Changed. Select “Use their values” to see them." }]),
  ];
}

/** The same of a secret that was typed for the test. */
const OF_TYPED: Partial<Record<CheckResult["outcome"], { ok: boolean; text: string }>> = {
  works: { ok: true, text: "The connection works. The sign-in service accepts the client ID and the secret you typed. Make sure that the stored secret above has the same value." },
  refused: { ok: false, text: "The sign-in service refused the secret you typed. Enter it again, or create a new one in the sign-in service." },
};

export const sayTest = (result: CheckResult, typed: boolean) => (typed && OF_TYPED[result.outcome]) || sayCheck(result);

/** What a check came to, for the person who typed the address. */
export function sayCheck({ outcome, host, detail }: CheckResult): { ok: boolean; text: string } {
  switch (outcome) {
    case "found": return { ok: true, text: `Found: ${host}` };
    case "works": return { ok: true, text: "The connection works. The sign-in service accepts the client ID and the secret." };
    case "no_answer": return { ok: false, text: "No sign-in service answers at this address. Copy the address again from the settings of the sign-in service." };
    case "private_address": return { ok: false, text: "This address is inside a private network, so the portal does not ask it." };
    case "not_saved": return { ok: false, text: "This sign-in service is not saved for the application, so the stored secret was not sent to it. Enter the secret to test it." };
    case "refused": return { ok: false, text: "The sign-in service refused the client secret. Select another secret, or create a new one in the sign-in service." };
    default: return { ok: false, text: `The sign-in service gave no clear answer${detail ? `: ${detail}` : "."} Try to sign in after you save.` };
  }
}
