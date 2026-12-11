window.FIBONACCI_ATLAS_MANIFEST = {
  "schemaVersion": 1,
  "title": "Atlas d'architecture — Fibonacci",
  "revision": "e9e53d8160e36908c70a5b9bb5116de6150f3383",
  "generatedAt": "2026-12-11",
  "portalEntry": "index.html",
  "summary": {
    "diagramsCount": 5,
    "diagnosticsCount": 5,
    "verifiedCitations": 192,
    "analyzedFiles": 311,
    "errors": 0,
    "cycles": 0
  },
  "diagrams": [
    {
      "id": "architecture",
      "type": "architecture",
      "title": "Architecture du monorepo Fibonacci",
      "description": "Vue d'ensemble interactive des modules FibCPU (23 paquets), FibPolyglotte (549 tests contrat), FibGPU (Colab durci 3941b4e), Web Cockpit Black Dark Blueprint (20 paquets Go, 42 REST + 2 SSE, os.Root), Atlas et tests/ (28 tests, 0 CU), avec liens de drilldown vers les 9 autres artefacts.",
      "file": "artifacts/fibonacci-architecture.html",
      "citations": 23,
      "highlights": [
        "10 composants et 3 frontières de confiance (0 CU, 127.0.0.1, WSL2)",
        "Web Cockpit Black Dark Blueprint (7/12 vues, 102 Vitest + 11 E2E)",
        "Liens de drilldown intégrés vers les 9 autres artefacts"
      ]
    },
    {
      "id": "tree",
      "type": "tree",
      "title": "Carte de navigation du monorepo Fibonacci",
      "description": "Arborescence interactive de 40 nœuds couvrant le dépôt post-assainissement : AGENTS.md, cockpit/README.md, 18 paquets internes Cockpit (20 Go), 7/12 vues Web (7 @layer), architecture/atlas/, scripts d'harmonisation et registres ADR.",
      "file": "artifacts/fibonacci-repo-tree.html",
      "citations": 82,
      "highlights": [
        "40 nœuds cartographiés sur 82 références vérifiées",
        "Cockpit (20 paquets Go, 19 suites Vitest, 4 specs E2E) et Atlas hors ligne",
        "Scripts SAD/Atlas (PDF, harmonisation, vérification) et registres ADR"
      ]
    },
    {
      "id": "sequence",
      "type": "sequence",
      "title": "Protocole Commit-then-Challenge FibGPU",
      "description": "Séquence d'échange JSONL v2 (<= 2 Kio par trame) entre Cockpit API, FibGPU CLI, workers natifs C/CUDA, oracles indépendants et barrière 0 CU / Google Colab opt-in (classifyExitZeroStderrAuth, wslpath -u --config, SSE colab.sessions).",
      "file": "artifacts/fibgpu-protocol-sequence.html",
      "citations": 18,
      "highlights": [
        "Échange COMMIT -> CHALLENGE (8 premiers) -> PROOF",
        "Colab durci : classifyExitZeroStderrAuth, wslpath -u et SSE colab.sessions",
        "Parité SHA-256 FibCPU, export FIBC atomique et garde 0 CU par défaut"
      ]
    },
    {
      "id": "lifecycle",
      "type": "lifecycle",
      "title": "Cycle de vie d'un job Web Cockpit",
      "description": "Machine à 11 états d'un job Web Cockpit : pré-vol, ordonnanceur à 5 verrous ordonnés (locks.updated), PersistingEventSink, diffusion SSE (colab.sessions), JSONLStore .bak, GET /api/v1/benchmarks, 16 ErrorActionID et stop-all 409.",
      "file": "artifacts/cockpit-job-lifecycle.html",
      "citations": 33,
      "highlights": [
        "11 états : pré-vol, 5 verrous ordonnés, PersistingEventSink et SSE",
        "Persistance JSONLStore .bak, GET /api/v1/benchmarks et 16 ErrorActionID",
        "Annulation propre, reprise après crash et garde stop-all 409"
      ]
    },
    {
      "id": "dataflow",
      "type": "dataflow",
      "title": "Flux de données FIBC v1, sci O(1) et parité (tests/)",
      "description": "Pipeline binaire FIBC v1 en streaming O(1) RAM, notation scientifique O(1) sans float64, vérification boîte noire sur 11 cibles locales (28 tests consolidés, 0 CU) et paliers FIB_TEST_TIER jusqu'à 10B.",
      "file": "artifacts/fibc-parity-dataflow.html",
      "citations": 36,
      "highlights": [
        "En-tête 24 octets LE + limbes uint64 LSW-first",
        "Streaming O(1) RAM (~868 Mo à 10B), 28 tests et garde 0 CU",
        "Parité SHA-256 et oracle modulaire à 8 premiers"
      ]
    }
  ],
  "diagnostics": [
    {
      "id": "root-ts",
      "scope": "Monorepo (TS/JS)",
      "language": "TypeScript",
      "title": "Diagnostic TypeScript / JS — Monorepo",
      "description": "Graphe de dépendances, carte stellaire radiale et vue 3D Three.js des modules TypeScript et JavaScript (cockpit/web, FibPolyglotte/ts, architecture/atlas, architecture/scripts), adossés au diagramme d'architecture (0 erreur, 0 cycle runtime ; 1 avert. type-only hooks ↔ lib).",
      "file": "artifacts/analysis-root-ts.html",
      "analyzedFiles": 77,
      "modules": 14,
      "edges": 22,
      "findings": {
        "total": 66,
        "error": 0,
        "warning": 30,
        "info": 36
      },
      "topLead": "Cycle type-only hooks ↔ lib (avert., 0 cycle runtime) ; ArchitectureView dans cockpit/web/src/views/ArchitectureView.tsx : complexité 100 (777 lignes)"
    },
    {
      "id": "fibcpu-go",
      "scope": "FibCPU/",
      "language": "Go",
      "title": "Diagnostic Go — FibCPU",
      "description": "Analyse statique de la Clean Architecture Go de FibCPU : 21 modules analysés, 48 arêtes verrouillées, 0 erreur et 0 cycle d'import.",
      "file": "artifacts/analysis-fibcpu-go.html",
      "analyzedFiles": 128,
      "modules": 21,
      "edges": 48,
      "findings": {
        "total": 19,
        "error": 0,
        "warning": 2,
        "info": 17
      },
      "topLead": "AppConfig.Validate dans internal/config/config.go : complexité cyclomatique 27 (112 lignes)"
    },
    {
      "id": "cockpit-go",
      "scope": "cockpit/",
      "language": "Go",
      "title": "Diagnostic Go — Web Cockpit",
      "description": "Analyse statique du serveur Go Web Cockpit (API, docsapi os.Root, ordonnanceur, pré-vol, adaptateurs, Colab, persistance JSONL et FileStore) : 19 modules, 69 arêtes, 0 erreur et 0 cycle.",
      "file": "artifacts/analysis-cockpit-go.html",
      "analyzedFiles": 62,
      "modules": 19,
      "edges": 69,
      "findings": {
        "total": 89,
        "error": 0,
        "warning": 24,
        "info": 65
      },
      "topLead": "*Service.Bench dans internal/colab/adapter.go : complexité cyclomatique 54 (213 lignes)"
    },
    {
      "id": "fibgpu-go",
      "scope": "FibGPU/",
      "language": "Go",
      "title": "Diagnostic Go — FibGPU",
      "description": "Analyse statique de l'orchestrateur Go zéro dépendance FibGPU (CLI, protocole JSONL v2, oracles, FIBC et Colab durci) : 7 modules, 9 arêtes, 0 erreur et 0 cycle.",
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
      "id": "tests-go",
      "scope": "tests/",
      "language": "Go",
      "title": "Diagnostic Go — Suite consolidée tests/",
      "description": "Analyse statique du module transversal tests/ (streaming FIBC v1 O(1) RAM et runner boîte noire 0 CU) : 2 modules, 1 arête, 0 erreur et 0 cycle.",
      "file": "artifacts/analysis-tests-go.html",
      "analyzedFiles": 7,
      "modules": 2,
      "edges": 1,
      "findings": {
        "total": 5,
        "error": 0,
        "warning": 1,
        "info": 4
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
