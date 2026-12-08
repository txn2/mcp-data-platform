import { TriangleAlert } from "lucide-react";
import { Alert, AlertDescription } from "@/components/ui/alert";

// Who may release into an environment (#2938): one setting with the same two
// choices on a site's environments and an application's.

export type WhoMayRelease = "anyone" | "people";

interface Props {
  value: WhoMayRelease;
  onChange: (v: WhoMayRelease) => void;
  /** Whether the reader may open it to agents; what is set already stays choosable. */
  admin: boolean;
  /** What choosing "Anyone who manages it" lets happen, shown while it is chosen. */
  warning?: string;
}

export function WhoMayReleaseField({ value, onChange, admin, warning }: Props) {
  return (
    <fieldset className="space-y-2" data-testid="who-may-release">
      <legend className="mb-2 text-sm font-medium">Who may release</legend>
      <Choice
        label="Anyone who manages it"
        help={admin ? "Agents and scripts can release here too, with nobody asked." : "Only an administrator can choose this."}
        checked={value === "anyone"}
        disabled={!admin}
        onChoose={() => onChange("anyone")}
      />
      <Choice
        label="People only"
        help="An agent's release waits until a person allows it."
        checked={value === "people"}
        onChoose={() => onChange("people")}
      />
      {warning && value === "anyone" && (
        <Alert variant="warning">
          <TriangleAlert aria-hidden />
          <AlertDescription>{warning}</AlertDescription>
        </Alert>
      )}
    </fieldset>
  );
}

function Choice({ label, help, checked, disabled, onChoose }: { label: string; help: string; checked: boolean; disabled?: boolean; onChoose: () => void }) {
  return (
    <label className={`flex items-start gap-2 rounded-md border p-3 ${checked ? "border-primary bg-primary/5" : ""} ${disabled ? "opacity-60" : "cursor-pointer"}`}>
      <input type="radio" name="who-may-release" aria-label={label} className="mt-1" checked={checked} disabled={disabled} onChange={onChoose} />
      <span>
        <span className="block font-medium">{label}</span>
        <span className="block text-xs text-muted-foreground">{help}</span>
      </span>
    </label>
  );
}
