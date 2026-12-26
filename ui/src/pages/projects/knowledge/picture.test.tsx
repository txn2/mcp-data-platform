import { useState } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { http, HttpResponse } from "msw";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { NewPicture } from "@/components/MarkdownEditor";
import { fileListHandlers } from "@/mocks/handlers/fileLists";
import { renderAt } from "@/test/serve";
import { endProjects, pick, press, serveProjects } from "@/test/projects";
import { usePicture } from "./PictureSheet";

afterEach(endProjects);

function Editor() {
  const picture = usePicture("prj_web");
  const [got, setGot] = useState<NewPicture | null | undefined>();
  return <><button type="button" onClick={() => void picture.ask().then(setGot)}>Picture</button><output>{got === undefined ? "" : JSON.stringify(got)}</output>{picture.sheet}</>;
}

const got = () => screen.getByRole("status", { hidden: true }).textContent;
const choose = async (file: File) => {
  await screen.findByRole("dialog");
  fireEvent.change(document.querySelector("input[type=file]")!, { target: { files: [file] } });
};
const MAP = () => new File(["png"], "store-map.png", { type: "image/png" });

describe("a picture in a page of the project", () => {
  it("is saved with the files of the project, and has the words that describe it", async () => {
    serveProjects(http.post("*/api/v1/resources", () => HttpResponse.json({ id: "res-new" }, { status: 201 })));
    renderAt("/", () => <Editor />);
    await press("Picture");
    await choose(MAP());
    expect(await screen.findByRole("textbox", { name: "Alternative text" })).toHaveValue("store map");
    await press("Add image");
    await waitFor(() => expect(got()).toBe(JSON.stringify({ name: "store map", address: "/api/v1/resources/res-new/content" })));
    const form = vi.mocked(fetch).mock.calls.find(([path]) => path === "/api/v1/resources")?.[1]?.body as FormData;
    expect(["scope", "scope_id", "path", "display_name"].map((k) => form.get(k))).toEqual(["project", "prj_web", "pictures", "store map"]);
  });

  it("keeps what was chosen when it was not saved", async () => {
    serveProjects(http.post("*/api/v1/resources", () => HttpResponse.json({ error: "You only read this project." }, { status: 403 })));
    renderAt("/", () => <Editor />);
    await press("Picture");
    await choose(MAP());
    await press("Add image");
    expect(await screen.findByText(/You only read this project\. Your text is not changed\./)).toBeInTheDocument();
    expect(screen.getByText("store-map.png")).toBeInTheDocument();
    expect(got()).toBe("");
  });

  it("says who sees one that another library keeps", async () => {
    serveProjects(http.get("*/api/v1/portal/resources/list", () => HttpResponse.json({ items: [{ id: "res-9", name: "Logo", filename: "logo.png", library: "persona:marketing", library_name: "Marketing" }], total: 1 })), ...fileListHandlers);
    renderAt("/", () => <Editor />);
    await press("Picture");
    await pick("Or select one from Resources", /^Logo/);
    expect(await screen.findByText("Only people who can open Marketing can see this image.")).toBeInTheDocument();
    await press("Add image");
    await waitFor(() => expect(got()).toContain("/api/v1/resources/res-9/content"));
  });
});
