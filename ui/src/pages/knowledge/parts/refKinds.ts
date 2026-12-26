import { BookA, BookOpen, FileText, Folder, FolderOpen, Layers, LayoutGrid, MessageSquareText, Network, Package, Plug, ScrollText, Table2, Tag, TableProperties, Zap, type LucideIcon } from "lucide-react";

/** Everything a reference can name, by the word in the reference, in the order it is listed. */
export const KINDS: Record<string, { one: string; many: string; icon: LucideIcon }> = {
  resource: { one: "Resource", many: "Resources", icon: FileText },
  knowledge_page: { one: "Page", many: "Knowledge pages", icon: BookOpen },
  dataset: { one: "Table", many: "Tables", icon: Table2 },
  column: { one: "Column", many: "Columns", icon: TableProperties },
  glossary_term: { one: "Term", many: "Terms", icon: BookA },
  glossary_node: { one: "Group of terms", many: "Groups of terms", icon: Folder },
  tag: { one: "Tag", many: "Tags", icon: Tag },
  domain: { one: "Domain", many: "Domains", icon: Layers },
  data_product: { one: "Data product", many: "Data products", icon: Package },
  asset: { one: "Asset", many: "Assets", icon: LayoutGrid },
  collection: { one: "Collection", many: "Collections", icon: FolderOpen },
  script: { one: "Automation", many: "Automations", icon: Zap },
  prompt: { one: "Prompt", many: "Prompts", icon: MessageSquareText },
  connection: { one: "Connection", many: "Connections", icon: Plug },
  schema_document: { one: "API description", many: "API descriptions", icon: ScrollText },
};

export const OTHER = { one: "Something else", many: "Other things", icon: Network };

export const kindOfRef = (reference: string): string => /^mcp:([a-z_]+):/.exec(reference)?.[1] ?? "";
