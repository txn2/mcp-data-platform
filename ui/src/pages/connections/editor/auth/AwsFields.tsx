import { Cloud } from "lucide-react";

import { PickOneField } from "@/components/ui/picker";
import type { PickItem } from "@/lib/picker";
import { textOf } from "../config";
import { useEditor } from "../context";
import { TextOf } from "../fields";
import { REGIONS, typedRegion } from "../kinds/s3";
import { SecretOf } from "../SecretOf";

/** The names that services sign with, which are not always the names they are known by. */
const SERVICES: PickItem[] = ([
  ["execute-api", "API Gateway"], ["sqs", "Simple Queue Service"], ["sns", "Simple Notification Service"], ["ses", "Simple Email Service"], ["lambda", "Lambda"],
  ["bedrock", "Bedrock"], ["es", "OpenSearch Service"], ["aoss", "OpenSearch Serverless"], ["appsync", "AppSync"], ["s3", "S3"], ["sts", "Security Token Service"],
] as const).map(([id, detail]) => ({ id, name: id, detail, icon: Cloud }));

const typedService = (text: string): PickItem | null => (/^[a-z0-9][a-z0-9-]{0,63}$/.test(text.trim()) ? { id: text.trim(), name: text.trim(), detail: "Entered", icon: Cloud } : null);

const known = (items: PickItem[], id: string): PickItem[] => (id ? [items.find((i) => i.id === id) ?? { id, name: id }] : []);

/** Each request is signed for Amazon Web Services (Signature Version 4) with a pair of access keys. */
export function AwsFields() {
  const { config, set } = useEditor();
  const [region, service] = [textOf(config, "aws_region"), textOf(config, "aws_service")];
  return (
    <>
      <PickOneField
        label="Region" required missing="Choose the region of the service." help="Usually part of the base URL, such as sqs.eu-central-1.amazonaws.com." value={region || null} onChange={(v) => set({ aws_region: v ?? undefined })} known={known(REGIONS, region)}
        source={{ word: ["region", "regions"], placeholder: "Search, for example Frankfurt", items: REGIONS, accept: typedRegion, hint: "Or enter one, such as us-east-1" }}
      />
      <PickOneField
        label="Service" required missing="Choose the service." help="The short name that AWS uses in signatures. Usually the first part of the base URL." value={service || null} onChange={(v) => set({ aws_service: v ?? undefined })} known={known(SERVICES, service)}
        source={{ word: ["service", "services"], placeholder: "Search, for example queue or API Gateway", items: SERVICES, accept: typedService, hint: "Or enter one, such as sqs" }}
      />
      <TextOf k="aws_access_key_id" label="Access key ID" required max={128} code check={(v) => (/^[\w.-]+$/.test(v.trim()) ? "" : "An access key ID contains only letters, numbers, dots, dashes and underscores.")} />
      <SecretOf k="aws_secret_access_key" label="Secret access key" help="Used to sign each request. It is not sent." required />
    </>
  );
}
