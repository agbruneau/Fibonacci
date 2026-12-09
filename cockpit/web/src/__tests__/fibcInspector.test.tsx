import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CockpitProvider } from "../hooks/useCockpitState";
import type { FibcInspectResponse, StorageSummary } from "../types/api";
import { FibcInspectorView } from "../views/FibcInspectorView";

const EIGHT_LARGE_PRIMES = [
  "4611686018427387847",
  "4611686018427387819",
  "4611686018427387791",
  "4611686018427387759",
  "4611686018427387747",
  "4611686018427387731",
  "4611686018427387679",
  "4611686018427387643",
];

function makeMultiFrameInspectResponse(): FibcInspectResponse {
  return {
    compressed_zst: false,
    multi_frame: true,
    total_frames: 2001,
    stream_sha256: "f".repeat(64),
    page: 1,
    page_size: 200,
    frames: [
      {
        n: "10000000000",
        bitlen: "6942419136",
        num_limbs: "108475299",
        byte_count: "867802416",
        sha256: "725499faec5b" + "0".repeat(52),
        low64: "0x0000000000000005",
        top_limbs: ["0x9c42e81b12345678", "0x0000a3f187654321"],
        sci: "1.413521e+2089876402",
        binet_ok: true,
        binet_bounds: {
          min_bitlen: "6942419136",
          max_bitlen: "6942419136",
        },
        residues: EIGHT_LARGE_PRIMES.map((p) => ({
          prime: p,
          actual: "1234567890123456789",
          expected: "1234567890123456789",
          ok: true,
        })),
      },
    ],
  };
}

describe("Task 16: FibcInspectorView (multi-frame, uint64 primes, sci slider, parity gate & purge modal)", () => {
  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("fibc_inspector_paginates_multiframe_preserves_uint64_primes_and_gates_parity", async () => {
    const storageSummary: StorageSummary = {
      total_bytes: "867802416",
      quota_bytes: "5368709120",
      buckets: [
        { name: "exports", bytes: "867802416", file_count: 1 },
      ],
    };

    const fetchMock = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input) => {
        const url = String(input);
        if (url === "/api/v1/fibc/files") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                files: [
                  {
                    id: "oracle.fibc",
                    name: "oracle.fibc",
                    source: "fibpoly_contracts",
                    size_bytes: "229464",
                    compressed_zst: false,
                  },
                ],
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/storage") {
          return Promise.resolve(
            new Response(JSON.stringify(storageSummary), { status: 200 }),
          );
        }
        if (url === "/api/v1/fibc/inspect") {
          return Promise.resolve(
            new Response(JSON.stringify(makeMultiFrameInspectResponse()), {
              status: 200,
            }),
          );
        }
        if (url === "/api/v1/fibc/sci") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                sci: "1.41352105675803e+2089876402",
                precision: 15,
              }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/storage/purge") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                scope: "exports",
                deleted_files: 1,
                freed_bytes: "867802416",
              }),
              { status: 200 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    render(
      <CockpitProvider>
        <FibcInspectorView />
      </CockpitProvider>,
    );

    // Click guided empty-state action "Inspecter oracle.fibc"
    const inspectOracleBtn = await screen.findByRole("button", {
      name: "Inspecter oracle.fibc",
    });
    fireEvent.click(inspectOracleBtn);

    // Multi-frame 2001 frames (page_size=200) -> Page 1/11
    await waitFor(() => {
      expect(screen.getByText(/Page 1\/11/i)).toBeInTheDocument();
    });

    // All 8 uint64 primes (> 2^62) preserved verbatim as strings (RF-FE-01)
    for (const prime of EIGHT_LARGE_PRIMES) {
      expect(screen.getByText(prime)).toBeInTheDocument();
    }

    // Filter by N input works
    const filterInput = screen.getByLabelText("Filtrer par N :");
    fireEvent.change(filterInput, { target: { value: "10000000000" } });
    fireEvent.click(screen.getByRole("button", { name: "Filtrer" }));
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/fibc/inspect",
        expect.objectContaining({
          method: "POST",
          body: expect.stringContaining('"filter_n":"10000000000"'),
        }),
      );
    });

    // sci slider 1..34 calls POST /api/v1/fibc/sci
    const slider = screen.getByLabelText("Précision scientifique inspecteur");
    fireEvent.change(slider, { target: { value: "15" } });
    await waitFor(() => {
      expect(
        screen.getByText("1.41352105675803e+2089876402"),
      ).toBeInTheDocument();
    });

    // verify --parity disabled for N = 10 000 000 000 (> 10^8)
    const verifyParityBtn = screen.getByRole("button", {
      name: "verify --parity",
    });
    expect(verifyParityBtn).toBeDisabled();

    // Purge exports/ opens focus-trapped ModalDialog, confirms POST /api/v1/storage/purge
    fireEvent.click(screen.getByRole("button", { name: "Purger exports/" }));
    expect(screen.getByRole("dialog")).toHaveAttribute("aria-modal", "true");
    fireEvent.click(screen.getByRole("button", { name: "Confirmer la purge" }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        "/api/v1/storage/purge",
        expect.objectContaining({
          method: "POST",
          body: JSON.stringify({ scope: "exports" }),
        }),
      );
    });
  });
});
