import { describe, it, expect } from "vitest";
import { formFieldsKey, makeInitialLiveTvFormState } from "./liveTvFormState";

describe("formFieldsKey", () => {
  it("cambia al editar un campo de TV en directo", () => {
    const base = makeInitialLiveTvFormState();
    const edited = { ...base, m3uURL: "http://x/list.m3u" };
    expect(formFieldsKey("n", "", "livetv", edited)).not.toBe(
      formFieldsKey("n", "", "livetv", base),
    );
  });
});
