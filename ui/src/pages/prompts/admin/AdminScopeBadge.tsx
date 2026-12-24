import { Globe, MessageSquare, User, Users } from "lucide-react";
import { Badge } from "@/components/ui/badge";

// The admin view names all four scopes. The reader-facing ScopeBadge in
// viewer/ is a different, deliberately coarser taxonomy.

type ScopeStyle = { label: string; icon: typeof Globe };

const scopeStyles: Record<string, ScopeStyle> = {
  global: { label: "Global", icon: Globe },
  persona: { label: "Persona", icon: Users },
  personal: { label: "Personal", icon: User },
  system: { label: "System", icon: MessageSquare },
};

const defaultScopeStyle: ScopeStyle = scopeStyles["personal"]!;

function getScopeStyle(scope: string): ScopeStyle {
  const match = scopeStyles[scope];
  return match !== undefined ? match : defaultScopeStyle;
}

export function AdminScopeBadge({ scope }: { scope: string }) {
  const cfg = getScopeStyle(scope);
  const Icon = cfg.icon;
  return (
    <Badge variant="secondary">
      <Icon />
      {cfg.label}
    </Badge>
  );
}
