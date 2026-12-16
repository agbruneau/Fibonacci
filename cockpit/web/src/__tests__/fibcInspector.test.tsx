import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { useEffect } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { SseHandlers } from "../api/sse";
import { CockpitProvider } from "../hooks/useCockpitState";
import { useNavUi } from "../hooks/useNavUi";
import type {
  FibcInspectResponse,
  FibcVerifyOutput,
  StorageSummary,
} from "../types/api";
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

    // Purge exports/ opens native <dialog>, confirms POST /api/v1/storage/purge
    fireEvent.click(screen.getByRole("button", { name: "Purger exports/" }));
    const dialog = screen.getByRole("dialog");
    expect(dialog.tagName).toBe("DIALOG");
    expect(dialog).toHaveAttribute("open");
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

  it("fibc_inspector_uses_single_h2_selects_frames_activates_dropzone_copies_and_streams_verify", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    const writeTextMock = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      configurable: true,
      value: { writeText: writeTextMock },
    });

    const multiPageResp: FibcInspectResponse = {
      compressed_zst: false,
      multi_frame: true,
      total_frames: 2,
      stream_sha256: "e".repeat(64),
      page: 1,
      page_size: 200,
      frames: [
        {
          n: "10",
          bitlen: "6",
          num_limbs: "1",
          byte_count: "32",
          sha256: "1".repeat(64),
          low64: "0x0000000000000037",
          top_limbs: ["0x0000000000000037"],
          sci: "5.500000e+1",
          binet_ok: true,
          binet_bounds: { min_bitlen: "5", max_bitlen: "7" },
          residues: EIGHT_LARGE_PRIMES.map((p) => ({
            prime: p,
            actual: "55",
            expected: "55",
            ok: true,
          })),
        },
        {
          n: "94",
          bitlen: "65",
          num_limbs: "2",
          byte_count: "40",
          sha256: "2".repeat(64),
          low64: "0x1111111111111111",
          top_limbs: ["0x0000000000000001", "0x1111111111111111"],
          sci: "1.974027e+19",
          binet_ok: true,
          binet_bounds: { min_bitlen: "64", max_bitlen: "66" },
          residues: EIGHT_LARGE_PRIMES.map((p) => ({
            prime: p,
            actual: "94",
            expected: "94",
            ok: true,
          })),
        },
      ],
    };

    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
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
          new Response(
            JSON.stringify({ total_bytes: "0", quota_bytes: "100", buckets: [] }),
            { status: 200 },
          ),
        );
      }
      if (url === "/api/v1/fibc/inspect") {
        return Promise.resolve(
          new Response(JSON.stringify(multiPageResp), { status: 200 }),
        );
      }
      if (url === "/api/v1/fibc/verify") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              job_id: "verify_live_1",
              stream_url: "/api/v1/jobs/verify_live_1/events",
            }),
            { status: 202 },
          ),
        );
      }
      return Promise.resolve(new Response("{}", { status: 200 }));
    });

    const { container } = render(
      <CockpitProvider>
        <FibcInspectorView connectFn={mockConnect} />
      </CockpitProvider>,
    );

    // Single <h2> heading, zero <h1> inside FibcInspectorView
    expect(container.querySelectorAll("h1")).toHaveLength(0);
    expect(container.querySelectorAll("h2")).toHaveLength(1);

    // Dropzone click & keyboard (Enter / Space) trigger file input click
    const fileInput = screen.getByLabelText("Téléverser un fichier FIBC");
    const clickSpy = vi.spyOn(fileInput, "click");
    const dropzone = container.querySelector(".dropzone") as HTMLElement;
    expect(dropzone).not.toBeNull();
    fireEvent.click(dropzone);
    fireEvent.keyDown(dropzone, { key: "Enter" });
    fireEvent.keyDown(dropzone, { key: " " });
    expect(clickSpy).toHaveBeenCalledTimes(3);

    // Inspect oracle.fibc -> navigate to frame index 1 (N=94) via frame selector
    fireEvent.click(
      await screen.findByRole("button", { name: "Inspecter oracle.fibc" }),
    );
    const frameSelect = await screen.findByLabelText(
      /Sélectionner une trame de la page/i,
    );
    fireEvent.change(frameSelect, { target: { value: "1" } });

    await waitFor(() => {
      expect(screen.getByText("65 bits / 2 limbs")).toBeInTheDocument();
      expect(screen.getByText("1.974027e+19")).toBeInTheDocument();
    });

    // Copy buttons for SHA-256 and limbs
    fireEvent.click(
      screen.getByRole("button", { name: "Copier le SHA-256 de la trame" }),
    );
    expect(writeTextMock).toHaveBeenCalledWith("2".repeat(64));

    fireEvent.click(
      screen.getByRole("button", { name: "Copier les limbs de tête" }),
    );
    expect(writeTextMock).toHaveBeenCalledWith(
      "0x0000000000000001\n0x1111111111111111",
    );

    // Live verifyFibc via expert.completed (fibc_verify)
    fireEvent.click(
      screen.getByRole("button", { name: "Lancer fibgpu verify --json" }),
    );
    await waitFor(() => {
      expect(handlersByUrl.has("/api/v1/jobs/verify_live_1/events")).toBe(true);
    });

    const verifyPayload: FibcVerifyOutput = {
      schema_version: 1,
      file: "oracle.fibc",
      n: "94",
      bitlen: "65",
      num_limbs: "2",
      sha256: "2".repeat(64),
      sci: "1.974027e+19",
      verified: true,
      challenge_primes_count: 8,
      fibcpu_cross_check: true,
      parity_ok: true,
      verify_ms: 4.7,
    };
    act(() => {
      const h = handlersByUrl.get("/api/v1/jobs/verify_live_1/events")!;
      h.onEvent?.("expert.completed", {
        job_id: "verify_live_1",
        kind: "fibc_verify",
        status: "succeeded",
        payload: verifyPayload,
      });
      h.onEvent?.("job.completed", {
        job_id: "verify_live_1",
        state: "succeeded",
        finished_at: "2026-12-11T12:10:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(screen.getByText(/Vérification CLI réussie/i)).toBeInTheDocument();
      expect(screen.getByText(/8 nombre\(s\) premier\(s\)/i)).toBeInTheDocument();
      expect(screen.getByText("4.7 ms")).toBeInTheDocument();
    });
  });

  it("fibc_inspector_auto_inspects_requestedFibcFile_and_resets_it_to_null", async () => {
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
            new Response(
              JSON.stringify({ total_bytes: "0", quota_bytes: "100", buckets: [] }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/fibc/inspect") {
          return Promise.resolve(
            new Response(JSON.stringify(makeMultiFrameInspectResponse()), {
              status: 200,
            }),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    function RequestOracleSeed() {
      const { requestedFibcFile, setRequestedFibcFile } = useNavUi();
      useEffect(() => {
        setRequestedFibcFile("oracle.fibc");
      }, [setRequestedFibcFile]);
      return (
        <output data-testid="requested-fibc-state">
          {requestedFibcFile ?? "null"}
        </output>
      );
    }

    render(
      <CockpitProvider>
        <RequestOracleSeed />
        <FibcInspectorView />
      </CockpitProvider>,
    );

    await waitFor(() => {
      expect(screen.getByText(/Page 1\/11/i)).toBeInTheDocument();
    });

    expect(screen.getByTestId("requested-fibc-state")).toHaveTextContent("null");
    expect(
      screen.getByLabelText(/Ou choisir un fichier confiné/i),
    ).toHaveValue("fibpoly_contracts:oracle.fibc");
    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/fibc/inspect",
      expect.objectContaining({
        method: "POST",
        body: expect.stringContaining('"file_id":"oracle.fibc"'),
      }),
    );
  });

  it("fibc_inspector_supports_fibcpugpu_contracts_and_fibcpugpu_verifier_cli", async () => {
    const handlersByUrl = new Map<string, SseHandlers>();
    const mockConnect = vi.fn((url: string, handlers: SseHandlers) => {
      handlersByUrl.set(url, handlers);
      return { close: vi.fn() };
    });

    const singleFrame94: FibcInspectResponse = {
      compressed_zst: false,
      multi_frame: false,
      total_frames: 1,
      stream_sha256: "a".repeat(64),
      page: 1,
      page_size: 200,
      frames: [
        {
          n: "94",
          bitlen: "65",
          num_limbs: "2",
          byte_count: "40",
          sha256: "b".repeat(64),
          low64: "0x1111111111111111",
          top_limbs: ["0x0000000000000001", "0x1111111111111111"],
          sci: "1.974027e+19",
          binet_ok: true,
          binet_bounds: { min_bitlen: "64", max_bitlen: "66" },
          residues: EIGHT_LARGE_PRIMES.map((p) => ({
            prime: p,
            actual: "94",
            expected: "94",
            ok: true,
          })),
        },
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
                    id: "fib_94.fibc",
                    name: "fib_94.fibc",
                    source: "fibcpugpu_contracts",
                    size_bytes: "40",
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
            new Response(
              JSON.stringify({ total_bytes: "0", quota_bytes: "100", buckets: [] }),
              { status: 200 },
            ),
          );
        }
        if (url === "/api/v1/fibc/inspect") {
          return Promise.resolve(
            new Response(JSON.stringify(singleFrame94), { status: 200 }),
          );
        }
        if (url === "/api/v1/fibc/verify") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                job_id: "verify_fibcpugpu_1",
                stream_url: "/api/v1/jobs/verify_fibcpugpu_1/events",
              }),
              { status: 202 },
            ),
          );
        }
        return Promise.resolve(new Response("{}", { status: 200 }));
      });

    const { container } = render(
      <CockpitProvider>
        <FibcInspectorView connectFn={mockConnect} />
      </CockpitProvider>,
    );

    expect(container.querySelectorAll("h1")).toHaveLength(0);
    expect(container.querySelectorAll("h2")).toHaveLength(1);

    const fileSelect = screen.getByLabelText(
      /Ou choisir un fichier confiné/i,
    ) as HTMLSelectElement;
    await waitFor(() => {
      expect(
        Array.from(fileSelect.options).some(
          (opt) =>
            opt.value === "fibcpugpu_contracts:fib_94.fibc" &&
            opt.textContent?.includes("FibCPUGPU/contracts"),
        ),
      ).toBe(true);
    });

    fireEvent.change(fileSelect, {
      target: { value: "fibcpugpu_contracts:fib_94.fibc" },
    });

    await waitFor(() => {
      expect(screen.getByText("65 bits / 2 limbs")).toBeInTheDocument();
      expect(screen.getByText("FIBC v1 valide")).toBeInTheDocument();
    });

    expect(fetchMock).toHaveBeenCalledWith(
      "/api/v1/fibc/inspect",
      expect.objectContaining({
        method: "POST",
        body: expect.stringContaining('"source":"fibcpugpu_contracts"'),
      }),
    );

    const verifierSelect = screen.getByLabelText(
      "Vérificateur CLI FIBC",
    ) as HTMLSelectElement;
    expect(verifierSelect.value).toBe("fibgpu");
    expect(
      screen.getByRole("button", { name: "Lancer fibgpu verify --json" }),
    ).toBeInTheDocument();

    fireEvent.change(verifierSelect, { target: { value: "fibcpugpu" } });
    const verifyBtn = screen.getByRole("button", {
      name: "Lancer fibcpugpu verify --json",
    });
    fireEvent.click(verifyBtn);

    await waitFor(() => {
      const verifyCall = fetchMock.mock.calls.find(
        (c) => String(c[0]) === "/api/v1/fibc/verify",
      );
      expect(verifyCall).toBeDefined();
      const body = JSON.parse(String(verifyCall![1]?.body));
      expect(body).toEqual({
        file_id: "fib_94.fibc",
        source: "fibcpugpu_contracts",
        parity: false,
        verifier: "fibcpugpu",
      });
    });

    await waitFor(() => {
      expect(
        handlersByUrl.has("/api/v1/jobs/verify_fibcpugpu_1/events"),
      ).toBe(true);
    });

    const out: FibcVerifyOutput = {
      schema_version: 1,
      file: "fib_94.fibc",
      n: "94",
      bitlen: "65",
      num_limbs: "2",
      sha256: "b".repeat(64),
      sci: "1.974027e+19",
      verified: true,
      challenge_primes_count: 8,
      fibcpu_cross_check: null,
      parity_ok: null,
      verify_ms: 2.3,
      verifier: "fibcpugpu",
      format: "FIBC-v1",
      frame_count: 1,
      command_preview: "fibcpugpu verify --json fib_94.fibc",
    };

    act(() => {
      const h = handlersByUrl.get("/api/v1/jobs/verify_fibcpugpu_1/events")!;
      h.onEvent?.("expert.completed", {
        job_id: "verify_fibcpugpu_1",
        kind: "fibc_verify",
        status: "succeeded",
        payload: out,
      });
      h.onEvent?.("job.completed", {
        job_id: "verify_fibcpugpu_1",
        state: "succeeded",
        finished_at: "2026-12-15T12:00:00Z",
        total_cu_delta: 0,
      });
    });

    await waitFor(() => {
      expect(screen.getByText(/Vérification CLI réussie/i)).toBeInTheDocument();
      expect(screen.getByText("FIBC-v1 (1 trame(s))")).toBeInTheDocument();
      expect(screen.getByText("2.3 ms")).toBeInTheDocument();
    });
  });
});
