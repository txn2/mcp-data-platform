import { MarkdownRenderer } from "@/components/renderers/MarkdownRenderer";
import { useAuthStore } from "@/stores/auth";

const SETTINGS_PATH = `${(import.meta.env.BASE_URL || "/").replace(/\/$/, "")}/admin/settings/sites`;

// DNSInstructions is which DNS record a domain needs, as the deployment's
// administrator wrote it (#3045): on a site's Domains tab, Admin > Domains and
// both Add domain dialogs. The server sends the text only to someone who
// manages the site or an administrator. With none saved it shows nothing, or,
// where emptyNote is set, a link to the setting for an administrator.
export function DNSInstructions({ text, emptyNote }: { text?: string; emptyNote?: boolean }) {
  const isAdmin = useAuthStore((s) => s.user?.is_admin ?? false);
  if (text) {
    return (
      <section aria-label="DNS instructions" className="rounded-lg border border-blue-500/30 bg-blue-500/5 px-4 py-3">
        <h3 className="mb-2 text-sm font-medium">DNS instructions</h3>
        <div className="break-words">
          <MarkdownRenderer content={text} bare />
        </div>
      </section>
    );
  }
  if (!emptyNote || !isAdmin) return null;
  return (
    <p className="text-sm text-muted-foreground">
      No DNS instructions are saved, so people adding a domain are not told which record to create.{" "}
      <a href={SETTINGS_PATH} className="text-primary underline underline-offset-2">
        Add DNS instructions
      </a>
      .
    </p>
  );
}
