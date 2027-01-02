import { CircleHelp, Search } from "lucide-react";
import { IconButton } from "@/components/ui/button";
import { AccountMenu } from "./AccountMenu";
import { useBrand } from "./nav/useBrand";
import { cn } from "@/lib/utils";

/**
 * The deployment's mark and name, which lead to Home. The mark stands on the
 * middle line of the icons in the bar below, and the name starts where the page
 * starts. A mark wider than the bar starts 12 px from the left, and the name
 * follows it (#3638).
 */
function Logo({ bare, onGo }: { bare: boolean; onGo: (path: string) => void }) {
  const { portalLogo, fallbackLogo, portalTitle } = useBrand();
  return (
    <button
      type="button"
      onClick={() => onGo("/")}
      aria-label={`${portalTitle}, go to Home`}
      title={portalTitle}
      className="flex min-w-0 cursor-pointer items-center text-left font-semibold outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-ring max-md:-ml-1.5 max-md:min-h-control max-md:flex-1 max-md:gap-2 max-md:rounded-md max-md:p-1.5 md:h-full md:min-w-65 md:flex-[0_1_auto] md:focus-visible:-outline-offset-2"
    >
      {/* As wide as the bar and the space beside it, and inside that as wide as the bar without its line. */}
      <span className={cn("flex shrink-0", bare ? "md:min-w-19" : "md:min-w-27")}>
        <span className={cn("flex justify-center md:px-3", bare ? "md:min-w-12.75" : "md:min-w-20.75")}>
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
        </span>
      </span>
      <span className="truncate">{portalTitle}</span>
    </button>
  );
}

/** The bar on top: Home, search, what this page is for, and the reader's account. */
export function TopBar({ bare, search, onSearch, help, onGo, onSignOut }: {
  /** The bar below has only icons, and is narrower. */
  bare: boolean;
  /** The search field, where there is room for it. On a phone a button opens it. */
  search?: React.ReactNode;
  onSearch?: () => void;
  help?: { open: boolean; onToggle: () => void };
  onGo: (path: string) => void;
  onSignOut: () => void;
}) {
  return (
    <header className="col-span-full flex items-center gap-2 border-b bg-card pr-3 max-md:pr-1.5 max-md:pl-4">
      <Logo bare={bare} onGo={onGo} />
      {search && <div className="relative mx-auto min-w-0 flex-[1_1_200px] md:max-w-130 md:min-w-50">{search}</div>}
      {onSearch && <IconButton label="Search" aria-haspopup="dialog" onClick={onSearch}><Search /></IconButton>}
      {help && <IconButton label="About this page" aria-expanded={help.open} onClick={help.onToggle}><CircleHelp /></IconButton>}
      <AccountMenu onGo={onGo} onSignOut={onSignOut} />
    </header>
  );
}
