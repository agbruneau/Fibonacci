window.FIBONACCI_ATLAS_MANIFEST = {
  "schemaVersion": 1,
  "title": "Atlas d'architecture — Fibonacci",
  "revision": "f9316d91b27aa5cf0d17b5ba7abddc521aea757d",
  "generatedAt": "2026-12-15",
  "portalEntry": "index.html",
  "summary": {
    "diagramsCount": 5,
    "diagnosticsCount": 6,
    "verifiedCitations": 213,
    "analyzedFiles": 382,
    "errors": 0,
    "cycles": 0
  },
  "diagrams": [
    {
      "id": "architecture",
      "type": "architecture",
      "title": "Architecture du monorepo Fibonacci",
      "description": "Vue d'ensemble interactive des 4 laboratoires — FibCPU (ADR-0017 100B, 23 paquets), FibPolyglotte (549 tests contrat), FibGPU (JSONL v2, Colab durci 3941b4e) et FibCPUGPU (C2–C5, internal/fibc FIBC/FIBS/FIBM v1, IPC v3, J5 Colab 4 piliers) —, Web Cockpit Black Dark Blueprint (21 paquets Go, 47 REST + 2 SSE, 6 inv. AST, 7/13 vues, 5 Experts, 125 Vitest + 11 E2E), Atlas et tests/ (13 cibles + TierUltra 100B, 0 CU), avec liens de drilldown vers les 10 autres artefacts.",
      "file": "artifacts/fibonacci-architecture.html",
      "citations": 27,
      "highlights": [
        "11 composants (4 approches incluant FibCPUGPU) et 3 frontières de confiance (0 CU, 127.0.0.1, WSL2)",
        "Web Cockpit Black Dark Blueprint (21 paq. Go, 47 REST + 2 SSE, 6 inv. AST, 7/13 vues, 125 Vitest + 11 E2E)",
        "Liens de drilldown intégrés vers les 10 autres artefacts (dont analysis-fibcpugpu-go.html)"
      ]
    },
    {
      "id": "tree",
      "type": "tree",
      "title": "Carte de navigation du monorepo Fibonacci",
      "description": "Arborescence interactive de 44 nœuds ancrée sur 97 références vérifiées couvrant les 4 approches : FibCPU/ (bigfft/ntt_* & 17 ADR dont 0017), FibPolyglotte/, FibGPU/, FibCPUGPU/ (cmd, internal/{fibc,dag,oracle,sysinfo,protocol,bench,colab,cli}, engines/{common,cpu,cuda}), cockpit/ (adapters/fibcpugpu, FibCpuGpuExpertView.tsx), tests/, architecture/ (approche-4-fibcpugpu.md, Atlas 11 artefacts) et scripts/.",
      "file": "artifacts/fibonacci-repo-tree.html",
      "citations": 97,
      "highlights": [
        "44 nœuds cartographiés sur 97 références vérifiées (25 ADR inventoriés)",
        "Approche 4 FibCPUGPU, FibCPU NTT 3x64b (ADR-0017) et adaptateur/Expert Cockpit",
        "Scripts SAD/Atlas (PDF 8 SVG, harmonisation 11/11, vérification 3/3) et présentation 15 diapos"
      ]
    },
    {
      "id": "sequence",
      "type": "sequence",
      "title": "Protocole Commit-then-Challenge JSONL (FibGPU v2 & FibCPUGPU IPC v3)",
      "description": "Séquence d'échange JSONL bornée <= 2 Kio par trame entre Cockpit API (SEC-CU-01 & NoHybridFlagOutsideColab), orchestrateurs FibGPU v2 / FibCPUGPU IPC v3, workers natifs FLINT / C++20 / CUDA, oracles indépendants (8 premiers hors 36/39 FORBIDDEN_PRIMES, Binet, FibCPU) et barrière 0 CU / Google Colab opt-in (durci 3941b4e & J5 4 piliers).",
      "file": "artifacts/fibgpu-protocol-sequence.html",
      "citations": 18,
      "highlights": [
        "Échange COMMIT/COMMIT_ITEM -> CHALLENGE/CHALLENGE_ITEM (8 premiers hors 36/39 interdits) -> PROOF/PROOF_ITEM -> DONE",
        "Colab opt-in : SEC-CU-01, NoHybridFlagOutsideColab, 3941b4e et J5 4 piliers (0,19 CU)",
        "Parité SHA-256 100B, promotion atomique .tmp -> os.Rename et garde 0 CU par défaut"
      ]
    },
    {
      "id": "lifecycle",
      "type": "lifecycle",
      "title": "Cycle de vie d'un job Web Cockpit",
      "description": "Machine à 11 états d'un job Web Cockpit (21 paquets Go, 47 REST + 2 SSE = 52 routes HTTP, 6 invariants AST) : pré-vol SEC-CU-01 / NoHybridFlagOutsideColab, ordonnanceur à 5 verrous ordonnés sérialisant CUDA FibGPU/FibCPUGPU (locks.updated), PersistingEventSink, JSONLStore .bak / SQLiteStore WAL et stop-all 200/409.",
      "file": "artifacts/cockpit-job-lifecycle.html",
      "citations": 33,
      "highlights": [
        "11 états : pré-vol, 5 verrous ordonnés (CUDA FibGPU/FibCPUGPU), PersistingEventSink et SSE",
        "Double persistance JSONLStore .bak (os.Root) & SQLiteStore WAL, 22 ErrorCode / 16 ErrorActionID",
        "6 invariants AST (SEC-CU-01, NoHybridFlagOutsideColab), reprise crash et garde stop-all 409"
      ]
    },
    {
      "id": "dataflow",
      "type": "dataflow",
      "title": "Flux de données FIBC v1, FIBS/FIBM v1, sci O(1) et parité (tests/)",
      "description": "Pipeline binaire FIBC v1 en streaming O(1) RAM et flux FIBS/FIBM v1 (FibCPUGPU/internal/fibc), notation scientifique O(1) sans float64, vérification boîte noire sur 13 cibles locales (30 tests top-level, 0 CU) et paliers FIB_TEST_TIER standard..ultra jusqu'à F(100B).",
      "file": "artifacts/fibc-parity-dataflow.html",
      "citations": 38,
      "highlights": [
        "FIBC v1 (en-tête 24 o LE + limbes uint64 LSW-first) + FIBS/FIBM v1 (FibCPUGPU/internal/fibc)",
        "Streaming O(1) RAM (64/256 Kio), 13 cibles locales, 30 tests et garde 0 CU (ErrColabForbidden)",
        "Paliers standard..ultra (50B/100B), parité SHA-256 64/64 et oracle modulaire à 8 premiers"
      ]
    }
  ],
  "diagnostics": [
    {
      "id": "root-ts",
      "scope": "Monorepo (TS/JS)",
      "language": "TypeScript",
      "title": "Diagnostic TypeScript / JS — Monorepo",
      "description": "Graphe de dépendances, carte stellaire radiale et vue 3D Three.js des modules TypeScript et JavaScript (cockpit/web incluant FibCpuGpuExpertView, FibPolyglotte/ts, architecture/atlas, architecture/scripts), adossés au diagramme d'architecture (0 erreur, 0 cycle runtime ; 1 avert. type-only hooks ↔ lib).",
      "file": "artifacts/analysis-root-ts.html",
      "analyzedFiles": 81,
      "modules": 14,
      "edges": 22,
      "findings": {
        "total": 73,
        "error": 0,
        "warning": 34,
        "info": 39
      },
      "topLead": "Cycle type-only hooks ↔ lib (avert., 0 cycle runtime) ; ArchitectureView dans cockpit/web/src/views/ArchitectureView.tsx : complexité 100 (777 lignes) ; FibCpuGpuExpertView.tsx : 1 560 lignes"
    },
    {
      "id": "fibcpu-go",
      "scope": "FibCPU/",
      "language": "Go",
      "title": "Diagnostic Go — FibCPU",
      "description": "Analyse statique de la Clean Architecture Go de FibCPU (post-ADR-0017 hybride Fermat + NTT 3x64b 100B) : 21 modules analysés, 48 arêtes verrouillées, 0 erreur et 0 cycle d'import.",
      "file": "artifacts/analysis-fibcpu-go.html",
      "analyzedFiles": 134,
      "modules": 21,
      "edges": 48,
      "findings": {
        "total": 19,
        "error": 0,
        "warning": 2,
        "info": 17
      },
      "topLead": "AppConfig.Validate dans internal/config/config.go : complexité cyclomatique 27 (112 lignes) ; internal/bigfft/fft_poly.go : 1 578 lignes"
    },
    {
      "id": "cockpit-go",
      "scope": "cockpit/",
      "language": "Go",
      "title": "Diagnostic Go — Web Cockpit",
      "description": "Analyse statique du serveur Go Web Cockpit (API 47 REST + 2 SSE, docsapi os.Root, ordonnanceur 5 verrous, pré-vol, adaptateurs incluant fibcpugpu, Colab, persistance JSONL/SQLite WAL et FileStore) : 20 modules, 78 arêtes, 0 erreur et 0 cycle.",
      "file": "artifacts/analysis-cockpit-go.html",
      "analyzedFiles": 66,
      "modules": 20,
      "edges": 78,
      "findings": {
        "total": 111,
        "error": 0,
        "warning": 36,
        "info": 75
      },
      "topLead": "*Service.buildColabRunArgs dans internal/colab/adapter.go : complexité cyclomatique 81 (219 lignes)"
    },
    {
      "id": "fibgpu-go",
      "scope": "FibGPU/",
      "language": "Go",
      "title": "Diagnostic Go — FibGPU",
      "description": "Analyse statique de l'orchestrateur Go zéro dépendance FibGPU (CLI, protocole JSONL v2, oracles, FIBC et Colab durci 3941b4e) : 7 modules, 9 arêtes, 0 erreur et 0 cycle.",
      "file": "artifacts/analysis-fibgpu-go.html",
      "analyzedFiles": 37,
      "modules": 7,
      "edges": 9,
      "findings": {
        "total": 12,
        "error": 0,
        "warning": 1,
        "info": 11
      },
      "topLead": "internal/protocol : concentration statique (3 des 6 autres modules en dépendent, 50 %)"
    },
    {
      "id": "fibcpugpu-go",
      "scope": "FibCPUGPU/",
      "language": "Go",
      "title": "Diagnostic Go — FibCPUGPU",
      "description": "Analyse statique de l'orchestrateur Go zéro dépendance FibCPUGPU (Approche 4 : CLI 9 commandes, IPC JSONL v3, feuille pure internal/fibc FIBC/FIBS/FIBM v1, DAG C4, oracles 39 primes et J5 Colab 4 piliers) : 9 modules, 12 arêtes, 0 erreur et 0 cycle.",
      "file": "artifacts/analysis-fibcpugpu-go.html",
      "analyzedFiles": 57,
      "modules": 9,
      "edges": 12,
      "findings": {
        "total": 18,
        "error": 0,
        "warning": 3,
        "info": 15
      },
      "topLead": "internal/cli/hybrid_exec.go : 1 656 lignes (seuil 1 500) ; internal/cli regroupe 42 % des LOC analysées"
    },
    {
      "id": "tests-go",
      "scope": "tests/",
      "language": "Go",
      "title": "Diagnostic Go — Suite consolidée tests/",
      "description": "Analyse statique du module transversal tests/ (streaming FIBC v1 O(1) RAM et runner boîte noire 13 cibles + TierUltra 100B, 0 CU) : 2 modules, 1 arête, 0 erreur et 0 cycle.",
      "file": "artifacts/analysis-tests-go.html",
      "analyzedFiles": 7,
      "modules": 2,
      "edges": 1,
      "findings": {
        "total": 10,
        "error": 0,
        "warning": 2,
        "info": 8
      },
      "topLead": "discoverFibPolyglotte dans runner/discover.go : complexité cyclomatique 34 (92 lignes)"
    }
  ],
  "sadDocuments": [
    {
      "id": "sad-global",
      "title": "SAD global (architecture/README.md)",
      "path": "../README.md",
      "kind": "markdown"
    },
    {
      "id": "sad-detaillee-md",
      "title": "SAD exhaustif (Markdown)",
      "path": "../SAD-architecture-detaillee.md",
      "kind": "markdown"
    },
    {
      "id": "sad-detaillee-pdf",
      "title": "SAD exhaustif (PDF)",
      "path": "../SAD-architecture-detaillee.pdf",
      "kind": "pdf"
    },
    {
      "id": "presentation-html",
      "title": "Présentation HTML interactive",
      "path": "../presentation.html",
      "kind": "html"
    },
    {
      "id": "analyse-comparative",
      "title": "Analyse comparative et décision",
      "path": "../analyse-comparative-et-decision.md",
      "kind": "markdown"
    }
  ]
};
