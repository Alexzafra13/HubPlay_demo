import { beforeEach, describe, expect, it } from "vitest";
import { addRecentSearch, clearRecentSearches, getRecentSearches, removeRecentSearch } from "./recentSearches";

describe("recentSearches", () => {
  beforeEach(() => localStorage.clear());

  it("la última va primera, sin repetir y como mucho 8", () => {
    for (let i = 1; i <= 9; i++) addRecentSearch(`q${i}`);
    addRecentSearch("Q3");
    const list = getRecentSearches();
    expect(list[0]).toBe("Q3");
    expect(list).toHaveLength(8);
    expect(list.filter((q) => q.toLowerCase() === "q3")).toHaveLength(1);
  });

  it("se quitan de una en una o todas", () => {
    addRecentSearch("dune");
    addRecentSearch("alien");
    expect(removeRecentSearch("dune")).toEqual(["alien"]);
    expect(clearRecentSearches()).toEqual([]);
    expect(getRecentSearches()).toEqual([]);
  });
});
