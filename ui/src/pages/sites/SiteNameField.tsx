import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";

/** SiteNameField is the name of a site being made: why it cannot be used, or the address its dev would have. */
export function SiteNameField({ id, value, onChange, refusal, preview }: { id: string; value: string; onChange: (v: string) => void; refusal: string; preview: string }) {
  return (
    <div className="space-y-1">
      <Label htmlFor={id}>Name</Label>
      <Input id={id} value={value} autoFocus aria-invalid={refusal ? true : undefined} aria-describedby={`${id}-note`} onChange={(e) => onChange(e.target.value)} />
      <p id={`${id}-note`} className={`break-all text-xs ${refusal ? "text-destructive" : "text-muted-foreground"}`}>
        {refusal || (preview && `Preview address ${preview}`)}
      </p>
    </div>
  );
}
