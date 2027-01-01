// The packages of Plexara Desktop, by the kind of computer (plexara/desktop).

export const APP = "Plexara Desktop";

export type System = "mac" | "windows" | "linux";

export interface Package {
  label: string;
  file: string;
}

interface Offer {
  name: string;
  /** What most computers with this system need. */
  first: Package;
  /** How to tell whether it is the right one. */
  which?: string;
  others: { for: string; packages: Package[] }[];
}

export const OFFERS: Record<System, Offer> = {
  mac: {
    name: "macOS",
    first: { label: "Download for Apple silicon", file: "mac-arm64.dmg" },
    which: "Most Macs made since late 2020 have Apple silicon. To check, open the Apple menu and select About This Mac.",
    others: [{ for: "Mac with an Intel processor:", packages: [{ label: "Download for Intel", file: "mac-x64.dmg" }] }],
  },
  windows: {
    name: "Windows",
    first: { label: "Download for Windows", file: "win-x64.exe" },
    others: [{ for: "Computer with an Arm processor:", packages: [{ label: "Download for Arm", file: "win-arm64.exe" }] }],
  },
  linux: {
    name: "Linux",
    first: { label: "Download AppImage", file: "linux-x86_64.AppImage" },
    which: "The AppImage runs on most distributions. Use .deb for Debian or Ubuntu, and .rpm for Fedora or Red Hat.",
    others: [
      { for: "Other packages:", packages: [{ label: ".deb", file: "linux-amd64.deb" }, { label: ".rpm", file: "linux-x86_64.rpm" }] },
      { for: "For Arm processors:", packages: [{ label: "AppImage", file: "linux-arm64.AppImage" }, { label: ".deb", file: "linux-arm64.deb" }, { label: ".rpm", file: "linux-aarch64.rpm" }] },
    ],
  },
};

/** The newest release, whatever its number is. */
export const addressOf = (p: Package): string => `https://github.com/plexara/desktop/releases/latest/download/plexara-desktop-${p.file}`;

const SYSTEMS: [RegExp, System][] = [[/Macintosh/, "mac"], [/Windows/, "windows"], [/Linux|X11|CrOS/, "linux"]];

/** What the reader's device is: a computer the app runs on, or a phone or tablet it does not. */
export function deviceOf({ userAgent, maxTouchPoints }: Pick<Navigator, "userAgent" | "maxTouchPoints"> = navigator): System | "phone" {
  // An iPad says that it is a Mac, and no Mac has a touch screen.
  const tablet = /Macintosh/.test(userAgent) && maxTouchPoints > 1;
  if (tablet || /iPhone|iPad|Android/.test(userAgent)) return "phone";
  return SYSTEMS.find(([is]) => is.test(userAgent))?.[1] ?? "windows";
}

/** Opens the app and offers this portal as a tab. It holds nothing secret (#3720). */
export const setupLink = (origin: string, name: string): string => `plexara://connect?${new URLSearchParams({ v: "1", url: origin, name }).toString()}`;
