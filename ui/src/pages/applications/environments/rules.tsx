import type { ReleasedBy } from "@/api/applications/types";
import { RadioField } from "@/components/ui/choice-field";

/** Who can bring a release into an environment. */
export function WhoField({ value, onChange }: { value: ReleasedBy; onChange: (value: ReleasedBy) => void }) {
  return (
    <RadioField
      label="Who can release here"
      value={value}
      onChange={onChange}
      options={[
        { value: "anyone", label: "People and assistants", help: "The assistant of someone who can release can do so without asking first." },
        { value: "people", label: "People only", help: "A release by an assistant waits until a person allows it." },
      ]}
    />
  );
}
