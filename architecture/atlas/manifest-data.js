window.FIBONACCI_ATLAS_MANIFEST = {
  "schemaVersion": 1,
  "title": "Atlas d'architecture — Fibonacci",
  "revision": "ba8c7a0b1c71d39eae53f7899c804af9fe623cb7",
  "generatedAt": "2026-12-10",
  "portalEntry": "index.html",
  "summary": {
    "diagramsCount": 5,
    "diagnosticsCount": 5,
    "verifiedCitations": 188,
    "analyzedFiles": 289,
    "errors": 0,
    "cycles": 0
  },
  "diagrams": [
    {
      "id": "architecture",
      "type": "architecture",
      "title": "Architecture du monorepo Fibonacci",
      "description": "Vue d'ensemble interactive des modules FibCPU, FibPolyglotte, FibGPU, Web Cockpit et tests/, de leurs trois zones de confiance (0 CU local, 127.0.0.1, WSL2 C/CUDA) et des liens de navigation vers les 4 diagrammes détaillés et 5 diagnostics.",
      "file": "artifacts/fibonacci-architecture.html",
      "citations": 21,
      "highlights": [
        "10 composants et 3 frontières de confiance",
        "Liens de drilldown intégrés vers les 9 autres artefacts",
        "Convergence binaire FIBC v1 et garde 0 CU"
      ]
    },
    {
      "id": "tree",
      "type": "tree",
      "title": "Carte de navigation du monorepo Fibonacci",
      "description": "Arborescence interactive de 42 nœuds couvrant les répertoires, points d'entrée CLI et Web, portes qualité locales, invariants mécanisés et registres des 23 ADR.",
      "file": "artifacts/fibonacci-repo-tree.html",
      "citations": 80,
      "highlights": [
        "42 nœuds cartographiés sur 80 références vérifiées",
        "Points d'entrée, portes qualité et registres ADR",
        "Isolation des sous-projets Go, Rust, TS, Python, C et CUDA"
      ]
    },
    {
      "id": "sequence",
      "type": "sequence",
      "title": "Protocole Commit-then-Challenge FibGPU",
      "description": "Séquence d'échange JSONL v2 (<= 2 Kio par trame) entre Cockpit API, FibGPU CLI, workers natifs C/CUDA, oracles indépendants et barrière 0 CU / Google Colab opt-in.",
      "file": "artifacts/fibgpu-protocol-sequence.html",
      "citations": 18,
      "highlights": [
        "Échange COMMIT -> CHALLENGE (8 premiers) -> PROOF",
        "Double opt-in Google Colab et SessionGuard 30 s",
        "Parité SHA-256 FibCPU et export FIBC atomique"
      ]
    },
    {
      "id": "lifecycle",
      "type": "lifecycle",
      "title": "Cycle de vie d'un job Web Cockpit",
      "description": "Machine à 11 états d'un job Web Cockpit : pré-vol, ordonnanceur à 5 verrous ordonnés, diffusion SSE, BudgetGuard Colab, reprise après crash et FileStore confiné par os.Root.",
      "file": "artifacts/cockpit-job-lifecycle.html",
      "citations": 33,
      "highlights": [
        "11 états du pré-vol jusqu'à l'archivage atomique",
        "Ordonnanceur à ordre total (5 verrous) et flux SSE",
        "Annulation propre, reprise après crash et stop-all"
      ]
    },
    {
      "id": "dataflow",
      "type": "dataflow",
      "title": "Flux de données FIBC v1, sci O(1) et parité (tests/)",
      "description": "Pipeline binaire FIBC v1 en streaming O(1) RAM, notation scientifique O(1) sans float64, vérification boîte noire sur 11 cibles locales et paliers FIB_TEST_TIER jusqu'à 10B.",
      "file": "artifacts/fibc-parity-dataflow.html",
      "citations": 36,
      "highlights": [
        "En-tête 24 octets LE + limbes uint64 LSW-first",
        "Streaming O(1) RAM (~868 Mo à 10B) et garde 0 CU",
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
      "description": "Graphe de dépendances, carte stellaire radiale et vue 3D des modules TypeScript et JavaScript (cockpit/web, FibPolyglotte/ts, architecture/scripts), adossés au diagramme d'architecture.",
      "file": "artifacts/analysis-root-ts.html",
      "analyzedFiles": 58,
      "modules": 13,
      "edges": 19,
      "findings": {
        "total": 57,
        "error": 0,
        "warning": 26,
        "info": 31
      },
      "topLead": "StudioView dans cockpit/web/src/views/StudioView.tsx : complexité cyclomatique 66 (626 lignes)"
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
      "description": "Analyse statique du serveur Go Web Cockpit (API, ordonnanceur, pré-vol, adaptateurs, persistance JSONL et FileStore) : 18 modules, 65 arêtes, 0 erreur et 0 cycle.",
      "file": "artifacts/analysis-cockpit-go.html",
      "analyzedFiles": 59,
      "modules": 18,
      "edges": 65,
      "findings": {
        "total": 81,
        "error": 0,
        "warning": 23,
        "info": 58
      },
      "topLead": "*Adapter.Execute dans internal/adapters/fibpoly/adapter.go : complexité cyclomatique 48 (364 lignes)"
    },
    {
      "id": "fibgpu-go",
      "scope": "FibGPU/",
      "language": "Go",
      "title": "Diagnostic Go — FibGPU",
      "description": "Analyse statique de l'orchestrateur Go zéro dépendance FibGPU (CLI, protocole JSONL v2, oracles, FIBC et Colab) : 7 modules, 9 arêtes, 0 erreur et 0 cycle.",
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
