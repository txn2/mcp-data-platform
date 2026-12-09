import type { ProjectField } from "@/api/portal/hooks/projects";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";

// FieldInput is the control one administrator-defined project field is set
// with: a line, a paragraph, a date, an address, a person, or a choice.
export function FieldInput({ field, value, onChange }: { field: ProjectField; value: string; onChange: (v: string) => void }) {
  const id = `field-${field.id}`;
  if (field.type === "long_text") return <Textarea id={id} value={value} rows={3} onChange={(e) => onChange(e.target.value)} />;
  if (field.type === "choice") {
    return (
      <select id={id} className="h-9 w-full rounded-md border bg-background px-2 text-sm" value={value} onChange={(e) => onChange(e.target.value)}>
        <option value="">Not set</option>
        {field.options.map((o) => (
          <option key={o} value={o}>
            {o}
          </option>
        ))}
      </select>
    );
  }
  const type = field.type === "date" ? "date" : field.type === "link" ? "url" : field.type === "person" ? "email" : "text";
  return <Input id={id} type={type} value={value} onChange={(e) => onChange(e.target.value)} placeholder={field.type === "connection" ? "The connection's name" : undefined} />;
}
