import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

// NameField is a rename dialog's new name (#2875), with the problem found in
// it under the field.

/** NameField is the new name and the problem found in it. */
export function NameField({ id, value, onChange, problem }: { id: string; value: string; onChange: (v: string) => void; problem: string }) {
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>New name</Label>
      <Input id={id} value={value} onChange={(e) => onChange(e.target.value)} aria-invalid={problem !== ""} autoComplete="off" />
      {problem && <p className="text-xs text-destructive">{problem}</p>}
    </div>
  );
}
