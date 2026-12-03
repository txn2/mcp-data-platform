import { usePersonaPeople } from "@/api/admin/hooks";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { EditorSection } from "./sections";

// PeopleSection is who holds the persona (#2269, #2882): the people it is
// assigned to in the platform, the identity provider roles that give it, and
// who holds it together with another persona, whose access a change here
// changes too.

export function PeopleSection({ name }: { name: string }) {
  const { data, isLoading, error } = usePersonaPeople(name);
  return (
    <EditorSection id="people" title="People" governs="Who holds this persona now.">
      {isLoading ? (
        <p className="text-sm text-muted-foreground">Loading...</p>
      ) : error || !data ? (
        <p className="text-sm text-destructive">Who holds this persona could not be read.</p>
      ) : (
        <div className="max-w-3xl space-y-4 text-sm">
          <div>
            <h4 className="font-medium">Assigned in the platform</h4>
            <p className="text-muted-foreground">{data.assigned.length ? data.assigned.join(", ") : "No one"}</p>
          </div>
          <div>
            <h4 className="font-medium">Identity provider roles that grant it</h4>
            <p className="text-muted-foreground">
              {data.roles.length ? (
                <>
                  <span className="font-mono">{data.roles.join(", ")}</span> ·{" "}
                  {data.signed_in_with === 1
                    ? "1 person signed in with it last"
                    : `${data.signed_in_with} people signed in with it last`}
                </>
              ) : (
                "None"
              )}
            </p>
          </div>
          {data.held_with.length > 0 && (
            <div className="space-y-2">
              <h4 className="font-medium">Held together with another persona</h4>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Person</TableHead>
                    <TableHead>Also holds</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {data.held_with.map((h) => (
                    <TableRow key={h.email}>
                      <TableCell>{h.email}</TableCell>
                      <TableCell>{h.also.join(", ")}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
              <p className="text-xs text-muted-foreground">Changing this persona changes their access too.</p>
            </div>
          )}
        </div>
      )}
    </EditorSection>
  );
}
