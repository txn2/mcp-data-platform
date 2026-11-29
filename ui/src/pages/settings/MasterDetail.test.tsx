import { afterEach, describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { DetailList, DetailListAddButton, DetailListItem, MasterDetail } from "./MasterDetail";

function setWidth(w: number) {
  Object.defineProperty(window, "innerWidth", { configurable: true, value: w });
}

function Panel({ ownPhoneNav = false }: { ownPhoneNav?: boolean }) {
  return (
    <MasterDetail
      backLabel="All connections"
      ownPhoneNav={ownPhoneNav}
      list={
        <DetailList footer={<DetailListAddButton active={false} label="Add Connection" onClick={() => {}} />}>
          <DetailListItem selected={false} onClick={() => {}}>
            acme-warehouse
          </DetailListItem>
        </DetailList>
      }
    >
      <p>the detail</p>
    </MasterDetail>
  );
}

// #2463: on a phone the rail and the detail do not fit side by side, so the
// shell shows one at a time.
describe("MasterDetail at a phone's width", () => {
  afterEach(() => setWidth(1024));

  it("shows the list first, the detail on a tap, and the list again on Back", () => {
    setWidth(375);
    render(<Panel />);
    expect(screen.getByText("acme-warehouse")).toBeInTheDocument();
    expect(screen.queryByText("the detail")).not.toBeInTheDocument();

    fireEvent.click(screen.getByText("acme-warehouse"));
    expect(screen.getByText("the detail")).toBeInTheDocument();
    expect(screen.queryByText("acme-warehouse")).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "All connections" }));
    expect(screen.getByText("acme-warehouse")).toBeInTheDocument();
    expect(screen.queryByText("the detail")).not.toBeInTheDocument();
  });

  it("opens the detail from the add button", () => {
    setWidth(375);
    render(<Panel />);
    fireEvent.click(screen.getByRole("button", { name: "Add Connection" }));
    expect(screen.getByText("the detail")).toBeInTheDocument();
  });

  it("shows both side by side on a wider screen", () => {
    setWidth(1280);
    render(<Panel />);
    expect(screen.getByText("acme-warehouse")).toBeInTheDocument();
    expect(screen.getByText("the detail")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "All connections" })).not.toBeInTheDocument();
  });

  it("leaves a panel with its own phone navigation as it is", () => {
    setWidth(375);
    render(<Panel ownPhoneNav />);
    expect(screen.getByText("the detail")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "All connections" })).not.toBeInTheDocument();
  });
});
