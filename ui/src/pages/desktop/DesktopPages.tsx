import { Frame, Waiting } from "@/pages/gate/Frame";
import { NoAnswer } from "@/pages/gate/SignIn";
import { useGateBrand } from "@/pages/gate/useGateBrand";
import { ConfirmSignIn } from "./ConfirmSignIn";
import { APP } from "./downloads";
import { SetUp } from "./SetUp";
import { TurnedOff } from "./TurnedOff";

const SETUP = "/portal/desktop";
const SIGN_IN = `${SETUP}/sign-in`;

const here = () => window.location.pathname.replace(/\/+$/, "");

/** The pages of the desktop app (#3720), which open without signing in to the portal. */
export const isDesktopPage = (): boolean => [SETUP, SIGN_IN].includes(here());

export function DesktopPages() {
  const { brand, branding, loading, again } = useGateBrand();
  if (here() === SIGN_IN) return <Frame brand={brand}><ConfirmSignIn portal={brand.name} /></Frame>;
  if (loading) return <Frame brand={brand}><Waiting title={APP} says="Loading…" /></Frame>;
  if (!branding) return <Frame brand={brand}><NoAnswer problem="down" name={brand.name} onRetry={again} /></Frame>;
  const { desktop } = branding;
  return <Frame brand={brand}>{desktop?.enabled ? <SetUp portal={brand.name} tab={desktop.name} at={desktop.url} /> : <TurnedOff portal={brand.name} />}</Frame>;
}
