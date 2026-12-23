// One-link server pairing: invite card, join card and the plain-language
// error mapping. API is mocked; the security check itself is covered by
// the Go tests (federation/invite_link_test.go).

import { describe, it, expect, vi, beforeEach } from "vitest";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router";
import "@/i18n";

import { ApiError } from "@/api/types";

const apiMock = vi.hoisted(() => ({
  listInvites: vi.fn(),
  generateInvite: vi.fn(),
  inspectInviteLink: vi.fn(),
  acceptInviteLink: vi.fn(),
  getAllLibraries: vi.fn(),
  listPeerShares: vi.fn(),
}));
vi.mock("@/api/client", () => ({ api: apiMock }));

import { InviteFriendCard } from "./InviteFriendCard";
import { JoinWithLinkCard } from "./JoinWithLinkCard";
import { inviteErrorMessage, looksLikeInviteLink } from "./inviteUi";
import type { TFunction } from "i18next";

const LINK = "https://ana.example.com/join#hp1.ABCDEFGHIJKLMNOP.aGFzaGhhc2hoYXNoaGFzaGhhc2hoYXNoaGFzaGhhc2g";

function wrap(node: React.ReactElement) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return (
    <QueryClientProvider client={client}>
      <MemoryRouter>{node}</MemoryRouter>
    </QueryClientProvider>
  );
}

const invite = (over: Partial<Record<string, unknown>> = {}) => ({
  id: "inv-1",
  code: "hp-invite-ABCDEFGHIJKLMNOP",
  expires_at: new Date(Date.now() + 23.5 * 3_600_000).toISOString(),
  link: LINK,
  base_url: "https://ana.example.com",
  reach: "public",
  https: true,
  ...over,
});

beforeEach(() => {
  Object.values(apiMock).forEach((m) => m.mockReset());
  apiMock.listInvites.mockResolvedValue([]);
  apiMock.getAllLibraries.mockResolvedValue([]);
  apiMock.listPeerShares.mockResolvedValue([]);
});

describe("inviteUi", () => {
  it("recognises pasted invite links", () => {
    expect(looksLikeInviteLink(LINK)).toBe(true);
    expect(looksLikeInviteLink("Únete: " + LINK)).toBe(true);
    expect(looksLikeInviteLink("hp-invite-ABCDEF")).toBe(false);
    expect(looksLikeInviteLink("https://ana.example.com")).toBe(false);
  });

  it("explains each failure in plain words", () => {
    const t = ((_k: string, o?: Record<string, unknown>) =>
      String(o?.defaultValue ?? "")) as unknown as TFunction;
    const msg = (code: string) =>
      inviteErrorMessage(new ApiError(400, { error: { code, message: "x" } }), t);
    expect(msg("PEER_KEY_MISMATCH")).toMatch(/seguridad/i);
    expect(msg("INVITE_EXPIRED")).toMatch(/caducado/i);
    expect(msg("PEER_UNREACHABLE")).toMatch(/no se puede llegar/i);
    expect(msg("SOMETHING_ELSE")).toMatch(/inténtalo de nuevo/i);
  });
});

describe("InviteFriendCard", () => {
  it("creates an invitation and shows the link to share", async () => {
    apiMock.generateInvite.mockResolvedValue(invite());
    render(wrap(<InviteFriendCard />));
    fireEvent.click(await screen.findByRole("button", { name: /crear invitación|create invitation/i }));
    expect(await screen.findByDisplayValue(LINK)).toBeInTheDocument();
    expect(screen.getByText(/23 h|24 h/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /copiar enlace|copy link/i })).toBeInTheDocument();
  });

  it("hides the link once the friend has used it", async () => {
    apiMock.generateInvite.mockResolvedValue(invite());
    const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <InviteFriendCard />
        </MemoryRouter>
      </QueryClientProvider>,
    );
    fireEvent.click(await screen.findByRole("button", { name: /crear invitación|create invitation/i }));
    expect(await screen.findByDisplayValue(LINK)).toBeInTheDocument();
    // Ya usada: el servidor deja de listarla.
    apiMock.listInvites.mockResolvedValue([]);
    await client.refetchQueries();
    await waitFor(() => expect(screen.queryByDisplayValue(LINK)).not.toBeInTheDocument());
  });

  it("warns when the link only works inside the home network", async () => {
    apiMock.listInvites.mockResolvedValue([
      invite({ base_url: "http://192.168.1.10:8096", reach: "local", https: false }),
    ]);
    render(wrap(<InviteFriendCard />));
    expect(await screen.findByText(/misma red|same network/i)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /url pública|public url/i })).toHaveAttribute(
      "href",
      "/admin/system/network",
    );
  });
});

describe("JoinWithLinkCard", () => {
  it("verifies a pasted link, connects and offers what to share", async () => {
    apiMock.inspectInviteLink.mockResolvedValue({
      server_uuid: "srv-ana",
      name: "Casa de Ana",
      pubkey_words: [],
    });
    apiMock.acceptInviteLink.mockResolvedValue({
      id: "peer-1",
      name: "Casa de Ana",
      status: "paired",
    });
    render(wrap(<JoinWithLinkCard />));

    fireEvent.change(screen.getByRole("textbox", { name: /enlace de invitación|invitation link/i }), {
      target: { value: "  " + LINK + " " },
    });
    expect(await screen.findByText(/identidad verificada|identity verified/i)).toBeInTheDocument();
    expect(apiMock.inspectInviteLink).toHaveBeenCalledWith(LINK);

    fireEvent.click(screen.getByRole("button", { name: /conectar con casa de ana|connect with casa de ana/i }));
    await waitFor(() => expect(apiMock.acceptInviteLink).toHaveBeenCalledWith(LINK));
    expect(await screen.findByText(/conectado con casa de ana|connected with casa de ana/i)).toBeInTheDocument();
  });

  it("refuses an impostor with a clear message and no connect button", async () => {
    apiMock.inspectInviteLink.mockRejectedValue(
      new ApiError(409, { error: { code: "PEER_KEY_MISMATCH", message: "x" } }),
    );
    render(wrap(<JoinWithLinkCard />));
    fireEvent.change(screen.getByRole("textbox", { name: /enlace de invitación|invitation link/i }), {
      target: { value: LINK },
    });
    expect(await screen.findByRole("alert")).toHaveTextContent(/seguridad|safety/i);
    expect(screen.queryByRole("button", { name: /conectar con|connect with/i })).not.toBeInTheDocument();
  });

  it("nudges when what was pasted is not a link", async () => {
    render(wrap(<JoinWithLinkCard />));
    fireEvent.change(screen.getByRole("textbox", { name: /enlace de invitación|invitation link/i }), {
      target: { value: "hp-invite-ABCDEF" },
    });
    expect(await screen.findByText(/enlace completo|whole link/i)).toBeInTheDocument();
    expect(apiMock.inspectInviteLink).not.toHaveBeenCalled();
  });
});
