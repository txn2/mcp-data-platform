import { Frame } from "@/pages/gate/Frame";
import { NotYet } from "@/pages/gate/NotYet";
import { useGateBrand } from "@/pages/gate/useGateBrand";
import { useLookAgain } from "@/pages/gate/useLookAgain";
import { useAuthStore } from "@/stores/auth";

/**
 * Shown when the caller authenticated but their roles map to no persona, which
 * the portal API reports as 403 from /me.
 */
export function AccessDenied() {
  const { brand } = useGateBrand();
  const email = useAuthStore((s) => s.deniedEmail);
  const logout = useAuthStore((s) => s.logout);
  return <Frame brand={brand}><NotYet name={brand.name} email={email} looking={useLookAgain()} onSwitch={logout} /></Frame>;
}
