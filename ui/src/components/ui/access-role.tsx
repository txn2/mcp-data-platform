import { ChevronDown } from "lucide-react";

import type { AccessRole } from "@/lib/access";
import { cn } from "@/lib/utils";
import { Button } from "./button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "./dropdown-menu";

interface Props {
  /** "Role of Jordan Lee" */
  label: string;
  roles: AccessRole[];
  value: string;
  onChange: (role: string) => void;
  /** Why the others cannot be chosen now. They stay in the menu, so it is read. */
  fixed?: string;
  /** What takes it away altogether, set apart below. */
  remove?: { label: string; onSelect: () => void };
  /** Without a border, in a dialog where every line has one. */
  quiet?: boolean;
  className?: string;
}

const Words = ({ label, help }: { label: string; help: string }) => (
  <span className="min-w-0 flex-1 wrap-anywhere">
    <span className="block font-medium">{label}</span>
    <span className="block text-xs text-muted-foreground">{help}</span>
  </span>
);

/** What one person or persona may do, changed where it stands. */
export function AccessRoleMenu({ label, roles, value, onChange, fixed, remove, quiet, className }: Props) {
  const now = roles.find((r) => r.value === value)?.label ?? value;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant={quiet ? "ghost" : "outline"} aria-label={`${label}: ${now}`} className={cn("font-normal", className)}>
          {now}
          <ChevronDown aria-hidden />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-68">
        <DropdownMenuRadioGroup value={value} onValueChange={(v) => { if (fixed === undefined && v !== value) onChange(v); }}>
          {roles.map((r) => {
            const off = fixed !== undefined && r.value !== value;
            return (
              <DropdownMenuRadioItem key={r.value} value={r.value} aria-disabled={off || undefined} className="max-md:min-h-11" onSelect={(e) => { if (off) e.preventDefault(); }}>
                <Words label={r.label} help={off ? fixed : r.help} />
              </DropdownMenuRadioItem>
            );
          })}
        </DropdownMenuRadioGroup>
        {remove && (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem variant="destructive" className="max-md:min-h-11" onSelect={remove.onSelect}>{remove.label}</DropdownMenuItem>
          </>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
