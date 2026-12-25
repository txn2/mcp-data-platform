import { useBranding } from "@/api/portal/hooks";
import { resolvePortalLogo } from "@/lib/portalLogo";
import { useResolvedDark } from "@/stores/theme";

export function LoadingIndicator() {
  const { data: branding } = useBranding();
  const logo = resolvePortalLogo(branding ?? undefined, useResolvedDark());

  return (
    <div className="flex min-h-[200px] flex-col items-center justify-center gap-3">
      <img
        src={logo}
        alt=""
        className="h-16 w-16 animate-pulse-brand"
        onError={(e) => {
          (e.target as HTMLImageElement).style.display = "none";
        }}
      />
      <p className="text-sm text-muted-foreground">Loading...</p>
    </div>
  );
}
