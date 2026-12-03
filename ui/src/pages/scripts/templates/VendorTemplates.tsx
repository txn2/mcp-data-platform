import { useVendorTemplates } from "@/api/portal/hooks/vendorTemplates";
import { SectionCard } from "@/components/patterns/SectionCard";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table";

// VendorTemplates is the templates the vendors of the reader's API catalogs
// publish (#2880), each copied into an automation of their own with Use this.
// Nothing is shown while there are none.

export function templatePath(catalog: string, name: string): string {
  return `/automations/templates/${encodeURIComponent(catalog)}/${encodeURIComponent(name)}`;
}

export function VendorTemplates({ onNavigate }: { onNavigate: (path: string) => void }) {
  const { data: templates } = useVendorTemplates();
  if (!templates || templates.length === 0) return null;
  return (
    <SectionCard title="Templates" className="mt-4">
      <p className="mb-2 text-sm text-muted-foreground">
        Copy one into an automation of your own. A template can't be run itself.
      </p>
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Template</TableHead>
            <TableHead>From</TableHead>
            <TableHead className="w-0" />
          </TableRow>
        </TableHeader>
        <TableBody>
          {templates.map((t) => (
            <TableRow key={`${t.catalog}/${t.name}`}>
              <TableCell>
                <code className="text-sm">{t.name}</code>
                {t.description && <p className="text-xs text-muted-foreground">{t.description}</p>}
              </TableCell>
              <TableCell>
                <Badge variant="info">{t.vendor || t.catalog}</Badge>
              </TableCell>
              <TableCell>
                <Button type="button" variant="outline" size="sm" onClick={() => onNavigate(templatePath(t.catalog, t.name))}>
                  Use this
                </Button>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </SectionCard>
  );
}
