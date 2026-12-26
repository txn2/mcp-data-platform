import { describe, it, expect, vi, afterEach } from "vitest";
import { render, screen, cleanup, fireEvent, within } from "@testing-library/react";

// The external mark (#2290) wherever people are chosen or listed: the share
// picker and Admin > Users. The step of a session has its own test.

const { directory } = vi.hoisted(() => ({
  directory: { users: [] as { email: string; first_name?: string; confirmed: boolean; external?: boolean }[] },
}));

vi.mock("@/api/portal/hooks", () => ({
  useDirectoryUsers: () => ({ data: { users: directory.users, total: directory.users.length } }),
}));

import { Picker } from "@/components/ui/picker";
import { usePeopleSource } from "@/lib/pickerPeople";

const People = () => <Picker label="Person" source={usePeopleSource()} value={[]} onChange={vi.fn()} />;

afterEach(cleanup);

describe("the share picker", () => {
  it("marks each person outside the organization", () => {
    directory.users = [
      { email: "dana@client-a.example.com", first_name: "Dana", confirmed: true, external: true },
      { email: "ann@example.com", first_name: "Ann", confirmed: true },
    ];
    render(<People />);
    fireEvent.click(screen.getByRole("combobox"));
    const options = screen.getAllByRole("option");
    expect(within(options[0]!).getByText("External")).toBeTruthy();
    expect(within(options[1]!).queryByText("External")).toBeNull();
  });
});
