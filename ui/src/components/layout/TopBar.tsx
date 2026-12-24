import { CircleHelp } from "lucide-react";
import { IconButton } from "@/components/ui/button";
import { AccountMenu } from "./AccountMenu";
import { useBrand } from "./nav/useBrand";

/** The deployment's mark and name, which lead to Home. */
function Logo({ onGo }: { onGo: (path: string) => void }) {
  const { portalLogo, fallbackLogo, portalTitle } = useBrand();
  return (
    <button
      type="button"
      onClick={() => onGo("/")}
      aria-label={`${portalTitle}, go to Home`}
      title={portalTitle}
      className="-ml-1.5 flex min-h-control min-w-0 cursor-pointer items-center gap-2 rounded-md p-1.5 text-left font-semibold outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:flex-1 md:flex-[0_1_260px]"
    >
      <img
        src={portalLogo}
        alt=""
        className="h-6 max-w-32 shrink-0 object-contain"
        // A logo that does not load gives way to the portal's own mark.
        onError={(e) => {
          const img = e.target as HTMLImageElement;
          if (img.src !== fallbackLogo) img.src = fallbackLogo;
        }}
      />
      <span className="truncate">{portalTitle}</span>
    </button>
  );
}

/** The bar on top: Home, search, what this page is for, and the reader's account. */
export function TopBar({ search, help, onGo, onSignOut }: {
  /** The search field, when it stands here. On a phone it is in the bar below. */
  search?: React.ReactNode;
  help?: { open: boolean; onToggle: () => void };
  onGo: (path: string) => void;
  onSignOut: () => void;
}) {
  return (
    <header className="col-span-full flex items-center gap-2 border-b bg-card pr-3 pl-3.5 max-md:pr-1.5 max-md:pl-4">
      <Logo onGo={onGo} />
      {search && <div className="relative mx-auto min-w-0 flex-[1_1_200px] md:max-w-130">{search}</div>}
      {help && <IconButton label="About this page" aria-expanded={help.open} onClick={help.onToggle}><CircleHelp /></IconButton>}
      <AccountMenu onGo={onGo} onSignOut={onSignOut} />
    </header>
  );
}
