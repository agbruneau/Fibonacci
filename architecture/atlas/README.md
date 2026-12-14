# Atlas d'architecture interactif — Fibonacci

Portail de documentation **100 % hors ligne** regroupant les **5 diagrammes interactifs Archify** (*showcase*) et les **5 diagnostics statiques Code Analysis** du monorepo `agbruneau/Fibonacci` (vue 3D interactive Three.js sur le diagnostic hybride TypeScript `analysis-root-ts.html` ; Atlas 2D et lecteur statique sur les 4 diagnostics Go autonomes).

- **Révision vérifiée** : `e9e53d8160e36908c70a5b9bb5116de6150f3383` (`2026-12-11`)
- **Périmètre de l'instantané** : cet instantané Archify (`e9e53d8`, `2026-12-11`) précède l'ajout de **`FibCPUGPU/`** (et de sa feuille pure `FibCPUGPU/internal/fibc`) ; les 10 artefacts HTML publiés reflètent donc le périmètre `FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `cockpit/` et `tests/` à cette révision. Pour l'architecture à jour incluant l'Approche 4 (`FibCPUGPU/`), consulter [`../approche-4-fibcpugpu.md`](../approche-4-fibcpugpu.md), [`../README.md`](../README.md) et [`../SAD-architecture-detaillee.md`](../SAD-architecture-detaillee.md).
- **Synthèse vérifiée** : `5` diagrammes · `5` diagnostics · `192` citations vérifiées · `311` fichiers analysés · `0` erreur · `0` cycle d'import runtime (1 avertissement `coupling/cycle` `type-only` entre `cockpit/web/src/hooks` et `cockpit/web/src/lib`)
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
└── artifacts/          # 10 artefacts HTML autonomes Archify harmonisés Black Dark Blueprint
```

### Diagrammes Archify (`5`)

| ID | Type | Artefact | Citations |
|---|---|---|---:|
| `architecture` | Architecture | [`artifacts/fibonacci-architecture.html`](artifacts/fibonacci-architecture.html) | 23 |
| `tree` | Arborescence | [`artifacts/fibonacci-repo-tree.html`](artifacts/fibonacci-repo-tree.html) | 82 |
| `sequence` | Séquence | [`artifacts/fibgpu-protocol-sequence.html`](artifacts/fibgpu-protocol-sequence.html) | 18 |
| `lifecycle` | Cycle de vie | [`artifacts/cockpit-job-lifecycle.html`](artifacts/cockpit-job-lifecycle.html) | 33 |
| `dataflow` | Flux de données | [`artifacts/fibc-parity-dataflow.html`](artifacts/fibc-parity-dataflow.html) | 36 |

### Diagnostics Code Analysis (`5`)

| ID | Périmètre | Langage | Fichiers | Modules | Arêtes | Constats (err / avert. / info) | Artefact |
|---|---|---|---:|---:|---:|---|---|
| `root-ts` | Monorepo (TS/JS) | TypeScript | 77 | 14 | 22 | 66 (`0` / `30` / `36`) | [`artifacts/analysis-root-ts.html`](artifacts/analysis-root-ts.html) |
| `fibcpu-go` | `FibCPU/` | Go | 128 | 21 | 48 | 19 (`0` / `2` / `17`) | [`artifacts/analysis-fibcpu-go.html`](artifacts/analysis-fibcpu-go.html) |
| `cockpit-go` | `cockpit/` | Go | 62 | 19 | 69 | 89 (`0` / `24` / `65`) | [`artifacts/analysis-cockpit-go.html`](artifacts/analysis-cockpit-go.html) |
| `fibgpu-go` | `FibGPU/` | Go | 37 | 7 | 9 | 12 (`0` / `1` / `11`) | [`artifacts/analysis-fibgpu-go.html`](artifacts/analysis-fibgpu-go.html) |
| `tests-go` | `tests/` | Go | 7 | 2 | 1 | 5 (`0` / `1` / `4`) | [`artifacts/analysis-tests-go.html`](artifacts/analysis-tests-go.html) |

> Note sur `root-ts` : `0` erreur bloquante et `0` cycle d'import à l'exécution (`coupling/import-cycle`), avec `1` avertissement `coupling/cycle` causé uniquement par un import `type-only` (`cockpit/web/src/lib/hashRouter.ts` -> `hooks/useKeyboardShortcuts.ts`).
>
> Note de périmètre : aucun diagnostic `fibcpugpu-go` n'est encore présent dans les 10 artefacts HTML de la révision `e9e53d8` (`2026-12-11`), qui précède `FibCPUGPU/` et `FibCPUGPU/internal/fibc`. Lors de la prochaine régénération complète Archify, un 6e diagnostic `fibcpugpu-go` pourra être ajouté puis synchronisé dans `manifest.json`, `manifest-data.js` et `index.html`.

## Régénération via Archify CLI et harmonisation

Les diagrammes et diagnostics sont régénérés à l'aide de la CLI externe **Archify** dans un dossier de travail hors dépôt (ou dans un répertoire temporaire supprimé avant livraison afin qu'aucun dossier `.archify/` ne subsiste dans le dépôt), puis harmonisés en **Black Dark Blueprint** et vérifiés par les scripts Node sans dépendance de [`../scripts/`](../scripts/).

Depuis la racine du dépôt :

```bash
# 1. Finaliser un diagramme natif Archify (quality showcase, sortie hors dépôt)
archify finalize <type> <candidate.json> <dossier-temporaire>/<output.html> --repo-root . --quality showcase --json

# 2. Préparer un diagnostic Code Analysis Go autonome (incluant le futur diagnostic fibcpugpu-go)
archify code-analysis prepare <chemin> --out <dossier-temporaire> --language go
archify code-analysis prepare FibCPUGPU --out <dossier-temporaire> --language go

# 3. Préparer le diagnostic hybride TypeScript / JS (avec --ir pour la vue 3D Three.js)
archify code-analysis prepare . --out <dossier-temporaire> --language ts --ir <dossier-temporaire>/fibonacci-architecture.json --config <ts-analysis.config.json>

# 4. Harmoniser les 10 artefacts (Black Dark Blueprint, HC AAA, pont theme-sync) et vérifier leur intégrité
node architecture/scripts/harmonize-atlas-artifacts.mjs --apply
node architecture/scripts/harmonize-atlas-artifacts.mjs --check

# 5. Valider le portail Atlas (0 CDN, MWG, contrastes AA/AAA, theme-sync même origine, file://)
node architecture/scripts/verify-atlas-portal.mjs
```

Pour publier une mise à jour dans le portail :
1. Copiez les 10 artefacts HTML finalisés dans [`artifacts/`](artifacts/) (les liens `drilldown` et `parentHref` doivent pointer uniquement dans `artifacts/`).
2. Mettez à jour `EXPECTED_VENDORED_SCRIPT_HASHES` dans [`../scripts/harmonize-atlas-artifacts.mjs`](../scripts/harmonize-atlas-artifacts.mjs) si les blocs `<script>` générés changent, puis exécutez `--apply` et `--check` (**10/10 PASS**).
3. Synchronisez [`manifest.json`](manifest.json), son miroir 1:1 [`manifest-data.js`](manifest-data.js) et les valeurs de repli de [`index.html`](index.html), puis exécutez [`../scripts/verify-atlas-portal.mjs`](../scripts/verify-atlas-portal.mjs) (**3/3 PASS**).

## Documents SAD liés

Retour au dossier principal : [`../README.md`](../README.md) · [`../SAD-architecture-detaillee.md`](../SAD-architecture-detaillee.md) · [`../SAD-architecture-detaillee.pdf`](../SAD-architecture-detaillee.pdf) · [`../presentation.html`](../presentation.html) · [`../analyse-comparative-et-decision.md`](../analyse-comparative-et-decision.md).
