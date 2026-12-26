import { Copy, ExternalLink } from "lucide-react";

import type { SourcePage } from "@/api/admin/hooks/webhookList";
import type { WebhookSourceDetail } from "@/api/admin/types";
import { Button } from "@/components/ui/button";
import { copyText } from "@/lib/copyLink";
import { toAutomation } from "@/pages/automations/routes";
import { InnerLink } from "@/pages/connections/InnerLink";
import { Known, Part, Row } from "./parts";
import type { FactOf } from "./senderFacts";

const whole = (path: string) => `${window.location.origin}${path}`;

const NONE = { title: "", script_id: "", endpoint: "", gone: false, decrypt_personas: [] as string[] };

function Owner({ gone, name, to, go }: { gone?: boolean; name?: string; to: string; go: (path: string) => void }) {
  if (gone) return <>The automation was deleted. The form can no longer be submitted</>;
  return <InnerLink to={to} go={go}>{name ?? "Automation"}</InnerLink>;
}

/** The form whose answers are kept here, and where it is changed. */
export function FormCard({ source, detail, go }: { source: SourcePage; detail: WebhookSourceDetail; go: (path: string) => void }) {
  const { title, endpoint, script_id: script, gone, decrypt_personas: readers } = { ...NONE, ...detail.source.config.form, ...source.form };
  const page = whole(`/forms/${endpoint}`);
  const automation = toAutomation(script, "handlers");
  const facts: FactOf[] = [
    ["Form", title || endpoint],
    ["Page", <code className="text-code wrap-anywhere">{page}</code>],
    ["API URL", <code className="text-code wrap-anywhere">{whole(`/endpoints/${endpoint}`)}</code>],
    ["Owner", <Owner gone={gone} name={source.automations.find((a) => a.id === script)?.name} to={automation} go={go} />],
    ["Access to protected answers", readers.length ? readers.join(", ") : "No one. No persona is set in the automation"],
  ];
  return (
    <Part title="Form">
      <Known facts={facts} />
      {!gone && (
        <Row>
          <Button asChild variant="outline"><a href={page} target="_blank" rel="noreferrer">Open form<ExternalLink aria-hidden /></a></Button>
          <Button type="button" variant="outline" onClick={() => copyText(page, "The URL of the form")}><Copy aria-hidden />Copy URL</Button>
          <Button type="button" variant="link" onClick={() => go(automation)}>Edit automation</Button>
        </Row>
      )}
    </Part>
  );
}
