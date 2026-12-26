import { ExternalLink, LogOut, Monitor, Moon, Settings, Sparkles, Sun, UserRound } from "lucide-react";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { useBranding } from "@/api/portal/hooks";
import { Button } from "@/components/ui/button";
import { PersonPicture } from "@/components/ui/values";
import { shownAddress, useAuthStore } from "@/stores/auth";
import { useThemeStore } from "@/stores/theme";

const LOOKS = [
  { value: "system", label: "As on this device", icon: Monitor },
  { value: "light", label: "Light", icon: Sun },
  { value: "dark", label: "Dark", icon: Moon },
] as const;

type Look = (typeof LOOKS)[number]["value"];

/** Where the deployment's own site is, by its host, when it has one. */
function siteName(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

/** Everything about the person in one menu: who they are here, how the portal looks, signing out. */
export function AccountMenu({ onGo, onSignOut }: { onGo: (path: string) => void; onSignOut: () => void }) {
  const user = useAuthStore((s) => s.user);
  if (!user) return null;
  const who = shownAddress(user) || user.user_id;
  const role = [user.is_admin && "Administrator", user.persona].filter(Boolean).join(", ");
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button type="button" variant="ghost" aria-label={`Your account, ${who}`} title="Your account" className="px-1 max-md:min-w-11">
          <PersonPicture email={who} size="large" />
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-68">
        <DropdownMenuLabel className="grid gap-0.5 border-b pb-2 wrap-anywhere">
          <b className="font-semibold">{who}</b>
          {role && <span className="font-normal text-muted-foreground">{role}</span>}
        </DropdownMenuLabel>
        <DropdownMenuItem onSelect={() => onGo("/profile")}><UserRound aria-hidden />Profile</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => onGo("/settings")}><Settings aria-hidden />Settings</DropdownMenuItem>
        <DropdownMenuSeparator />
        <LookChoice />
        <About />
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={onSignOut}><LogOut aria-hidden />Sign out</DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function LookChoice() {
  const { theme, setTheme } = useThemeStore();
  return (
    <>
      <DropdownMenuLabel className="text-xs font-semibold text-muted-foreground">Look</DropdownMenuLabel>
      <DropdownMenuRadioGroup value={theme} onValueChange={(v) => setTheme(v as Look)}>
        {LOOKS.map(({ value, label, icon: Icon }) => (
          <DropdownMenuRadioItem key={value} value={value}><Icon aria-hidden />{label}</DropdownMenuRadioItem>
        ))}
      </DropdownMenuRadioGroup>
    </>
  );
}

/** The version, which opens what changed when the deployment says where that is, and the deployment's own site. */
function About() {
  const { data } = useBranding();
  if (!data?.version && !data?.brand_url) return null;
  return (
    <>
      <DropdownMenuSeparator />
      {data.version && (data.version_url ? (
        <DropdownMenuItem asChild>
          <a href={data.version_url} target="_blank" rel="noopener noreferrer">
            <Sparkles aria-hidden />
            <span className="grid">What is new<span className="text-xs text-muted-foreground">Version {data.version}</span></span>
          </a>
        </DropdownMenuItem>
      ) : (
        <p className="px-2 py-1.5 text-muted-foreground">Version {data.version}</p>
      ))}
      {data.brand_url && (
        <DropdownMenuItem asChild>
          <a href={data.brand_url} target="_blank" rel="noopener noreferrer"><ExternalLink aria-hidden /><span className="min-w-0 wrap-anywhere">{siteName(data.brand_url)}</span></a>
        </DropdownMenuItem>
      )}
    </>
  );
}
