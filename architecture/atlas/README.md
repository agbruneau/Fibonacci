# Atlas d'architecture interactif — Fibonacci

Portail de documentation **100 % hors ligne** regroupant les **5 diagrammes interactifs Archify** (*showcase*) et les **5 diagnostics statiques Code Analysis** du monorepo `agbruneau/Fibonacci` (vue 3D interactive Three.js sur le diagnostic hybride TypeScript `analysis-root-ts.html` ; Atlas 2D et lecteur statique sur les 4 diagnostics Go autonomes).

- **Révision vérifiée** : `ba8c7a0b1c71d39eae53f7899c804af9fe623cb7` (`2026-12-10`)
- **Synthèse vérifiée** : `5` diagrammes · `5` diagnostics · `188` citations vérifiées · `289` fichiers analysés · `0` erreur · `0` cycle d'import
- **Autonomie & sécurité** : zéro CDN externe, zéro police distante, zéro script ou gestionnaire en ligne (conforme à `script-src 'self'; connect-src 'none'`).

## Ouverture du portail

### 1. En mode hors ligne (`file:///`)

Ouvrez directement [`index.html`](index.html) dans votre navigateur. Aucun serveur local n'est requis : les métadonnées sont chargées depuis [`manifest-data.js`](manifest-data.js) et tous les liens relatifs entre artefacts (`drilldown` et `parentHref`) résolvent dans [`artifacts/`](artifacts/).

Paramètres d'URL pris en charge :
- `?doc=<id>` : ouvre directement un diagramme (`architecture`, `tree`, `sequence`, `lifecycle`, `dataflow`) ou un diagnostic (`root-ts`, `fibcpu-go`, `cockpit-go`, `fibgpu-go`, `tests-go`).
- `?theme=dark|light|high-contrast` : force le thème sombre Black Dark Blueprint, clair ou haut contraste AAA (respecte `prefers-color-scheme` par défaut).
- `?embed=1` : masque la barre supérieure `.topbar`, replie le panneau latéral `.sidebar` par défaut (accessible via le bouton flottant **Index Atlas** ou `[`) et élimine le double chrome dans un `<iframe>`.

Synchronisation temps réel (HTTP même origine) : le portail écoute `window.postMessage` sur `{ type: "fibonacci:theme-sync", version: 1, theme, contrast, present? }` (validation stricte même origine via `Origin.from()` + repli `new URL`, rejet de `"null"` et `file://`) et relaie l'état vers `#viewer-frame` sans rechargement.

### 2. Dans Web Cockpit

Lancez Web Cockpit en local (`127.0.0.1:8765`, `0 CU` par défaut) :
- Windows : `.\scripts\cockpit.ps1`
- Linux / WSL2 / macOS : `bash scripts/cockpit.sh`

Ouvrez ensuite la vue **`7 Architecture`** dans le panneau latéral (raccourci clavier **`g a`** ou `g 7`), ou accédez directement à `http://127.0.0.1:8765/architecture-docs/index.html`. La vue embarque le portail via `/architecture-docs/index.html?embed=1&theme=dark` et charge le manifeste via `GET /api/v1/docs/architecture` (protégé par `X-Cockpit-Token`, confiné en lecture seule à `architecture/atlas/` par `os.Root` + rejet des liens symboliques `Lstat`/`os.SameFile`, CSP `connect-src 'none'`).

## Structure et artefacts inclus

```text
architecture/atlas/
├── index.html          # Portail web autonome (Vue d'ensemble + Lecteur iframe)
├── styles.css          # Thèmes Black Dark Blueprint (AA), Clair et High-Contrast AAA sans CDN
├── app.js              # Navigation, filtre instantané, liens ?doc=, sync fibonacci:theme-sync et drilldown
├── manifest.json       # Contrat JSON partagé avec le backend Web Cockpit
├── manifest-data.js    # Miroir JS (window.FIBONACCI_ATLAS_MANIFEST) pour file:/// et CSP connect-src 'none'
└── artifacts/          # 10 artefacts HTML autonomes Archify copiés à l'identique
```

### Diagrammes Archify (`5`)

| ID | Type | Artefact | Citations |
|---|---|---|---:|
| `architecture` | Architecture | [`artifacts/fibonacci-architecture.html`](artifacts/fibonacci-architecture.html) | 21 |
| `tree` | Arborescence | [`artifacts/fibonacci-repo-tree.html`](artifacts/fibonacci-repo-tree.html) | 80 |
| `sequence` | Séquence | [`artifacts/fibgpu-protocol-sequence.html`](artifacts/fibgpu-protocol-sequence.html) | 18 |
| `lifecycle` | Cycle de vie | [`artifacts/cockpit-job-lifecycle.html`](artifacts/cockpit-job-lifecycle.html) | 33 |
| `dataflow` | Flux de données | [`artifacts/fibc-parity-dataflow.html`](artifacts/fibc-parity-dataflow.html) | 36 |

### Diagnostics Code Analysis (`5`)

| ID | Périmètre | Langage | Fichiers | Modules | Arêtes | Constats (err / avert. / info) | Artefact |
|---|---|---|---:|---:|---:|---|---|
| `root-ts` | Monorepo (TS/JS) | TypeScript | 58 | 13 | 19 | 57 (`0` / `26` / `31`) | [`artifacts/analysis-root-ts.html`](artifacts/analysis-root-ts.html) |
| `fibcpu-go` | `FibCPU/` | Go | 128 | 21 | 48 | 19 (`0` / `2` / `17`) | [`artifacts/analysis-fibcpu-go.html`](artifacts/analysis-fibcpu-go.html) |
| `cockpit-go` | `cockpit/` | Go | 59 | 18 | 65 | 81 (`0` / `23` / `58`) | [`artifacts/analysis-cockpit-go.html`](artifacts/analysis-cockpit-go.html) |
| `fibgpu-go` | `FibGPU/` | Go | 37 | 7 | 9 | 12 (`0` / `1` / `11`) | [`artifacts/analysis-fibgpu-go.html`](artifacts/analysis-fibgpu-go.html) |
| `tests-go` | `tests/` | Go | 7 | 2 | 1 | 5 (`0` / `1` / `4`) | [`artifacts/analysis-tests-go.html`](artifacts/analysis-tests-go.html) |

## Régénération via le skill local Archify

Les diagrammes et diagnostics sont régénérés à l'aide du skill local installé dans [`.agents/skills/archify/`](../../.agents/skills/archify/SKILL.md) (accompagné de [`.agents/skills/archify-pr/`](../../.agents/skills/archify-pr/SKILL.md), empreintes vérifiées dans [`skills-lock.json`](../../skills-lock.json)). Les sorties de travail temporaires produites dans `.archify/` sont ignorées par [`.gitignore`](../../.gitignore) et ne font pas partie du portail publié.

Depuis la racine du dépôt :

```bash
# Vérifier l'installation du skill local Archify
node .agents/skills/archify/bin/archify.mjs doctor

# Finaliser un diagramme natif (sortie temporaire dans .archify/)
node .agents/skills/archify/bin/archify.mjs finalize <type> <candidate.json> <output.html> --repo-root . --quality showcase --json

# Préparer un diagnostic Code Analysis (Go ou TypeScript/JS)
node .agents/skills/archify/bin/archify.mjs code-analysis prepare <chemin> --out <dossier-temporaire> --language <go|ts>
```

Pour publier une mise à jour dans le portail :
1. Copiez les artefacts HTML finalisés dans [`artifacts/`](artifacts/) (les liens `drilldown` et `parentHref` doivent pointer uniquement dans `artifacts/`).
2. Mettez à jour [`manifest.json`](manifest.json) et son miroir [`manifest-data.js`](manifest-data.js) (`revision`, `generatedAt`, métriques et listes d'artefacts).
3. Supprimez les dossiers temporaires sous `.archify/` si vous n'en avez plus besoin : `architecture/atlas/` demeure 100 % autonome.

## Documents SAD liés

Retour au dossier principal : [`../README.md`](../README.md) · [`../SAD-architecture-detaillee.md`](../SAD-architecture-detaillee.md) · [`../SAD-architecture-detaillee.pdf`](../SAD-architecture-detaillee.pdf) · [`../presentation.html`](../presentation.html) · [`../analyse-comparative-et-decision.md`](../analyse-comparative-et-decision.md).
