import { useDescriptionText, type ApiDescription, type OneCatalog } from "@/api/admin/hooks/apiCatalogs";
import { Button } from "@/components/ui/button";
import { CodeBlock } from "@/components/ui/code";
import { Sheet } from "@/components/ui/sheet";
import { Loaded } from "@/pages/connections/parts";

const language = (text: string, { format }: ApiDescription) => {
  if (format === "graphql") return "GraphQL";
  if (text.trimStart().startsWith("<")) return "XML";
  return text.trimStart().startsWith("{") ? "JSON" : "YAML";
};

/** The text as the portal keeps it. It is changed by replacing it. */
export function DescriptionText({ catalog, description, onClose }: { catalog: OneCatalog; description: ApiDescription; onClose: () => void }) {
  const text = useDescriptionText(catalog.id, description.name);
  return (
    <Sheet open wide title={description.title} about="The text of this API description" onClose={onClose} dirty={false} footer={<Button type="button" onClick={onClose}>Close</Button>}>
      <Loaded from={text} what="The text">{({ content }) => <CodeBlock title="Text" language={language(content, description)} text={content} none="It has no text." />}</Loaded>
    </Sheet>
  );
}
