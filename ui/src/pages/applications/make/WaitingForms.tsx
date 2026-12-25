import { formsToApprove, type Bundle, type WaitingForm } from "@/api/applications/bundle";
import { Note } from "@/components/ui/say";
import { ItemLink } from "@/components/ui/values";
import { inBase } from "@/lib/inApp";
import { plural, sayCount } from "@/lib/values";
import type { Navigate } from "../words";

// The forms of an import that people open without signing in here (#3584). It
// approves none of them.

/** Before the import. */
export function FormsToApprove({ bundle, known }: { bundle: Bundle; known: boolean }) {
  const forms = formsToApprove(bundle);
  if (forms.length === 0) return null;
  const one = forms.length === 1;
  return (
    <Note title={`${plural(forms.length, "form")} will wait for an approval.`}>
      People who are not signed in can open {one ? "it" : "each one"} after an administrator has read and approved {known ? "its new version" : "version 1"}:{" "}
      <span className="wrap-anywhere">{forms.map((f) => `/forms/${f}`).join(", ")}</span>
    </Note>
  );
}

const sayNow = ({ approved_version: approved }: WaitingForm) => (approved ? `People who are not signed in get version ${sayCount(approved)} until then.` : "Only people who are signed in can open it until then.");

/** After it, each with the page where its version is read and approved. */
export function FormsWaiting({ forms, onNavigate }: { forms: WaitingForm[]; onNavigate: Navigate }) {
  if (forms.length === 0) return null;
  return (
    <section className="mt-2">
      <p className="font-medium">{plural(forms.length, "form waits", "forms wait")} for the approval of an administrator:</p>
      <ul className="grid list-disc gap-1 pl-4.5">
        {forms.map((f) => {
          const to = `/automations/${encodeURIComponent(f.script_id)}/handlers`;
          return <li key={`${f.script_id}/${f.endpoint}`} className="wrap-anywhere"><ItemLink name={f.script} href={inBase(to)} onOpen={() => onNavigate(to)} />, version {sayCount(f.version)}, at /forms/{f.endpoint}. {sayNow(f)}</li>;
        })}
      </ul>
    </section>
  );
}
