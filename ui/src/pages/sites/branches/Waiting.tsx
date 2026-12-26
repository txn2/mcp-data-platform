import type { BranchCheck } from "@/api/sites/branches";
import { Note } from "@/components/ui/say";
import { When } from "@/components/ui/values";
import { sayCount } from "@/lib/values";
import { PersonName } from "../frame/SiteHead";
import { quoted } from "../words";

/** A release in dev that nobody promoted yet, which this one would take the place of. */
export function Waiting({ check }: { check: BranchCheck }) {
  const w = check.waiting;
  if (!check.dev_release || !w) return null;
  return (
    <Note tone="warn" title={`dev of ${check.original} has a release that is not in prod yet.`}>
      <p><PersonName email={w.created_by} /> published release {sayCount(check.dev_release)} <When at={w.created_at} />{w.note?.trim() ? <>: <span className="wrap-anywhere">{quoted(w.note.trim())}</span></> : "."} If you release this branch, it replaces that release in dev.</p>
    </Note>
  );
}
