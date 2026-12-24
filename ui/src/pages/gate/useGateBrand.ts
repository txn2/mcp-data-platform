import { useBranding, type Branding } from "@/api/portal/hooks";
import { usePortalTitle } from "@/hooks/usePortalTitle";
import { resolvePortalLogo } from "@/lib/portalLogo";
import { useResolvedDark } from "@/stores/theme";

/** Whose portal this is, as the pages before it say. */
export interface GateBrand {
  name: string;
  logo: string;
}

export interface GateBranding {
  brand: GateBrand;
  /** What the deployment set. Missing while it is read, and when it could not be. */
  branding: Branding | null | undefined;
  loading: boolean;
  /** Reads it again, after the portal could not be reached. */
  again: () => Promise<unknown>;
}

/** The deployment's name and logo, and the browser tab's title kept on it. */
export function useGateBrand(): GateBranding {
  const { data: branding, isLoading, refetch } = useBranding();
  const { portalTitle } = usePortalTitle();
  const logo = resolvePortalLogo(branding ?? undefined, useResolvedDark());
  return { brand: { name: portalTitle, logo }, branding, loading: isLoading, again: refetch };
}
