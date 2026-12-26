import { useState } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { setupServer } from "msw/node";
import { afterAll, afterEach, beforeAll, expect, it } from "vitest";

import { PickManyField } from "@/components/ui/picker";
import type { PickItem } from "./picker";
import { usePeopleSource } from "./pickerPeople";

const server = setupServer();
beforeAll(() => server.listen({ onUnhandledFrame: "bypass" }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

const MANY = Array.from({ length: 80 }, (_, i): PickItem => ({ id: `persona:p${i}`, name: `Persona ${i}`, group: "Personas" }));

function Field() {
  const [value, setValue] = useState<string[]>([]);
  const source = usePeopleSource({}, {}, { before: MANY, after: [{ id: "channel:maria", name: "maria-alerts", group: "Channels" }] });
  return <PickManyField label="Who" source={source} value={value} onChange={setValue} />;
}

it("finds a person behind many personas, which are searched too", async () => {
  server.use(
    http.get("/api/v1/portal/users", ({ request }) => {
      const users = [{ email: "maria@example.com", first_name: "Maria", last_name: "Silva", confirmed: true }].filter((u) => u.email.includes(new URL(request.url).searchParams.get("q") ?? ""));
      return HttpResponse.json({ users, total: users.length });
    }),
  );
  render(<QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}><Field /></QueryClientProvider>);
  const box = screen.getByRole("combobox", { name: "Who" });
  fireEvent.click(box);
  fireEvent.change(box, { target: { value: "maria" } });
  await waitFor(() => expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual([expect.stringContaining("Maria Silva"), expect.stringContaining("maria-alerts")]));
});
