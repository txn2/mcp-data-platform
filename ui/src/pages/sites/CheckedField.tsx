import { useState, type ComponentProps, type ReactNode } from "react";

import { TextField } from "@/components/ui/text-field";

/**
 * A name that the server checks while it is typed. Its answer can arrive after
 * the reader has left the field, and is then still said.
 */
export function CheckedField({ refusal, error, children, ...field }: Omit<ComponentProps<typeof TextField>, "check"> & { refusal?: string; children?: ReactNode }) {
  const [left, setLeft] = useState(false);
  return (
    <div className="grid gap-1" onBlur={() => setLeft(true)}>
      <TextField {...field} error={error || (left ? refusal : undefined)} check={() => refusal ?? ""} />
      {children}
    </div>
  );
}
