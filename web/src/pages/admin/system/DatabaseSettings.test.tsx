import { describe, it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import "@/i18n";

const db = vi.hoisted(() => ({ data: { driver: "sqlite" } }));
vi.mock("@/api/hooks", () => ({ useAdminDatabase: () => db }));
vi.mock("@/components/admin/BackupPanel", () => ({ BackupPanel: () => <p>copias</p> }));
vi.mock("@/components/admin/database/DatabasePanel", () => ({ DatabasePanel: () => null }));

import DatabaseSettings from "./DatabaseSettings";

const show = () => render(<DatabaseSettings />, { wrapper: MemoryRouter });

describe("DatabaseSettings", () => {
  it("ofrece las copias con SQLite", () => {
    db.data.driver = "sqlite";
    show();
    expect(screen.getByText("copias")).toBeInTheDocument();
  });

  // El servidor contesta 501: los botones solo daban error.
  it("con PostgreSQL dice cómo hacerlas en vez de ofrecer botones que fallan", () => {
    db.data.driver = "postgres";
    show();
    expect(screen.queryByText("copias")).toBeNull();
    expect(screen.getByText(/pg_dump/)).toBeInTheDocument();
  });
});
