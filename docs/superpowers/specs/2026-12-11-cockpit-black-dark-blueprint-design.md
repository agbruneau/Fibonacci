# Document de conception — Refonte Web Cockpit « Black Dark Blueprint » (Approche A)

- **Statut** : Proposition d'architecture (en attente d'approbation avant toute modification de code produit)
- **Date** : 2026-12-11
- **Approche retenue** : **Approche A** — Refonte complète Black Dark Blueprint + Modern Web Guidance + Pages sous-jacentes (`architecture/atlas/` + 10 artefacts + `presentation/styles.css` hors `os.Root`) + Contrats & correctifs backend Go P0/P1.
- **Sources vérifiées** : audits exhaustifs `#36` (`cockpit/web/`), `#37` (`architecture/atlas/` & artefacts), `#38` (Modern Web Guidance), `#39` (backend Go & contrats full-stack) et vérification directe du code source et des luminances WCAG.

---

## 1. Intention, objectifs, non-objectifs et anti-objectifs

### 1.1 Intention
Faire passer le **Web Cockpit Fibonacci** (`cockpit/`) et ses **pages Web sous-jacentes** (`architecture/atlas/`, ses 10 artefacts HTML, et `architecture/presentation/styles.css`) d'un prototype fonctionnel hétérogène à un poste d'ingénierie cohérent, accessible (WCAG AA / AAA / 1.4.11), résilient et entièrement hors ligne, habillé du design system **Black Dark Blueprint** et adossé aux primitives Web modernes Baseline sans dépendance externe.

### 1.2 Objectifs
1. **Fiabilité backend & contrats full-stack (P0/P1)** : corriger les bugs vérifiés de concurrence (`LockManager`), d'arrêt gracieux avec SSE actifs, d'application de `DefaultTimeoutSec`, de persistance des logs (`AppendJobLog`), de perte post-rotation (`JSONLStore` `.bak`), de fuite de jeton SPA sur assets absents, et aligner tous les contrats JSON/SSE Go ↔ TS (`GET /api/v1/benchmarks`, `locks.updated`, `CUBalance *float64`, `ErrorActionId` unique, `stop-all 409` en `ErrorEnvelope`, `expert.completed`, `bytes_streamed` en `string`).
2. **Design system « Black Dark Blueprint » cohérent & accessible** : corriger les échecs WCAG AA (`--accent-gpu`, `--accent-rose`) et AAA (`--accent-rose` en `high-contrast`), introduire le 4e accent dédié Colab (`#2DD4BF` / HC `#5EEAD4`), instaurer la grammaire blueprint (grille technique désactivable en HC/`forced-colors`, filets cyan, repères d'angle CSS purs, cartouches monospace), structurer le CSS en `@layer` + `@container` et purger les **204 `style={{...}}` inline**.
3. **Primitives Modern Web Guidance hors ligne** : remplacer les overlays/onglets/tables/formulaires manuels par des primitives natives (`<dialog>`, `<TabList>` APG, tables responsives, `color-scheme`, `forced-colors`, `prefers-reduced-motion: no-preference`, `.sr-only` `clip-path`, `dvh`, `<search>`, `:user-invalid`, `content-visibility`, `startViewTransition`, `replaceChildren`, `AbortSignal.timeout`/`any`, `event.isComposing`) et durcir les en-têtes HTTP/CSP.
4. **Architecture frontend & complétude des 12 vues + 4 graphiques SVG** : scinder `CockpitContext`, sortir `useTelemetryStream` de la racine, ajouter un routage hash avec gestion du focus et de `document.title`, rétablir la persistance du thème au montage (`getConfig()`), raccorder toutes les vues actuellement mortes en production (`BenchmarksView`, `FibCpuExpertView`, `FibGpuLocalView`, `FibPolyExpertView`, `ConformanceView`, sélecteur multi-trames `FibcInspectorView`), virtualiser `LogViewer` sur un `LogRingBuffer` $O(1)$ + batching rAF, découper les monolithes (`FibGpuColabView`, `StudioView`) et corriger les 4 graphiques SVG.
5. **Unification des pages Web sous-jacentes** : éliminer le double chrome et le triple scroll dans `ArchitectureView` ↔ `architecture/atlas/`, synchroniser `dark`/`high-contrast` sans rechargement via query params + `postMessage` même origine, resynchroniser les drilldowns, activer `data-preset="blueprint"` + surcouche compatible `serializeSvg()` sur les 10 artefacts HTML, purger les chemins locaux `C:\Users\agbru\...`, corriger le titre de `analysis-root-ts.html` et la mention 3D.

### 1.3 Non-objectifs
- Aucune modification des algorithmes ou protocoles de calcul dans `FibCPU/`, `FibGPU/`, `FibPolyglotte/` ou `tests/`.
- Aucun mode multi-utilisateur, authentification distante ou exposition réseau hors `127.0.0.1`.
- Aucune édition manuelle du moteur JS vendored **Archify 3.3.5** dans les 10 artefacts HTML pour résorber les 32 constats `legacy-scan` (`#38` §1 : tous écartés car code généré / faux positif `scrollspy/js`).
- Aucun ajout de dépendance npm lourde ni de polyfill externe (pas de Tailwind, Radix, DOMPurify, `temporal-polyfill`, `@microsoft/focusgroup-polyfill`, ni `invokers-polyfill`).
- Aucun ajout de Three.js 3D aux 4 diagnostics Go standalone (`analysis-{cockpit,fibcpu,fibgpu,tests}-go.html`) : ils conservent leur Atlas 2D + lecteur classique (sauf régénération Archify `--ir` décidée séparément).
- **`architecture/presentation.html` reste strictement hors `os.Root`** : seule sa feuille `architecture/presentation/styles.css` est alignée sur les nouveaux tokens Black Dark Blueprint et `[data-theme="high-contrast"]`. Le serveur HTTP du Cockpit ne sert jamais `architecture/presentation.html` ni aucun fichier parent de `architecture/atlas/`.

### 1.4 Anti-objectifs (ce que cette refonte interdit explicitement)
- **Jamais** casser la garantie **0 CU par défaut** (`SEC-CU-01`) ni exécuter un appel Colab pendant la vérification.
- **Jamais** passer `?embed=1` sur un diagramme Archify individuel (mode vignette statique qui détruit `.toolbar`, vues guidées et exports ; utiliser `?present=1`).
- **Jamais** poser `data-theme="high-contrast"` directement sur les 10 artefacts Archify (`serializeSvg()` rejette toute valeur hors `'auto' | 'light' | 'dark'`). Utiliser `data-theme="dark" data-contrast="high"`.
- **Jamais** utiliser `color-mix(in oklch, ...)` avec des neutres (bug Chromium `565837690`) ni le hack destructeur `* { animation-duration: 0.01ms !important }`.
- **Jamais** masquer une cause racine par `@ts-ignore`, `@ts-expect-error`, `eslint-disable`, `nolint`, `nosec` ou commentaire-alibi.

---

## 2. Approches évaluées

| Critère | Approche A (Retenue) — Black Dark Blueprint + MWG + Atlas + Backend Go P0/P1 | Approche B (Écartée) — Approche A + Refactoring structurel Go P2 + exposition `presentation.html` | Approche C (Écartée) — UI & Atlas + minimum vital backend |
| :--- | :--- | :--- | :--- |
| **Frontend Black Dark Blueprint, MWG & 12 vues** | Complet (tokens AA/AAA, `@layer`/`@container`, `<dialog>`, `<TabList>`, scission contexte, raccords vues mortes) | Identique à A | Identique à A |
| **Pages sous-jacentes (`architecture/atlas/` + 10 artefacts + `presentation`)** | Atlas + 10 artefacts harmonisés + `presentation/styles.css` aligné ; **`presentation.html` reste hors `os.Root`** | Identique à A + exposition HTTP de `architecture/presentation.html` via un **second `os.Root` dédié** | Atlas + 10 artefacts harmonisés ; `presentation.html` hors `os.Root` |
| **Backend Go & contrats full-stack** | **Tous les P0/P1** (`LockManager`, shutdown SSE, `DefaultTimeoutSec`, `AppendJobLog`, `JSONLStore` `.bak`, `handleSPA` 404, pré-vol benchmark complet, contrats JSON/SSE) | P0/P1 **+ P2 structurel** (déduplication `JSONLStore`/`SQLiteStore` ~600 LOC, parallélisation `discovery.Refresh`, découpage `colab/adapter.go` + `fibpoly/adapter.go`, unification `exitnorm.go`) | **Minimum vital seul** (`GET /api/v1/benchmarks`, `locks.updated`, `CUBalance *float64`, `AppendJobLog`, `handleSPA` 404) ; reporte `LockManager`, shutdown SSE et pré-vol |
| **Surface de sécurité & risque de régression** | **Optimal** — `os.Root` unique conservé, tous les bugs P0 critiques résolus sans élargir le blast radius | **Élevé** — gros chantier de refactor Go simultané + nouvelle surface HTTP (`second os.Root`) à auditer | **Insuffisant** — laisse en production des bugs de concurrence (`buildReaders--`), blocage shutdown SSE et trous de pré-vol |

### Synthèse des compromis retenus (Approche A)
- **Pourquoi A est retenue** : elle livre en un chantier maîtrisé l'intégralité de l'expérience **Black Dark Blueprint**, des primitives Modern Web Guidance, de l'harmonisation Atlas/10 artefacts et de **tous** les correctifs backend critiques P0/P1, sans ouvrir de nouvelle surface HTTP ni mélanger un refactoring interne massif (`P2`) avec la refonte produit.
- **Pourquoi B est écartée** : ajouter d'emblée le refactoring structurel Go P2 (~600 LOC `store`, `discovery.Refresh`, découpage des monolithes `colab/adapter.go`/`fibpoly/adapter.go`, unification complète d'`exitnorm.go`) et un second `os.Root` dédié à `architecture/presentation.html` allonge fortement le cycle, élargit la surface HTTP/CSP et augmente le risque de régression sur le backend alors que le refactoring P2 peut être mené proprement en chantier autonome (§8.3).
- **Pourquoi C est écartée** : limiter le backend au minimum vital (`GET /api/v1/benchmarks`, `locks.updated`, `CUBalance *float64`, `AppendJobLog`, `handleSPA` 404) laisse en production des défauts P0 vérifiés à fort impact : corruption de `buildReaders` dans `LockManager.Acquire`, arrêt gracieux bloqué sur SSE jusqu'au timeout 7 s/35 s, `DefaultTimeoutSec` ignoré, perte post-rotation `JSONLStore` `.bak`, et failles de pré-vol benchmark/multi-cibles Colab.
- **Compromis assumés par A** : reporter le refactoring structurel Go P2 dans un chantier dédié (§8.3), maintenir `architecture/presentation.html` strictement hors `os.Root` (seul `presentation/styles.css` est aligné), conserver le runtime JS Archify 3.3.5 tel quel dans les artefacts (patch minimal ciblé `<style>` + micro-script + métadonnées), conserver `'unsafe-inline'` exclusivement sur `/architecture-docs/*` (compensé par `connect-src 'none'`), et maintenir deux shims ≤ 20 lignes (fallback `closedby` Safari/WebKit et polyfill `showModal()`/`close()` jsdom 26).

---

## 3. Contraintes et invariants non négociables

Toute modification doit maintenir **100 %** des invariants suivants, vérifiés par `go test -race -tags embed_ui ./...`, `TestCockpitInvariants` (5/5) et la suite E2E :

| Invariant | Exigence impérative | Garde vérifiée |
| :--- | :--- | :--- |
| **`SEC-NET-01`** | Écoute exclusivement IPv4 loopback `net.Listen("tcp4", "127.0.0.1:<port>")`. Rejet pré-`flag.Parse` de `--addr`/`-addr`/`--allow-remote`/`-allow-remote`. `ReadHeaderTimeout: 10s`, `IdleTimeout: 60s`, `WriteTimeout: 0`. | `cmd/cockpit/main.go`, `main_test.go` |
| **`SEC-NET-02`** | Zéro `Access-Control-Allow-Origin`. `X-Content-Type-Options: nosniff`. `X-Frame-Options: DENY` partout **sauf** `GET\|HEAD /architecture-docs/*` (`SAMEORIGIN`). Validation `Host` (`127.0.0.1`/`localhost` + port exact si `boundPort != 80`), `Origin` et `Sec-Fetch-Site` sur `POST`/`PUT`/`DELETE`. Jeton 256 bits `X-Cockpit-Token` temps constant, rejet strict de `?token=` (`403`). Tickets opaques 30 s à usage unique liés aux 4 routes `[ticket]` (`exports`, `profiles`, `jobs/{id}/report`, `history/export`). `--dev` opt-in seulement (`.dev-token` `0600`). | `internal/api/security.go`, `tickets.go`, `docs_test.go` |
| **`SEC-EXEC-01`** | Zéro invocation shell (`cmd /c`, `powershell -Command`, `bash -lc`, `bash -c`, `sh -c`) dans tout Go non-test de `cockpit/`, hors constante compile-time `proc.BuildWSLWrappedArgs`. | `TestNoShellInjection` |
| **`SEC-FS-01` / `SEC-FS-02` (K10)** | Confinement `os.Root` par portée (`.cockpit-data/{exports,profiles,reports,logs,tmp}`, `FibGPU/contracts`, `FibPolyglotte/contracts`, `architecture/atlas`). Validation `^[A-Za-z0-9._-]{1,128}$`. Anti-symlink `Lstat` par segment + TOCTOU `os.SameFile`. Jamais `ParseMultipartForm` (`MultipartReader` + `MaxBytesReader`). Jamais `os.Remove*` sur `.build/revisions` (uniquement `node contracts/bench.ts --nettoyer`). `architecture/presentation.html` **strictement hors `os.Root`**. | `docsapi/store_test.go`, `TestNoDirectRevisionsDeletion` |
| **`SEC-CU-01` (ADR-C04)** | **0 CU strict** par défaut. Double barrière (`config.colab_enabled == true` **ET** `confirmed_cu_optin == true`) en pré-vol ET exécution. `POST /api/v1/colab/stop-all` toujours permis même OFF (`AC-12`, `--yes`). Aucun paquet local n'importe `internal/colab` ni ne passe `colab`/`--target colab`. | `TestZeroCULocalPaths`, `v2-colab-mock.spec.ts` |
| **`SEC-LOG-01`** | `proc.RedactSecrets` appliqué sur tous logs, `StderrTail`, `StderrExcerpt` et `command_preview`, étendu à `ticket=` et refresh tokens Google `1//...`. `decimal_preview` jamais persisté dans `runs.jsonl`/`cockpit.db` (`Q15`). | `internal/proc/`, `internal/store/` |
| **`P1` & `NFR-PORT-01`** | Zéro import vers `FibCPU/internal`, `FibGPU/internal`, `FibPolyglotte/internal`, `tests/internal`. `scripts/cockpit.ps1` pur ASCII 7-bit, LF seul, sans BOM, compatible PowerShell 5.1. Binaire Go 1.26 CGO-free. | `TestNoNeighborInternalImports`, `TestCockpitPS1IsPS51ASCII`, `TestCockpitInvariants` |
| **Offline / Web / Exports** | **0 CDN / 0 requête réseau externe**, **0 nouvelle dépendance npm lourde**, compatibilité **`file://`** de `architecture/atlas/` et des 10 artefacts, CSP `/architecture-docs/*` avec **`connect-src 'none'`**, intégrité des **exports SVG / PNG / Share Card / WebM** (`serializeSvg()`) et de l'**Atlas 3D Three.js** (`analysis-root-ts.html`). | `tokensAndConfig.test.ts`, `smoke-mvp.spec.ts`, `docs_test.go` |

---

## 4. Politique Browser Support & règles Modern Web Guidance

### 4.1 Politique Browser Support (à consigner dans `AGENTS.md`)
- **Baseline Widely Available** : adoption directe **sans fallback ni polyfill**.
- **Baseline Newly Available / Limited** : autorisés **uniquement** avec dégradation gracieuse CSS (`@supports`) ou fallback JS maison **≤ 20 lignes** ; **zéro polyfill CDN**, **zéro nouvelle dépendance npm lourde**.
- **`cockpit/web/tsconfig.json`** : monter `"target": "ES2023"` et `"lib": ["ES2023", "DOM", "DOM.Iterable"]` (Baseline Widely Available, supporté nativement par Vite 6 et TypeScript 5.8), permettant l'usage de `Array.prototype.toSorted()` (`StudioResultsPanel.tsx:30`, seul constat `legacy-scan` dans `cockpit/web/src`).

### 4.2 Règles normatives Modern Web Guidance appliquées

| Domaine | Primitive retenue | Statut Baseline | Contrat d'implémentation & garde-fou |
| :--- | :--- | :--- | :--- |
| **Modales & Tiroirs** | `<dialog>` + `.showModal()` + `closedby="any"` (`ModalDialog`, `JobsDrawer`) ; `inert` sur `<main>` (sidebar mobile Atlas `<= 860px`) | `<dialog>`, `inert` : **Widely** ; `closedby`, `overscroll-behavior` non-scrollable : **Limited** | **Décision d'architecture** : ne pas poser `role="dialog"`, `aria-modal="true"`, `overflow: hidden` sur `html`/`body` ni focus trap JS manuel sur `<dialog>` natif (`.showModal()` expose déjà rôle et modalité). Appliquer `dialog:modal { overscroll-behavior: contain; }` et `dialog::backdrop { overflow: hidden; overscroll-behavior: contain; }`. Fallback obligatoire ≤ 15 L gardé par `if (!("closedBy" in HTMLDialogElement.prototype))` sur paire `pointerdown` + `pointerup` hors `getBoundingClientRect()` (ne ferme jamais lors d'une sélection texte débordante). Restaure le focus à l'élément déclencheur sur `close`. |
| **Onglets (`<TabList>`)** | Composant React `<TabList>` conforme WAI-ARIA APG (~25 L, sans `focusgroup` polyfill) | Standard APG | Roving `tabindex` (`0` sur actif, `-1` sur inactifs), flèches `ArrowLeft`/`ArrowRight`, `Home`/`End`, `aria-controls` + `aria-labelledby` sur `role="tabpanel"`. **Une seule ligne** (`flex-wrap: nowrap; overflow-x: auto;`), jamais de wrapping multi-lignes (corrige `.arch-pills`). |
| **Tables responsives** | `<caption>`, `<th scope="col\|row">`, `.table-wrap`, `@container` | `@container` : **Widely** | Chaque `.data-table` est dans `<div class="table-wrap" tabindex="0" role="region" aria-labelledby="...">` (`overflow-x: auto`), `border-collapse: separate`, en-têtes `position: sticky; top: 0;`. Sur `@container (width < 600px)`, bascule empilée via `data-label` pour les vues cartes/historique. `aria-sort` sur `<th>` (jamais `<button>`) + un seul `role="status"` (jamais `aria-live` sur `<table>`). |
| **Thème & Chrome OS** | `<meta name="color-scheme">`, `color-scheme`, `accent-color`, `scrollbar-color` | `color-scheme` : **Widely** ; `scrollbar-color` : **Newly** ; `accent-color` : **Limited** | `cockpit/web/index.html` : `<meta name="color-scheme" content="dark">`, `<meta name="theme-color" content="#05070B">`, favicon SVG inline `data:image/svg+xml`. `tokens.css` : `color-scheme: dark;` et `accent-color: var(--accent-cpu);`. `atlas/index.html` : `<meta name="color-scheme" content="dark light">` mis à jour par `applyTheme()`. Scrollbars : `scrollbar-color` + `@media (prefers-contrast: more)` + fallback `@supports not (scrollbar-color: auto)` (`::-webkit-scrollbar` + `scrollbar-width: auto` ; jamais `scrollbar-width: thin`, jamais animer `scrollbar-color`). |
| **Windows High Contrast** | `@media (forced-colors: active)` | **Widely** | Désactive la grille blueprint et les dégradés (`background-image: none`), force bordures `1px solid CanvasText` sur `.card`, `.status-badge`, boutons et champs, focus `2px solid Highlight`. |
| **Réduction de mouvement** | `@media (prefers-reduced-motion: no-preference)` | **Widely** | **Supprimer** le hack `* { animation-duration: 0.01ms !important; transition-duration: 0.01ms !important; }` (`tokens.css:91-100`, `atlas/styles.css:1301-1310`). Encapsuler les animations/transitions de déplacement dans `@media (prefers-reduced-motion: no-preference)`. Conserver un bloc `@media (prefers-reduced-motion: reduce)` doux (`scroll-behavior: auto; animation: none;` sur éléments animés + `::view-transition-*`) — préserve aussi l'assertion de `tokensAndConfig.test.ts:75`. |
| **Accessibilité CSS & Viewport** | `.sr-only` `clip-path`, `dvh`/`dvw` | **Widely** | Moderniser `.sr-only` avec `clip-path: inset(50%);` + `:where(:not(:focus-within, :active))` (remplace `clip: rect(0, 0, 0, 0)`). Remplacer `100vh`/`85vh` par `100dvh`/`85dvh` (`.arch-view`, `.modal-panel`, `atlas/styles.css`). |
| **Formulaires & Recherche** | `<search>`, `<fieldset>`/`<legend>`, `:user-invalid`/`:user-valid`, `label:has(:checked)` | **Widely** | Envelopper les barres de filtres (`HistoryView`, `LogViewer`, `atlas/index.html`) dans `<search>`. `<label for>` visible sur chaque filtre. Validation `aria-invalid` + `aria-describedby` sur `blur`/`submit`, nettoyée sur `input` (**jamais** `role="alert"` à chaque frappe dans `StudioView`). `autocorrect="off" autocapitalize="none" spellcheck="false"` sur les champs `N`, `list_spec`, sessions et chemins. |
| **Rendu & Transitions** | `content-visibility: auto`, `document.startViewTransition` | **Newly** | `content-visibility: auto; contain-intrinsic-block-size: auto 1.45lh;` sur blocs/lignes hors écran (**jamais above-the-fold**) + fallback `@supports not (content-visibility: auto) { contain: layout style paint; }`. `startViewTransition` optionnel sur changement de vue SPA, gardé par `if (typeof document.startViewTransition === "function" && !reducedMotion)` avec routage du focus dans `.finished`. |
| **DOM, Fetch & IME** | `replaceChildren()`, `AbortSignal.timeout()`/`any()`, `Error(..., { cause })`, `event.isComposing` | **Widely** | Remplacer `.textContent = ""` + boucles `.appendChild(...)` par `replaceChildren(...nodes)` dans `atlas/app.js` (L305, 375, 396, 438, 504, 555, 668). Ajouter `{ cause }` sur `ApiError` et support `AbortSignal.timeout()`/`any()` dans `cockpit/web/src/api/client.ts`. Ignorer tout événement clavier avec `event.isComposing === true` dans `useKeyboardShortcuts.ts` et `atlas/app.js`. |
| **Sémantique ARIA fine** | `aria-pressed`, `<progress>`, noms uniques | Standard | **Décision d'architecture** (MWG `motion` L208) : **libellés fixes + `aria-pressed` conservé** sur tous les boutons bascules (`"Haut contraste"`, `"Pause logs"`, `"Plein écran"`, bascules Atlas), sans alterner le libellé entre deux états. Remplacer le spinner `aria-live` d'Atlas par `<progress aria-label="Chargement de l'artefact">`. Donner un `aria-label` contextuel unique aux boutons homonymes (`Suivre le job …`, `Annuler le job …`, `Détails et logs du job …`, `Ouvrir … dans le lecteur`, `Copier le chemin de …`). |

### 4.3 Durcissement CSP & en-têtes compagnons (`cockpit/internal/api/security.go`)
- **CSP principale SPA/API (`cspHeaderValue`)** :
  ```text
  default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data: blob:; font-src 'self' data:; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'
  ```
  *(Justification : `img-src ... blob:` autorise les exports/snapshots canvas côté SPA ; zéro `'unsafe-inline'` conservé ; `docs_test.go:21` `wantDefaultCSP` mis à jour en tandem. `require-trusted-types-for 'script'` reste hors périmètre pour ne pas casser Vite HMR en `--dev` et est inutile sur `/architecture-docs/*`.)*
- **CSP documentaire (`/architecture-docs/*`, `docsCSPHeaderValue`)** : **inchangée** (nécessaire pour Archify 3.3.5 + Three.js `#bauify-three` + exports SVG/PNG/WebM, avec `connect-src 'none'`).
- **En-têtes compagnons émis par `securityMiddleware`** (sur toutes les réponses Cockpit) :
  - `Referrer-Policy: no-referrer`
  - `Permissions-Policy: camera=(), geolocation=(), microphone=()`
  - `Cross-Origin-Opener-Policy: same-origin`
  - `Cross-Origin-Resource-Policy: same-origin`
  - `Vary: Sec-Fetch-Dest, Sec-Fetch-Mode, Sec-Fetch-Site`

---

## 5. Design System « Black Dark Blueprint »

### 5.1 Identité et grammaire visuelle (0 CDN, 100 % hors ligne)
- **Base obsidienne préservée** : `--bg-void: #05070B`, `--bg-canvas: #090C12`, `--bg-surface: #111622`, `--bg-elevated: #171E2E`.
- **Calque grille technique blueprint** (appliqué uniquement sur `.cockpit-main` en thème sombre standard) :
  ```css
  --bp-grid-minor: rgba(56, 189, 248, 0.035); /* pas 24px */
  --bp-grid-major: rgba(56, 189, 248, 0.075); /* pas 120px */
  --bp-hairline: rgba(56, 189, 248, 0.24);
  --bp-corner: rgba(56, 189, 248, 0.55);
  ```
  - **Désactivation impérative** : `background-image: none;` et masquage des repères d'angle sous `[data-theme="high-contrast"]` et `@media (forced-colors: active)`.
- **Repères géométriques & indexation technique** :
  - Rayons géométriques resserrés : `--radius-sm: 4px; --radius-md: 6px; --radius-lg: 8px; --radius-xl: 12px;`.
  - Repères d'angle CSS purs (`6px`, classe `.bp-frame`) sur les panneaux clés : carte de pré-vol Studio, panneau de parité, visualiseur Atlas.
  - Cartouches d'indexation monospace discrètes (`.bp-section-tag`, `--text-muted`, `font-variant-numeric: tabular-nums`) : `SEC-01 // DASHBOARD`, `SEC-02 // STUDIO`, `SEC-03 // EXPERTS`, `SEC-04 // BENCHMARKS`, `SEC-05 // CONFORMITÉ`, `SEC-06 // HISTORIQUE`, `SEC-07 // ARCHITECTURE`.
- **Échelles normalisées** :
  - Typographie : `--text-xs: 0.75rem`, `--text-sm: 0.8125rem`, `--text-base: 0.875rem`, `--text-md: 1rem`, `--text-lg: 1.1875rem`, `--text-xl: 1.45rem`.
  - Espacement : `--space-1: 4px`, `--space-2: 8px`, `--space-3: 12px`, `--space-4: 16px`, `--space-5: 20px`, `--space-6: 24px`, `--space-8: 32px`.
  - Z-index : `--z-base: 1`, `--z-sticky: 10`, `--z-topbar: 20`, `--z-banner: 25`, `--z-fullscreen: 40` (les `<dialog>` modaux vivent dans le *top layer* natif, aucun `z-index` requis).

### 5.2 Tokens exacts & ratios de contraste vérifiés (WCAG AA / AAA / 1.4.11)

> **Règle d'usage stricte** : les jetons `--accent-gpu` (`#A855F7`) et `--accent-rose` (`#F43F5E`) sont conservés tels quels pour les **bordures, icônes, tracés SVG et compatibilité `tokensAndConfig.test.ts`**. Tout **texte ou libellé de badge** GPU ou erreur/rose utilise obligatoirement `--accent-gpu-text` et `--accent-rose-text`. Le **4e accent Colab** (`--accent-colab`) utilise une bordure pointillée `1px dashed` pour séparer visuellement tout traitement payant Colab (CU) du GPU local (`0 CU`).

#### Mode sombre « Black Dark Blueprint » (`:root`, cible WCAG AA ≥ 4.5:1 texte, ≥ 3.0:1 non-texte 1.4.11)

| Token | Valeur exacte | Sur `--bg-surface` (`#111622`) | Sur `--bg-elevated` (`#171E2E`) | En badge teinté / surface | En badge teinté / elevated | Statut |
| :--- | :--- | :---: | :---: | :---: | :---: | :---: |
| `--text-primary` | `#F1F5F9` | **16.50:1** | **15.19:1** | — | — | AAA |
| `--text-secondary` | `#A3B1C6` | **8.32:1** | **7.66:1** | — | — | AAA |
| `--text-muted` | `#7D8EA8` | **5.43:1** | **5.00:1** | — | — | AA |
| `--accent-cpu` | `#38BDF8` | **8.44:1** | **7.77:1** | **6.85:1** (`12%`) | **6.23:1** (`12%`) | AA/AAA |
| `--accent-poly` | `#F59E0B` | **8.42:1** | **7.75:1** | **6.96:1** (`12%`) | **6.33:1** (`12%`) | AA/AAA |
| `--accent-gpu` *(stroke/bordure)* | `#A855F7` | — | — | — | — | Graphique |
| `--accent-gpu-text` *(texte/badge)* | `#C084FC` | **6.84:1** | **6.30:1** | **5.96:1** (`13%`) | **5.46:1** (`13%`) | **AA ✓** |
| `--accent-emerald` | `#10B981` | **7.13:1** | **6.56:1** | **5.94:1** (`12%`) | **5.41:1** (`12%`) | AA/AAA |
| `--accent-rose` *(stroke/bordure)* | `#F43F5E` | — | — | — | — | Graphique |
| `--accent-rose-text` *(texte/badge)* | `#FB7185` | **6.72:1** | **6.18:1** | **5.87:1** (`14%`) | **5.39:1** (`14%`) | **AA ✓** |
| `--accent-colab` *(4e accent CU)* | `#2DD4BF` | **9.71:1** | **8.94:1** | **7.75:1** (`12%`) | **7.02:1** (`12%`) | **AAA ✓** |
| `--accent-neutral` | `#94A3B8` | **7.05:1** | **6.49:1** | **5.83:1** (`12%`) | **5.30:1** (`12%`) | AA/AAA |
| `--border-control` *(inputs/boutons)* | `#64748B` | **3.80:1** | **3.50:1** | — | — | **1.4.11 ✓** |
| `--focus-ring` | `#38BDF8` | **8.44:1** | **7.77:1** | — | — | **1.4.11 ✓** |

*(Surfaces soft : `--accent-colab-soft: rgba(45, 212, 191, 0.12);` ; les 6 autres `--accent-*-soft` restent inchangées.)*

#### Mode `[data-theme="high-contrast"]` (cible WCAG AAA ≥ 7.0:1 partout, y compris `--bg-elevated` `#141414` et badges)

| Token | Valeur exacte | Sur `--bg-elevated` (`#141414`) | En badge HC (`#000000`, bordure `1.5px solid`) | Statut |
| :--- | :--- | :---: | :---: | :---: |
| `--text-primary` | `#FFFFFF` | **18.42:1** | — | AAA ✓ |
| `--text-secondary` | `#E2E8F0` | **14.94:1** | — | AAA ✓ |
| `--text-muted` | `#CBD5E1` | **12.41:1** | — | AAA ✓ |
| `--accent-cpu` | `#7DD3FC` | **11.05:1** | **12.60:1** | AAA ✓ |
| `--accent-poly` | `#FCD34D` | **12.78:1** | **14.56:1** | AAA ✓ |
| `--accent-gpu` / `--accent-gpu-text` | `#D8B4FE` / `#E9D5FF` | **10.42:1** / **13.53:1** | **11.88:1** (`#D8B4FE`) | AAA ✓ |
| `--accent-emerald` | `#34D399` | **9.58:1** | **10.92:1** | AAA ✓ |
| `--accent-rose` / `--accent-rose-text` | `#FB7185` / `#FDA4AF` | `6.84:1` *(bordure)* / **9.74:1** *(texte)* | **7.80:1** (`#FB7185` sur `#000`) / **8.00:1** (`#FDA4AF` en badge `14%` sur `#141414`) | **AAA ✓** |
| `--accent-colab` / `-soft` | `#5EEAD4` / `rgba(94, 234, 212, 0.16)` | **12.45:1** | **14.20:1** | **AAA ✓** |
| `--border-subtle` / `--border-strong` | `rgba(255,255,255,0.35)` / `0.65` | **3.21:1** / **8.21:1** | — | **1.4.11 ✓** |

### 5.3 Architecture CSS en couches (`@layer`) & purge des 204 inline styles
Ordre de cascade déclaré dans `cockpit/web/src/styles/index.css` (importé en premier dans `main.tsx`) :
```css
@layer reset, tokens, base, layout, components, views, utilities;
```
Découpage en 6 feuilles dans `cockpit/web/src/styles/` (préservant les chemins `tokens.css` et `layout.css` vérifiés par `tokensAndConfig.test.ts`) :
1. `tokens.css` (`@layer tokens`) : variables Black Dark Blueprint, `[data-theme="high-contrast"]`, `color-scheme: dark`, `.mono-num`, `@media (prefers-reduced-motion: reduce)` doux.
2. `base.css` (`@layer reset, base`) : reset minimal, typographie, liens, focus-visible, `.sr-only` (`clip-path: inset(50%)`), scrollbars (`scrollbar-color` + fallback `@supports not`), `@media (forced-colors: active)`.
3. `layout.css` (`@layer layout`) : grille coquille (`--topbar-h`, `--rail-w`, `--rail-w-collapsed`), bandeau d'alertes secondaire, `.cockpit-main` (`container-type: inline-size; container-name: main;`), calque grille blueprint, rail adaptatif `<= 768px`, grilles `@container main (...)`.
4. `components.css` (`@layer components`) : `.card` (`container-type: inline-size; container-name: card;`), `.bp-frame`, `.status-badge` (avec variante `--colab` pointillée et HC sur `#000000`), boutons, `<dialog>` (`ModalDialog`, `JobsDrawer`), `<TabList>`, `.table-wrap` + `.data-table`, formulaires (`<fieldset>`, `label:has(:checked)`, `:user-invalid`), `LogViewer`, `ActiveJobBar`, `ErrorActionBanner`.
5. `views.css` (`@layer views`) : règles spécifiques aux 7 vues principales (Dashboard, Studio, Experts/Colab, Benchmarks, Conformité/FIBC, Historique, Architecture flex `100dvh`).
6. `utilities.css` (`@layer utilities`) : helpers d'alignement, espacement, troncature et visibilité remplaçant les **204 `style={{...}}` inline** des TSX. **Décision d'architecture** : la porte automatisée interdit **tout prop JSX `style={{...}}`** dans `cockpit/web/src/` (`0` occurrence dans les TSX) ; les coordonnées géométriques des 4 graphiques SVG passent par attributs SVG natifs (`x`/`y`/`width`/`height`/`fill`/`stroke`), et les **2 seules grandeurs dynamiques** du virtualiseur `LogViewer` (`--lv-total-h`, `--lv-offset-y`) sont écrites via `elementRef.current.style.setProperty(...)` et consommées dans `components.css` (100 % compatible CSP `style-src 'self'`).

### 5.4 Plan de migration des tests couplés
1. **`cockpit/web/src/__tests__/tokensAndConfig.test.ts`** :
   - Préserver toutes les déclarations littérales vérifiées (`--bg-void: #05070B;`, `--accent-gpu: #A855F7;`, `--accent-rose: #F43F5E;`, `--accent-rose: #FB7185;`, `--topbar-h: 48px;`, etc.).
   - Étendre la vérification `0 https?://` à **tous** les fichiers `src/styles/*.css` + `index.html`.
   - Ajouter deux tests déterministes :
     - `dark_blueprint_palette_meets_wcag_aa_and_non_text_1411` : vérifie ≥ `4.5:1` pour tous les textes/badges (`--accent-gpu-text`, `--accent-rose-text`, `--accent-colab`, etc.) sur `#111622` ET `#171E2E` (y compris alpha composité), et ≥ `3.0:1` sur `--border-control` et `--focus-ring`.
     - Étendre `high_contrast_palette_meets_wcag_aaa_7_to_1` à `--bg-elevated` (`#141414`), aux badges sur `#000000`, à `--accent-gpu-text`, `--accent-rose-text` et `--accent-colab`.
2. **`cockpit/web/src/__tests__/shellAndModal.test.tsx`, `colabView.test.tsx`, `architectureView.test.tsx` & E2E (`smoke-mvp.spec.ts`, `v2-colab-mock.spec.ts`)** :
   - **Topbar `48px`** : lors de la purge des props JSX `style={{...}}`, remplacer `expect(topbar).toHaveStyle({ height: "48px" })` par la vérification de la classe `.cockpit-topbar` (`tokensAndConfig.test.ts` valide `--topbar-h: 48px;` et Playwright valide `getBoundingClientRect().height === 48`).
   - **Rail `<nav>`** : migrer conjointement en `aria-label="Principale"` (recommandé MWG pour éviter « Navigation principale, navigation ») et mettre à jour `shellAndModal.test.tsx:175` dans le même commit.
   - **`ModalDialog` / `JobsDrawer` → `<dialog>` natif (Décision d'architecture)** : aucun `role="dialog"` ni `aria-modal="true"` redondant sur `<dialog>`. Ajouter un shim déterministe `HTMLDialogElement.prototype.showModal` / `.close` dans `cockpit/web/src/__tests__/setup.ts` (pour jsdom 26 : met/retire `open`, propage `Escape` → `cancel` → `close`, expose le rôle natif `dialog`). Migrer les sélecteurs CSS `[role="dialog"]` et `[aria-modal="true"]` vers `getByRole("dialog")` et `dialog[open]` dans `shellAndModal.test.tsx`, `colabView.test.tsx:125` et `e2e/v2-colab-mock.spec.ts:180,185`.
   - **Boutons bascules `aria-pressed` (Décision d'architecture)** : avec les libellés fixes (`"Haut contraste"`, `"Pause logs"`, `"Plein écran"`) + `aria-pressed`, mettre à jour les assertions affectées dans `e2e/smoke-mvp.spec.ts:94` et `architectureView.test.tsx:271`.
   - **Conteneur `data-testid="colab-topbar-banner"`** : conservé sur le conteneur parent Colab englobant la rangée compacte + la rangée secondaire d'alertes (préserve `colabView.test.tsx:513-536`).
   - **Hydratation `getConfig()`** : activée par `hydrateConfig={true}` dans `App.tsx`, à `false` par défaut dans les tests unitaires isolés montant `<CockpitProvider>` (préserve les comptes exacts de `fetch` dans `architectureView.test.tsx`, `colabView.test.tsx` et `shellAndModal.test.tsx`), complétée par un test unitaire dédié `hydrateConfig={true}` et un test E2E F5.

---

## 6. Architecture Frontend & ergonomie des 12 vues + 4 graphiques SVG

### 6.1 Scission de l'état, télémétrie isolée et persistance du thème
```mermaid
flowchart TD
    Root["App (ErrorBoundary + CockpitProviders)"] --> Nav["NavUiProvider (hash router, theme, getConfig, rail, drawer, a11y)"]
    Root --> Env["EnvProvider (env, refreshEnv, colabEnabled, presets)"]
    Root --> Jobs["JobsProvider (jobs, activeJobId, ActiveJobBar stream)"]
    Root --> Tel["TelemetryProvider (useTelemetryStream: host, gpu, locks, colabSessions)"]
    Nav --> Shell["AppShell + Topbar + SecondaryAlertBar + Rail + JobsDrawer"]
    Tel --> TopLocks["TopbarLockBadges & ColabTopbarBanner"]
    Tel --> Dash["DashboardView (host/gpu charts)"]
    Jobs --> Views["Vues actives (React.lazy par vue)"]
```

- **Scission de `useCockpitState.tsx`** en 4 providers (`NavUiContext`, `EnvContext`, `JobsContext`, `TelemetryContext`) avec hooks spécialisés (`useNavUi`, `useEnv`, `useJobs`, `useTelemetry`). Un wrapper rétrocompatible `useCockpitState()` peut subsister le temps de migrer les tests existants, mais aucun composant de la coquille ne doit s'abonner aux ticks 500 ms `host`/`gpu` (seuls `TopbarLockBadges`, `ColabTopbarBanner` et `DashboardView` consomment leurs tranches dédiées via des contextes séparés `HostGpuTelemetryContext` vs `LocksColabTelemetryContext`).
- **Restauration du thème au montage (Décision d'architecture)** : `CockpitProvider` / `NavUiProvider` accepte `hydrateConfig?: boolean` (**`true` dans `App.tsx`** en production et E2E, **`false` par défaut** dans les tests unitaires isolés). Quand `hydrateConfig === true`, appelle `cockpitApi.getConfig()` une fois au montage (`useEffect` protégé par `AbortController`), applique `cfg.theme` (`data-theme`, `<meta name="color-scheme">`, `<meta name="theme-color">`) et synchronise `EnvProvider.colabEnabled = cfg.colab_enabled`.
- **Routage hash léger** (`lib/hashRouter.ts`, ~60 L, 0 dépendance) :
  - Routes canoniques : `#dashboard`, `#studio`, `#experts/fibcpu`, `#experts/fibgpu-local`, `#experts/fibgpu-colab`, `#experts/fibpoly`, `#benchmarks`, `#conformance/suites`, `#conformance/identities`, `#conformance/sci`, `#conformance/fibc`, `#history`, `#architecture/portal`, `#architecture/diagrams/<id>`, `#architecture/diagnostics/<id>`.
  - Synchronisation `window.addEventListener("hashchange")` ↔ `NavUiContext`, mise à jour `document.title` (`"<Titre de vue> — Fibonacci Cockpit"`), **skip link** en premier enfant de `<body>` (`<a class="skip-link" href="#main-content">Aller au contenu principal</a>`), et focus programmatique sur `<main id="main-content" tabIndex={-1}>` après chaque changement de vue (dans `transition.finished` si `startViewTransition` actif).
- **Bundle** : charger les 7 vues via `React.lazy()` + `<Suspense fallback={<ViewSkeleton />}>` dans `App.tsx`, gardé par un `ErrorBoundary` React autour de `<main>`.

### 6.2 Coquille, Topbar désengorgée, Rail responsive & Pipeline de logs
- **Topbar (`48px` fixe)** + **Bandeau d'alertes secondaire** :
  - **Ligne 1 (Topbar `48px`)** : bouton menu mobile (`<= 768px`), zone Colab compacte (badge `0 CU — Mode local strict` ou `Colab Opt-in · <X.XX> CU` / `Colab Opt-in · —` si `cu_balance === null` + bouton `Stop Colab` avec `aria-label="Arrêter toutes les sessions Colab"`), badges verrous temps réel `GPU Libre|Occupé` et `RAM Libre|Occupé` (alimentés par SSE `locks.updated` avec fallback `env.locks`), bouton `Jobs (N)` (`aria-controls="jobs-drawer"`), bouton bascule à libellé fixe `"Haut contraste"` avec `aria-pressed={theme === "high-contrast"}` (**Décision d'architecture**), bouton aide `?`.
  - **Ligne 2 (Bandeau secondaire conditionnel, hauteur auto, masqué si aucune alerte)** : regroupe sans débordement dès `1024px`/`1280px` les alertes longues : `Solde CU bas (< 5 CU)`, `Sessions : N`, `Orphelin [?] (k)`, `Alerte proxy SSH < 60 min`, `stopNotice`, `stopError` et conflits `409` (`stopConflict`). **Décision d'architecture** : `data-testid="colab-topbar-banner"` enveloppe le bloc Colab 2 étages (rangée compacte + rangée secondaire d'alertes) pour préserver `colabView.test.tsx:513-536` sans sacrifier la hauteur `48px` de la barre principale.
- **Rail latéral** :
  - Chaque bouton `.rail-nav-btn` reçoit une icône SVG inline `aria-hidden="true"` + `aria-label={item.label}` (lisible même quand `railCollapsed === true`), supprimant la violation WCAG 4.1.2/2.4.4 (`"1".."7"`).
  - À `<= 768px`, le rail passe en tiroir modal `<dialog>` (ou panneau coulissant avec `inert` sur `<main>`) déclenché depuis la topbar.
- **`JobsDrawer`** : migré vers `<dialog id="jobs-drawer">` modal natif (`aria-labelledby="jobs-drawer-title"`). Cliquer `Suivre` oriente vers la vue correspondant à `job.extra_kind` puis `job.kind` : `extra_kind === "fibpoly_bench"` → `experts/fibpoly` ; `kind === "bench"` (campagne multi-échelles) → `benchmarks` ; `run` → `studio` (ou `experts/fibgpu-colab` si cible Colab) ; `build` → `dashboard` ; `calibrate` → `experts/fibcpu` ; `differentiel`/`echelle` → `experts/fibpoly` ; `suite`/`identities` → `conformance` ; `verify` → `conformance/fibc`.
- **`ActiveJobBar`** : composant réutilisable branché sur `useJobStream(activeJobId)` pour toutes les vues lançant des jobs (Dashboard builds, Experts, Benchmarks, Conformité) affichant état, `locksHeld`, `queuePosition`, `targetProgress` (`bytes_streamed`, `frames_validated`, `elapsed_ms`), bouton `Annuler` et `LogViewer` dépliable.
- **`LogRingBuffer` $O(1)$ + rAF + `LogViewer` virtualisé** :
  - `LogRingBuffer` (`lib/logRingBuffer.ts`) : tableau circulaire pré-alloué de capacité `10_000` (`head`, `size`, `dropped`, `version`), `push()` en $O(1)$ strict sans `Array.shift()`.
  - `useJobStream.ts` : accumule les `target.log` entrants dans la ref et planifie au plus 1 flush React par frame via `requestAnimationFrame` ; élimine le `eslint-disable` (`useJobStream.ts:311`) ; ferme proprement la connexion dès réception d'un `job.snapshot` terminal (en plus de `job.completed`).
  - `LogViewer.tsx` : fenêtrage virtuel (`rowHeight = 22px`, overscan 20 lignes, `< 80` nœuds DOM pour 10 000 lignes) dès `logs.length > 200` avec écriture CSSOM exclusive des 2 variables `--lv-total-h` et `--lv-offset-y` via `ref.current.style.setProperty(...)` consommées dans `components.css` (`0` prop JSX `style={{...}}`), `content-visibility: auto; contain-intrinsic-block-size: auto 1.45lh;` en deçà, auto-scroll intelligent (*follow tail* suspendu dès scroll utilisateur vers le haut + bouton « Revenir en bas »), barre `<search>` (filtre cible, niveau `all|warn|error`, recherche texte, bouton Copier, bouton `"Pause logs"` + `aria-pressed`), `tabindex="0"`, `overscroll-behavior: contain`, `scrollbar-gutter: stable`.
- **Raccourcis clavier (`useKeyboardShortcuts.ts`)** : ignorer `event.isComposing` ; n'intercepter `Space` que lorsqu'un `LogViewer` est effectivement présent dans le DOM (`hasActiveLogViewer === true`) ; n'appeler `event.preventDefault()` sur `Ctrl+Enter` que si `onSubmitActiveForm` est défini ; ajouter `?` ouvrant `<KeyboardHelpModal>` (`<dialog>`).

### 6.3 Matrice des raccords et correctifs des 12 vues & sous-vues

| Vue / Sous-vue | Correctifs P0/P1 & découpage requis |
| :--- | :--- |
| **1. `DashboardView`** | Ne plus faire `setLoading(true)` si `env !== null` (supprime le flash squelette). Brancher `ActiveJobBar` sur les builds lancés depuis Dashboard + `refreshEnv()` automatique sur `job.completed`. Vérifier la disponibilité de `fibgpu:cuda-ntt` avant les raccourcis `Duel 1B` / `Extrême 10B` (repli ou badge explicite si absent). |
| **2. `StudioView` + `StudioResultsPanel`** | Découper `StudioView` (687 L) en `StudioConfigForm`, `StudioPreflightCard`, `StudioLiveExecution`. Dans `StudioResultsPanel`, réinitialiser `liveSci` et `decimalExpanded` sur changement de `job.id`. Invalider le pré-vol dès modification de `N`/`list_spec`/`mode`/`targets`/`fibgpu`. Compléter `studioPreset` (`precision`, `timeout_sec`, `export_bin`, `export_zstd`, `fibgpu.*`, `override_warnings`). Appeler `refreshJobs()` après `handleSubmit`. Désactiver `--allow-slow-fp64` / `--no-fibcpu` sans cible `fibgpu:*`. Afficher `targetProgress`, `locksHeld`, `queuePosition`. Câbler `build_missing_target` et toutes les `ErrorActionId` (`ErrorActionBanner`). Validation sur `blur`/`submit` (`aria-invalid`, `aria-describedby`), `<fieldset>`/`<legend>`, `label:has(:checked)`. Envelopper la table 9 colonnes dans `.table-wrap`. |
| **3. `ExpertsView`** | Utiliser `<TabList>` APG. Préserver la saisie locale des 4 sous-vues au changement d'onglet (masquage `hidden` ou conservation d'état). |
| **4. `FibCpuExpertView`** | Brancher `useJobStream` + `ActiveJobBar` pour alimenter `lastResult` en temps réel (indicateurs $O(1)$ + liens de téléchargement `pprof` via `cockpitApi.downloadFibCpuProfile()`). Recharger automatiquement `GET /api/v1/fibcpu/calibration` à la fin d'un job `calibrate` réussi. Uniformiser `toViewError()`. |
| **5. `FibGpuLocalView`** | Alimenter `max_roe` et `benchResult` depuis le flux SSE du job et `GET /api/v1/benchmarks`. Valider `benchScales` côté client. Câbler `build_missing_target` et `toViewError()`. |
| **6. `FibGpuColabView`** | Découper le monolithe 1 132 L en 4 composants : `ColabGovernancePanel`, `ColabSessionsPanel`, `ColabRunBenchForm`, `ColabLiveMonitor`. Source de vérité unique via `EnvContext` + `TelemetryContext` (suppression des 4 `useEffect` de synchronisation dupliquée). Afficher `ColabLiveMonitor` (`ActiveJobBar` + `LogViewer`) après fermeture de la modale de confirmation. Désactiver contextuellement `--allow-slow-fp64` (hors `cuda-cufft`), `--high-mem` (accélérateurs incompatibles), `--remote-build` (`cpu-flint`). Recharger `cumulated_cu` dès `job.completed` Colab (`#30` #5) et ajouter l'orphelin inconnu sur `409` (`#30` #4). |
| **7. `FibPolyExpertView`** | Alimenter `diffGroups`, `diffExitCode`, `echelleCells` et `benchResult` depuis l'événement SSE `expert.completed` (`extra_kind`: `differentiel`/`echelle`/`fibpoly_bench`) + `JobRecord.extra_result`, **y compris en échec partiel** (`differentiel.ts` exit 3). Afficher `ActiveJobBar` sur les 4 formulaires. Ajouter la case `override_warnings` pour `warnPySlow`/`warnQuadratic`. Ajouter `<label>`/`aria-label` sur `<select>` format matrice. Valider `matrixN` et `list_spec` côté client. Uniformiser `toViewError()`. |
| **8. `BenchmarksView`** | Charger les campagnes au montage via `GET /api/v1/benchmarks` (`store.ListCampaigns`) et suivre `bench.iteration` + `job.completed` en direct. Supprimer les 2 `eslint-disable`. Ajouter la case `override_warnings` (`K08`/`K11`). Proposer les 3 cibles Colab dans le sélecteur uniquement quand `colabEnabled === true` (0 CU quand OFF) ; dès qu'au moins une cible `fibgpu:colab:*` est cochée, afficher le sélecteur d'accélérateur Colab + options et réutiliser la modale partagée `<ColabConfirmModal>` (extraite de `FibGpuColabView`, `SEC-CU-01`). Uniformiser `toViewError()`. |
| **9. `ConformanceView`** | Utiliser `<TabList>` APG. Onglet `suites` : ajouter `LogViewer`, statut global et validation `>= 1` paquet coché. Onglet `identities` : afficher les résultats structurés depuis `expert.completed` (`extra_kind: "identities"`) / `JobRecord.extra_result` + `LogViewer`. Onglet `sci` (`POST /api/v1/runs`) : consommer `target.completed` + `parity.evaluated` + `LogViewer` (jamais `expert.completed`). Uniformiser `toViewError()`. |
| **10. `FibcInspectorView`** | Remplacer `<h1>` par `<h2>` (suppression du double `<h1>`). Ajouter un **sélecteur de trames dans la page** (`0..frames.length-1` avec `N` et `bitlen`) pour naviguer les 200 trames par page d'`oracle.fibc`. Rendre toute la `.dropzone` activable au clic/clavier (`inputRef.current?.click()`). Suivre `verifyFibc` via `ActiveJobBar` + `expert.completed`. Ajouter boutons Copier (SHA-256, limbs) avec annonce `aria-live`. |
| **11. `HistoryView`** | Envelopper les filtres dans `<search>` avec `<label>` visibles ; ne plus déclencher de requête HTTP à chaque caractère tapé (uniquement sur submit ou debounce 300 ms + reset `cursorHistory`). Transmettre `fromDate`/`toDate` via `cockpitApi.exportHistory()`. Ajouter colonne `created_at`. Compléter les listes `kind` (9), `target` (15), `status` (11). Remplacer le `JSON.stringify` brut de `Détails & logs` par un panneau structuré (résultats, `LogViewer` sur `job.logs`, téléchargement via `cockpitApi.downloadJobReport()`, focus/scroll automatique). Injecter le preset `100M` sur le bouton état vide « Lancer un duel 100M ». Envelopper dans `.table-wrap`. |
| **12. `ArchitectureView`** | Spécifiée intégralement en §7. |

### 6.4 Correctifs des 4 graphiques SVG
1. **`LogLogChart.tsx`** : appliquer `accentColorForTarget()` aux carrés `■` de la légende (P0 visuel) ; ajouter axes gradués X/Y, grille blueprint fine et tooltips accessibles (`<title>` + focus clavier) ; ancrer `"Croisement CPU↔GPU (1B)"` avec `textAnchor="end"` s'il approche le bord droit ; différencier les séries d'une même famille par `strokeDasharray` + marqueurs distincts (cercle, carré, triangle, losange).
2. **`MaxRoeGauge.tsx`** : rendre la barre et les graduations `0.00 / 0.15 / 0.30 / 0.40` dans le même repère exact (`0% / 37.5% / 75% / 100%`) sans décalage `space-between` ni letterboxing SVG.
3. **`GpuSparkline.tsx`** : supprimer le letterboxing (`preserveAspectRatio="none"` sur la polyline ou `viewBox` synchronisé via `ResizeObserver`) et dessiner un `<circle>` visible lorsqu'il n'y a qu'**1 seul** échantillon.
4. **`BoxBarChart.tsx`** : ajouter axe X gradué + grille verticale blueprint, largeur de libellé ≥ `192px` (pour `fibgpu:colab:cuda-cufft`) avec `<title>`, colorer chaque boîte selon la famille de cible (`--accent-cpu`, `--accent-poly`, `--accent-gpu-text`, `--accent-colab`), coder gains (`--accent-emerald` + `▼`) et régressions (`--accent-rose-text` + `▲`) dans le tableau A/B, envelopper les tables dans `.table-wrap`.

---

## 7. Pages Web sous-jacentes (`architecture/atlas/`, 10 artefacts HTML, `architecture/presentation/styles.css`)

### 7.1 Suppression du double chrome & intégration `ArchitectureView.tsx`
- **Cadre `ArchitectureView.tsx`** :
  - Remplacer `min-height: 620px` rigide sur `.arch-viewer-shell`/`.arch-iframe` par un layout flex `height: calc(100dvh - var(--topbar-h) - var(--arch-chrome-h)); min-height: 0;` supprimant la double scrollbar sur viewports `768p–900p`.
  - Compacter l'en-tête `.arch-header` + `.arch-controls` + `.arch-meta-strip` sous ~`110px` de hauteur.
  - Ajouter `allowFullScreen` et `allow="fullscreen; clipboard-write"` sur `.arch-iframe` (débloque le plein écran natif et les boutons « Copier le chemin » SAD).
  - Arbitrer `Escape` : fermer `fullscreen` en priorité sans fermer `JobsDrawer` (et inversement) grâce à `event.stopPropagation()` / pile d'overlays dans `NavUiContext`.
- **Mode `?embed=1` dans `architecture/atlas/` (`styles.css` + `app.js`)** :
  - Sous `[data-embed="true"]`, masquer `.topbar` (supprime logo dupliqué, bouton « Clair », double « Plein écran » et double « Nouvel onglet ») et replier `.sidebar` par défaut (toggle discret flottant si l'utilisateur veut ouvrir l'index Atlas), récupérant les `484 px` latéraux.
  - Dans `ArchitectureView.tsx` modes `diagrams` et `diagnostics`, charger directement l'artefact cible (1 seul `<iframe>`, jamais 2 iframes imbriquées) avec `?theme=dark&contrast=<normal|high>&present=1` pour les 5 diagrammes + `analysis-root-ts.html` et `?theme=dark&contrast=<normal|high>` pour les 4 diagnostics Go standalone. **Ne jamais** passer `?embed=1` aux artefacts Archify individuels.

### 7.2 Protocole exact de synchronisation thème/contraste & drilldown
1. **Paramètres d'URL initiaux** :
   - Portail Atlas :
     - Mode sombre : `/architecture-docs/index.html?embed=1&theme=dark` *(préserve exactement `architectureView.test.tsx:203-205`)*
     - Mode haut contraste : `/architecture-docs/index.html?embed=1&theme=high-contrast`
   - Artefacts Archify :
     - Mode sombre : `/architecture-docs/artifacts/<fichier>.html?theme=dark&contrast=normal&present=1` *(ou sans `&present=1` sur les 4 Go standalone)*
     - Mode haut contraste : `/architecture-docs/artifacts/<fichier>.html?theme=dark&contrast=high&present=1`
2. **Synchronisation temps réel `postMessage` (zéro rechargement d'iframe)** :
   - Schéma JSON exact (**Décision d'architecture** : inclut `present?: boolean` pour préserver le mode plein cadre après drilldown SVG) :
     ```json
     {
       "type": "fibonacci:theme-sync",
       "version": 1,
       "theme": "dark",
       "contrast": "normal",
       "present": true
     }
     ```
     *(En haut contraste : `"theme": "high-contrast", "contrast": "high"` ; `present` omis ou `false` sur le portail Atlas et les 4 Go standalone, `true` sur les 5 diagrammes + `analysis-root-ts.html` en iframe directe.)*
   - **Émission (`ArchitectureView.tsx`)** : `iframeRef.current?.contentWindow?.postMessage(msg, window.location.origin)` (jamais `"*"`) au `onLoad` de l'iframe (y compris après un drilldown interne) ET sur chaque changement de `NavUiContext.theme`.
   - **Réception (`atlas/app.js` et micro-script des 10 artefacts)** : validation stricte d'origine via helper `isSameOrigin(origin)` :
     ```js
     function isSameOrigin(origin) {
       if (!origin || origin === "null" || window.location.protocol === "file:") return false;
       if (typeof Origin !== "undefined" && typeof Origin.from === "function") {
         try { return Origin.from(origin).isSameOrigin(Origin.from(window.location.origin)); } catch { return false; }
       }
       try { return new URL(origin).origin === new URL(window.location.origin).origin; } catch { return false; }
     }
     ```
   - Application côté Atlas : `applyTheme(msg.theme)` met à jour `document.documentElement.dataset.theme`, `<meta name="color-scheme">` et relaie `fibonacci:theme-sync` à son `#viewer-frame` s'il est monté.
   - Application côté 10 artefacts : laisse `data-theme="dark"` intact, pose `document.documentElement.dataset.contrast = msg.contrast === "high" ? "high" : "normal"`, et sur les 6 artefacts Archify avec mode présentation applique `if (msg.present) document.documentElement.dataset.present = "true"`.
   - Compatibilité `file://` : hors HTTP, `postMessage` est ignoré sans erreur ; les paramètres URL et `localStorage` autonomes restent 100 % fonctionnels.
3. **Resynchronisation des drilldowns (`ArchitectureView.tsx`)** :
   - Dans `onLoad` de `.arch-iframe`, lire `iframeRef.current.contentWindow.location.pathname` dans un `try/catch`.
   - Si le chemin correspond à un autre document du `manifest` (`diagrams` ou `diagnostics`), mettre à jour `mode`, `selectedDiagramId`/`selectedDiagnosticId`, `.arch-meta-strip`, `iframeTitle`, `openInNewTabUrl` et le hash `#architecture/...` tout en mémorisant le chemin dans `syncedIframePathRef` pour ne pas réinitialiser `src`, puis renvoyer `fibonacci:theme-sync` (avec `present: true` pour les diagrammes).

### 7.3 Harmonisation Black Dark Blueprint des 10 artefacts, du Portail et de `presentation/styles.css`
- **5 diagrammes Archify + `analysis-root-ts.html` (Décision d'architecture — zéro édition du JS Archify 3.3.5)** :
  - Activer le preset natif Archify `data-preset="blueprint"` sur `<html>` et `<svg>`.
  - Injecter un bloc `<style id="fibonacci-blueprint-tokens">` minimal utilisant exclusivement les **vrais jetons CSS Archify 3.3.5** sur des sélecteurs reconnus par `serializeSvg()` (`[data-preset="blueprint"][data-theme="dark"]`, `[data-theme="dark"][data-contrast="high"]`) :
    - **Blueprint Dark** (`[data-preset="blueprint"][data-theme="dark"]`) :
      - Surfaces & grille : `--bg: #05070B; --panel: #111622; --panel-border: rgba(56, 189, 248, 0.24); --grid: #143247; --text: #F1F5F9; --text-dim: #8DA2BD;` (`--text-dim` ≥ `5.6:1` sur `#05070B`, corrigeant l'ancien `2.66:1`).
      - Jetons de traits réels Archify 3.3.5 : `--frontend-stroke: #38BDF8;` (UI / FibCPU), `--backend-stroke: #10B981;` (backend Go), `--database-stroke: #F59E0B;` (FIBC / stockage / FibPoly), `--cloud-stroke: #2DD4BF;` (Colab opt-in), `--security-stroke: #FB7185;` (barrières `SEC-*`), `--messagebus-stroke: #C084FC;` (GPU CUDA / flux SSE), `--external-stroke: #94A3B8;` (hôte / WSL).
    - **High Contrast** (`[data-theme="dark"][data-contrast="high"]`) : force `--bg: #000000; --panel: #0A0A0A; --grid: transparent; --text: #FFFFFF; --text-dim: #E2E8F0;` et les 7 traits AAA (`#7DD3FC`, `#34D399`, `#FCD34D`, `#5EEAD4`, `#FDA4AF`, `#E9D5FF`, `#CBD5E1`).
    - **Portée exacte des exports sans toucher au JS Archify 3.3.5** :
      - Les exports **SVG** héritent automatiquement du thème **Black Dark Blueprint standard** (`[data-preset="blueprint"][data-theme="dark"]`), car `resolveVars()` d'Archify 3.3.5 crée une sonde avec `data-theme` et `data-preset` uniquement (sans `data-contrast`).
      - Les exports **raster (PNG, Share Card et WebM)** lisent `getComputedStyle(document.documentElement)` et héritent automatiquement **à la fois** de Black Dark Blueprint **et** du mode **High Contrast** (`[data-theme="dark"][data-contrast="high"]`).
- **4 diagnostics Go standalone (`analysis-{cockpit,fibcpu,fibgpu,tests}-go.html`) + Atlas 3D `analysis-root-ts.html`** :
  - Bloc `<style id="fibonacci-blueprint-tokens">` surchargeant `:root` (`--bg: #05070B; --panel: #111622; --panel-border: rgba(56, 189, 248, 0.24); --backend-stroke: #38BDF8;`) et `[data-theme="dark"][data-contrast="high"]`.
  - Dans `analysis-root-ts.html`, cibler **directement `.a3d`** (qui redéclare localement les variables 3D et masque `:root`) : `.a3d { --a3d-bg: #05070B; --a3d-panel: #111622; --a3d-warning: #FB7185; }` et `[data-theme="dark"][data-contrast="high"] .a3d { --a3d-bg: #000000; --a3d-panel: #0A0A0A; --a3d-warning: #FDA4AF; }`.
- **Micro-script autonome (≤ 30 L, sans dépendance externe) sur les 10 artefacts** :
  - Lit `?contrast=high` au chargement et écoute `fibonacci:theme-sync` (via `isSameOrigin`).
  - Sur les 6 artefacts avec mode présentation (5 diagrammes + `analysis-root-ts.html`), active automatiquement `document.documentElement.dataset.present = "true"` dès qu'ils sont chargés en iframe directe (`window.self !== window.top && !window.location.search.includes("embed=1")`), garantissant la continuité du mode plein cadre même après clic drilldown SVG.
  - Injecte un bouton/lien discret `← Retour à l'Atlas` (`href="../index.html"`) **uniquement lorsque `window.self === window.top`** (ouvert en nouvel onglet ou sous `file://`).
- **Corrections obligatoires sur les métadonnées & confidentialité** :
  1. **Purge des chemins machine Windows** : dans `#bauify-analysis` (`ui.resume.command`) des 5 diagnostics (`analysis-*-go.html` et `analysis-root-ts.html`), remplacer `C:\Users\agbru\.gemini\...` et `c:\Github\Fibonacci\...` par une commande relative neutre (`archify code-analysis --resume .archify/<scope>`).
  2. **Titre `analysis-root-ts.html`** : corriger `<title>` et `<h1>` en `Diagnostic Code Analysis — TypeScript / Web Cockpit`.
  3. **Mention 3D corrigée** : dans `architecture/atlas/index.html:173`, `architecture/atlas/app.js:276` et `architecture/atlas/README.md:3`, indiquer que la **vue 3D interactive (Three.js)** est disponible sur le diagnostic hybride TypeScript (`analysis-root-ts.html`) et que les 4 diagnostics Go standalone fournissent l'Atlas 2D et l'analyse statique.
- **Portail `architecture/atlas/` (`styles.css`, `index.html`, `app.js`)** :
  - Aligner `atlas/styles.css` sur Black Dark Blueprint (grille blueprint sur `.overview-view`/`.hero-card`, filets cyan, rayons nets, compléter `[data-theme="high-contrast"]` avec `--accent-*-soft`, `--hero-gradient: none`, `.viewer-loading` AAA, ajouter `color-scheme` et `@media (forced-colors: active)`, supprimer le bloc `0.01ms !important`).
  - Moderniser `atlas/index.html` + `atlas/app.js` : `<search>`, `<caption>` + `<th scope="row">`, `<progress>` indéterminé au lieu du spinner `aria-live`, `replaceChildren()`, `event.isComposing`, `inert` sur `<main>` en tiroir mobile `<= 860px`, sync `window` `storage`, debounce 250 ms sur `searchStatus`.
- **`architecture/presentation/styles.css`** :
  - Ajouter les tokens Black Dark Blueprint (`--accent-gpu-text`, `--accent-rose-text`, `--accent-colab`, `--bp-hairline`, `color-scheme: dark`) et la variante `[data-theme="high-contrast"]` AAA. **`architecture/presentation.html` reste non servie et hors `os.Root`.**

---

## 8. Architecture Backend Go & contrats full-stack P0/P1

### 8.1 Correctifs P0 — Concurrence, cycle de vie, persistance & sécurité HTTP

1. **`LockManager.Acquire` (`cockpit/internal/scheduler/locks.go`)** :
   - Supprimer le double décrément de `m.buildReaders` sur rollback en suivant explicitement `heldBuildReader := false` (passé à `true` uniquement après l'incrément réussi de `m.buildReaders++`).
   - Remplacer `rollback()` + `releaseReaderOnErr()` par une unique fonction atomique `releaseLocked(held LockSet, heldBuildReader bool)` appelée sous `m.mu.Lock()`, garantissant que `m.buildReaders` n'est décrémenté qu'au plus une fois.
   - Ajouter un hook non bloquant `SetOnChange(fn func(LockSnapshot))` invoqué hors `m.mu` après toute acquisition ou libération effective (alimente SSE `locks.updated`).

2. **Arrêt gracieux déterministe avec SSE actifs (`cmd/cockpit/main.go`, `internal/api/server.go`, `sse.go`)** :
   - Ajouter `SSEHub.Close()` fermant un canal `stopCh` (protégé par `sync.Once`) sélectionné dans la boucle `StreamJob`.
   - Câbler `httpSrv.BaseContext = func(net.Listener) context.Context { return serverCtx }` dans `Server.HTTPServer(addr, serverCtx)`.
   - Séquence ordonnée sur `SIGINT`/`SIGTERM` :
     1. `cancelServerCtx()` + `srv.Close()` (appelle `sseHub.Close()` + `colabStream.Close()`) + `tel.Close()` → ferme instantanément tous les flux SSE actifs (`< 50 ms`).
     2. `httpSrv.Shutdown(httpShutCtx)` (timeout 5 s) → rejette toute nouvelle requête et draine les appels REST courts.
     3. `sched.Shutdown(schedShutCtx)` (timeout 5 s local / 30 s si job Colab actif) → laisse les jobs en cours terminer et persister proprement.
     4. Fermeture des stores (`st.Close()`, `docs.Close()`, `files.Close()`).
   - **Correctif boucle infinie SSE (`sse.go`)** : dans `StreamJob`, sur branche initiale ET branche `evicted == true`, si `config.IsTerminalJobState(latestSnap.State)`, émettre `job.snapshot` puis un événement synthétique `job.completed` (`{job_id, state, finished_at, total_cu_delta}`) avant de fermer le flux. Sur `: ping`, quitter immédiatement si `fmt.Fprint` renvoie une erreur.

3. **Application de `cfg.DefaultTimeoutSec` (`internal/scheduler/scheduler.go`, `handlers_*.go`) — Décision d'architecture** :
   - Injecter un fournisseur dynamique `defaultTimeout func() int` (lisant `s.ConfigSnapshot().DefaultTimeoutSec`) dans `Scheduler` afin que toute modification via `PUT /api/v1/config` prenne effet immédiatement sans redémarrage, et accepter `TimeoutSec int` sur `SubmitRun` / `SubmitBenchmark` / `SubmitGenericJob`.
   - Dans `submitInternal`, dériver `ctx, cancel := context.WithTimeout(context.Background(), effectiveTimeout)` selon la formule bornée (`maxCapForKind` = `3600s` local, `7200s` Colab) :
     - Si `req.TimeoutSec > 0` → `clamp(req.TimeoutSec, 1, maxCapForKind)`.
     - Sinon si `cfg.DefaultTimeoutSec > 0 && cfg.DefaultTimeoutSec != 300` (valeur explicitement personnalisée dans `[1, 86400]`) → `clamp(cfg.DefaultTimeoutSec, 1, maxCapForKind)` (respecte les valeurs courtes configurées et permet le test `-race` d'expiration rapide).
     - Sinon (`cfg.DefaultTimeoutSec == 300` défaut non personnalisé ou `<= 0`) → plancher par nature : `300s` (`run`), `600s` (`build`/`suite`/`bench` local), `900s` (Colab), borné à `maxCapForKind`.
   - À l'expiration de `ctx.Err() == context.DeadlineExceeded`, normaliser l'état terminal du job à `timed_out` (`ERR_TIMEOUT`).

4. **`PersistingEventSink` → `store.AppendJobLog` (`cmd/cockpit/main.go`, `internal/api/sse.go`, `internal/store/sqlite.go`)** :
   - Introduire `PersistingEventSink` enveloppant `SSEHub` et implémentant `scheduler.EventSink` :
     - Publie immédiatement vers `SSEHub.Publish(...)` (latence zéro sur le flux temps réel).
     - Sur `eventType == "target.log"`, extrait `target_id`, `stream`, `line`, `level`, applique `proc.RedactSecrets(line)`, et pousse un `store.LogEntry` horodaté RFC3339 UTC dans un tampon borné asynchrone (ou écriture directe) vers `store.AppendJobLog(jobID, entry)`.
   - Dans `SQLiteStore.AppendJobLog`, maintenir un cache mémoire `logBudgets map[string]struct{lines int; bytes int64}` (plafonds `MaxJobLogLinesPerTarget = 4096`, `MaxJobLogBytesPerTarget = 2 MiB`) et grouper les commits pour éviter 2 requêtes + 1 `fsync` par ligne.
   - Typer `logs?: JobLogEntry[]` sur `JobRecord` dans `cockpit/web/src/types/api.ts` (aligné sur `store.LogEntry`).

5. **`JSONLStore` rechargement des archives `.bak` (`internal/store/jsonl.go`)** :
   - Dans `loadRunsLocked()`, énumérer les fichiers correspondant à `runs-*.jsonl.bak` dans le répertoire de données (via `os.Root`), les trier par ordre lexicographique/chronologique croissant, puis rejouer chaque archive **avant** `runs.jsonl`.
   - Garantit la persistance intégrale de l'historique, des records et du cumul `CumulatedCUDelta` après rotation et redémarrage.

6. **`handleSPA` 404 + `Cache-Control` / `ETag` + CSP + `boundPort` atomique (`internal/api/server.go`, `security.go`, `handlers_*.go`)** :
   - Dans `handleSPA` : si `strings.HasPrefix(cleaned, "assets/")` ou `path.Ext(cleaned) != ""` (hors `index.html`) et fichier absent de `s.webFS`, répondre `404 Not Found` (`writeError(w, 404, ErrNotFound, ...)`), **sans jamais renvoyer `index.html` ni `__COCKPIT_TOKEN__`**.
   - Cache & validation :
     - `/assets/*` : `Cache-Control: private, max-age=31536000, immutable` + `ETag` fort (SHA-256 hex tronqué à 16 octets, précalculé par asset) + `304 Not Modified` sur `If-None-Match`.
     - `index.html` et `writeJSON` (`/api/v1/*`) : `Cache-Control: no-store`.
   - `s.boundPort` converti en `atomic.Int32` ; dans `isAllowedHost`, si `port := s.boundPort.Load(); port > 0 && port != 80`, exiger le port explicite correspondant dans `Host`.
   - `handleGetFibcExport` et `handleGetFibCPUProfile` : servir via `http.ServeContent` (`Content-Length` + `Range`).
   - Intercepter les erreurs `405 Method Not Allowed` sur `/api/v1/*` pour renvoyer un `ErrorEnvelope` JSON (`code: "ERR_USAGE"`) au lieu du `text/plain` brut de `ServeMux`.
   - Étendre `proc.RedactSecrets` aux motifs `ticket=[A-Za-z0-9._-]+` et `1//[A-Za-z0-9._-]+`.

### 8.2 Contrats JSON & SSE normatifs P1 (Go ↔ TypeScript)

#### A. `GET /api/v1/benchmarks` et `GET /api/v1/benchmarks/{jobId}`
- Route nouvelle enregistrée dans `server.go` :
  - `GET /api/v1/benchmarks?limit=50` (défaut `50`, max `200`) → appelle `s.deps.Store.ListCampaigns(limit)`.
  - `GET /api/v1/benchmarks/{jobId}` → renvoie la campagne exacte ou `404 ERR_NOT_FOUND`.
- Ajout de `CreatedAt string json:"created_at,omitempty"` sur `config.BenchmarkCampaignResult` (alimenté à la création de la campagne).
- Schéma JSON exact (`200 OK`) de `GET /api/v1/benchmarks` :
  ```json
  {
    "campaigns": [
      {
        "job_id": "0195a0b1-...",
        "created_at": "2026-12-11T12:00:00Z",
        "git_commit": "3941b4e",
        "git_dirty": false,
        "warmup": 1,
        "runs": 3,
        "scales": [
          {
            "n": "10000000",
            "entries": [
              {
                "target_id": "fibcpu:fast",
                "binary_stale": false,
                "compute_ms_includes_io": false,
                "compute_ms": { "min": 12.1, "median": 12.4, "p95": 13.0, "max": 13.1 },
                "wall_ms": { "min": 14.2, "median": 14.6, "p95": 15.1, "max": 15.2 },
                "peak_ram_bytes": "67108864",
                "peak_vram_mib": null,
                "cu_delta": 0
              }
            ]
          }
        ]
      }
    ],
    "total": 1
  }
  ```

#### B. Événement SSE `locks.updated` (sur `GET /api/v1/telemetry/stream`)
- Émis immédiatement à la connexion de **chaque** abonné (y compris le 2e+ abonné, qui reçoit aussi le dernier snapshot `telemetry.host` / `telemetry.gpu`) ET à chaque changement d'état dans `LockManager`.
- Schéma JSON exact (identique à `LockSnapshot` dans `types/api.ts`) :
  ```json
  {
    "build_held": false,
    "gpu_colab_held": false,
    "heavy_ram_held": false,
    "gpu_local_held": true,
    "cpu_used": 1,
    "cpu_capacity": 4
  }
  ```
- **Compléments `telemetry` (Décision d'architecture)** :
  - Dissocier `IsBenchmarkActive() bool` de `IsHeavyRAMHeld() bool` sur `telemetry.ActivityState` (maintenu par compteur atomique dédié dans `Scheduler`) :
    - `IsBenchmarkActive()` couvre tous les jobs sensibles à la gigue `P6` : `bench`, `fibpoly_bench`, `calibrate`, `echelle`. Quand actif : polling hôte ralenti à `IdleInterval` (`2 s`), `nvidia-smi` et probe WSL suspendus.
    - Sur un run CUDA interactif `N >= 1B` (`IsHeavyRAMHeld() == true && !IsBenchmarkActive()`), `telemetry.gpu` reste **actif à la cadence `IdleInterval` (`2 s`)** afin d'alimenter `GpuSparkline` sans surcharge `500 ms`.
    - Migrer `TestTelemetryThrottlesDuringHeavyRamMu` → `TestTelemetryThrottlesDuringBenchmark` et ajouter un test vérifiant le maintien de `telemetry.gpu` (à `IdleInterval`) pendant un run `heavyRamMu` non-benchmark.
  - Toujours sérialiser `wsl_mem_avail_bytes` en chaîne décimale ASCII (`"0"` si indisponible, retrait de `omitempty` dans `telemetry.go:29`) pour correspondre strictement à `sse.ts:72`.

#### C. `colab.sessions` — `CUBalance *float64` & cadence 60 s réelle
- Go (`internal/api/colab_stream.go`) :
  ```go
  type ColabSessionsEvent struct {
      CUBalance     *float64             `json:"cu_balance"`
      CURatePerHour *float64             `json:"cu_rate_per_hour,omitempty"`
      Sessions      []colab.ColabSession `json:"sessions"`
      ProxyWarnings []colab.ColabSession `json:"proxy_warnings,omitempty"`
  }
  ```
- JSON avant le premier `Usage` réussi :
  ```json
  {
    "cu_balance": null,
    "sessions": [],
    "proxy_warnings": []
  }
  ```
- TS (`web/src/types/sse.ts`) : `cu_balance: number | null;`. `ColabTopbarBanner` n'affiche `Solde CU bas (< 5 CU)` que si `cu_balance !== null && cu_balance < 5`.
- **Correctifs `colabTelemetryHub` & `session.go`** :
  - Lancer `Status` et `Usage` en parallèle (2 goroutines, timeout dédié `12s` chacune) pour ne plus affamer `Usage` sur démarrage WSL à froid (`#30` #2).
  - Enregistrer `h.lastPoll = time.Now()` **avant** de lancer les appels CLI (corrige la dérive 120 s → 60 s).
  - Dans `colab/session.go:SyncFromStatus`, rétro-dater `ts.firstSeen = now.Add(-time.Duration(s.AgeSec) * time.Second)` pour ne pas effacer l'alerte proxy SSH `>= 50 min` sur les sessions démarrées avant le lancement du Cockpit.

#### D. Vocabulaire unique `ErrorActionId` partagé Go ↔ TS + enrichissement `TargetExecutionResult`
- Définir `type ErrorActionID string` et les **16 constantes canoniques** dans `cockpit/internal/config/types.go` (reprises à l'identique dans `cockpit/web/src/types/api.ts` et `ErrorActionBanner.tsx`) :
  - `apply_max_supported_n`, `switch_cuda_ntt`, `enable_allow_slow_fp64`, `build_missing_target` *(remplace les anciens alias divergents `build_target` et `build_fibcpu`)*, `enable_no_fibcpu`, `confirm_override_warnings`, `open_colab_optin`, `open_colab_doctor`, `colab_stop_all`, `confirm_budget_override`, `reduce_n`, `increase_timeout`, `adjust_threads`, `adjust_memory_limit`, `use_colab_gpu` *(**Décision d'architecture** — émis par `preflight.go:305,322`, redirige vers `Experts → FibGPU Colab` sans activer Colab automatiquement, `0 CU`)*, `use_larger_colab_gpu`.
- Ajouter sur `config.TargetExecutionResult` (Go) et `TargetExecutionResult` (TS) :
  ```go
  SuggestedActions []ErrorActionID `json:"suggested_actions,omitempty"`
  StderrExcerpt    string          `json:"stderr_excerpt,omitempty"` // <= 1024 octets, passé par proc.RedactSecrets
  ```
- Aligner tous les émetteurs (`preflight`, `internal/adapters/exitnorm.go`, `fibpoly`, `colab`) sur ces 16 constantes `config.ErrorActionID` (l'unification structurelle complète d'`exitnorm.go` étant reportée au chantier P2 §8.3).

#### E. `POST /api/v1/colab/stop-all` `409 Conflict` en `ErrorEnvelope`
- Préserver les **22 `ErrorCode`** canoniques vérifiés par `config_test.go:461` (`len(AllErrorCodes()) == 22`).
- Encapsuler la réponse `409 Conflict` dans `ErrorEnvelope` avec `code: "ERR_LOCK_BUSY"` et `details` typé :
  ```json
  {
    "error": {
      "code": "ERR_LOCK_BUSY",
      "message": "Arrêt Colab partiel : 1 session restante non arrêtée.",
      "details": {
        "stopped": ["sess-a"],
        "remaining": ["orphan-1"]
      },
      "suggested_actions": ["colab_stop_all", "open_colab_doctor"]
    }
  }
  ```
- Côté frontend (`ColabTopbarBanner.tsx`), `extractStopAllConflict` lit directement `err.details` (suppression du fallback `JSON.parse(err.message)`). Mettre à jour les tests unitaires `colab_api_test.go` / `v2-colab-mock.spec.ts` vérifiant le corps `409`.

#### F. Événement SSE `expert.completed` + `JobRecord.extra_kind` / `extra_result` + suppression doublons `poly:*`
- Supprimer les émissions `target.completed` en double dans `internal/adapters/fibpoly/adapter.go` (seul `scheduler.SubmitRun` émet `target.completed`).
- **Décision d'architecture** — Pour les 5 jobs experts hétérogènes (`fibpoly/bench`, `fibpoly/differentiel`, `fibpoly/echelle`, `identities/check`, `fibc/verify`) :
  - Conserver `JobRecord.Kind` inchangé pour rétrocompatibilité, mais ajouter sur `config.JobRecord` (Go) et `JobRecord` (TS) :
    ```go
    ExtraKind   string          `json:"extra_kind,omitempty"`   // "fibpoly_bench" | "differentiel" | "echelle" | "identities" | "fibc_verify"
    ExtraResult json.RawMessage `json:"extra_result,omitempty"` // DTO structuré spécifique à ExtraKind
    ```
  - Ne plus publier sur `"target.completed"`. Publier sur `"expert.completed"` et appeler `h.SetExtraResult(extraKind, payload)` **même lorsque `runErr != nil`** dès qu'un résultat partiel structuré est disponible (indispensable pour `differentiel.ts` exit 3 dont les groupes symétriques et la bannière exit 3 n'existent qu'en échec) :
    ```json
    {
      "job_id": "0195a0b1-...",
      "kind": "differentiel",
      "status": "failed",
      "payload": { "...": "DTO exact selon kind (tableau ci-dessous)" }
    }
    ```
  - **Union discriminée exacte (`kind` = `extra_kind`)** pour `payload` et `extra_result` :
    1. `"fibpoly_bench"` : `fibpoly.BenchResult` (`exit_code`, `status`, `error_code?`, `error_message?`, `command_preview`, `wall_ms`, `stderr_tail?`, `report: BenchReport` avec `mode`, `wall_only`, `effective_runs`, `targets`, `ref?`, `ref_sha7?`, `standard_rows?`, `ab_targets?`).
    2. `"differentiel"` : `fibpoly.DifferentielResult` (`exit_code`, `status`, `error_code?`, `error_message?`, `command_preview`, `wall_ms`, `stderr_tail?`, `report: DifferentielReport` avec `witness_passed`, `targets`, `source`, `revision?`, `revision_sha7?`, `gaps: DifferentielGap[]` contenant `groups: DifferentielGroup[]` symétriques, `dimensions`, `total_entries`, `total_gaps`).
    3. `"echelle"` : `fibpoly.EchelleResult` (`exit_code`, `status`, `error_code?`, `error_message?`, `command_preview`, `wall_ms`, `stderr_tail?`, `report: EchelleReport` avec `cells: EchelleCell[]` incluant `n`, `scale_label`, `target`, `ok`, `status`, `calc_ms`, `wall_ms`, `badges: EchelleBadges`, et `scale_summaries`).
    4. `"identities"` : objet enveloppe `{ "results": IdentityResult[] }` (jamais un tableau JSON nu), chaque `IdentityResult` portant `{ identity, n, mode, ok, detail, terms: TermVerification[], wall_ms }`.
    5. `"fibc_verify"` : `fibgpu.VerifyOutput` (`schema_version`, `file`, `n`, `bitlen`, `num_limbs`, `sha256`, `sci`, `verified`, `challenge_primes_count`, `fibcpu_cross_check?`, `parity_ok?`, `verify_ms`, `used_pure_go_zstd?`, `command_preview?`).
  - Ajouter `"locks.updated"` et `"expert.completed"` à `ALL_SSE_EVENT_NAMES` dans `cockpit/web/src/types/sse.ts`.

#### G. `bytes_streamed` en `string` ASCII (Q24) & correctifs pré-vol / adaptateurs P1
- **`target.progress.bytes_streamed`** : sérialiser avec `config.FormatUint64Decimal(bytes)` dans `fibcpu/adapter.go`, `fibgpu/adapter.go`, `fibpoly/adapter.go` (chaîne décimale ASCII conforme à `sse.ts:35`).
- **Pré-vol benchmark complet (`handlers_runs.go`, `scheduler/benchmark.go`, `preflight/preflight.go`, `rules_d2.go`, `estimator.go`) — Décision d'architecture** :
  - Ajouter `OverrideWarnings bool json:"override_warnings,omitempty"` à `BenchmarkRequest` (Go + TS + formulaire `BenchmarksView.tsx`).
  - Exécuter `EvaluateDynamic` sur `POST /api/v1/benchmarks` (binaires manquants, `K14`, RAM WSL, VRAM/FP64 locale, `MaxPolyTermN`, `K08`/`K11` sur le max des `scales`, en respectant `override_warnings`).
  - Sur campagne Colab mixte (`fibgpu:colab:cpu-flint` + `fibgpu:colab:cuda-ntt`), **rejeter en pré-vol `422 ERR_USAGE` à `0 CU`** (*fail-fast*, sans jamais ignorer silencieusement une option demandée) toute option inapplicable à l'une des cibles Colab (`remote_build` avec `cpu-flint`, `threads` avec CUDA, `allow_slow_fp64` hors `cuda-cufft`, `#30` #3).
  - Dans `preflight.go:154`, utiliser `hasLocalFlint` (indépendant de `hasColab`) afin de ne jamais sauter l'estimation RAM locale ni `heavyRamMu` lorsqu'une requête mélange `fibgpu:cpu-flint` local et une cible Colab.
  - Dans `preflight.go:298-316`, sortir la vérification `FP64Ratio > 8` (`ERR_SLOW_FP64`) de `if env.GPU.VRAMFreeMiB > 0`.
  - Dans `preflight/estimator.go`, saturer à `math.MaxUint64` avant conversion `uint64(math.Ceil(...))` (anti-overflow sur `N > 10^18`).
- **Correctifs adaptateurs & DTOs mineurs P1** :
  - Renseigner `res.ExportFileID` dans `internal/colab/adapter.go` lorsque `--export-bin` écrit dans `.cockpit-data/exports/`.
  - Transmettre effectivement `noFibCPU` dans `fibGPUVerifierBridge.VerifyFile` (`cmd/cockpit/main.go:482`) et `ProfileMaxAge` dans `CalibrateRequest` (`main.go:466-476`).
  - Dans `internal/fibcapi/stream.go`, suivre en $O(1)$ la véritable dernière trame du flux (`lastFrame`) pour `LastFramePreview` même au-delà de 200 trames, et supprimer le double calcul des 8 résidus modulaires (`L371-375`).
  - Appeler `VerifyGitCommit` dans `handlePostFibPolyDifferentiel` (et supprimer l'appel dupliqué dans `fibpoly/bench`) ; valider `scales`/`langs` dans `fibpoly/echelle` et rejeter les cibles Colab/inconnues dans `identities/check` avant `202`.
  - Compléter `StorageSummary` TS avec `rotation_warning: boolean` et `categories: Record<string, string>`.

### 8.3 Hors P0/P1 — Vague P2 recommandée (dette structurelle)
Traiter en vague ultérieure ou opportuniste sans bloquer la livraison de l'Approche A : déduplication des ~600 LOC partagés entre `JSONLStore` et `SQLiteStore`, pushdown SQL (`cursor`, `from`/`to`, `LIMIT`, cache `Records()`), parallélisation `discovery.Refresh` + `singleflight` + détection `build/fibgpu.exe`, cache TTL 5 s `CurrentGitHead`, découpage `colab/adapter.go` (1 111 L) / `fibpoly/adapter.go` (1 132 L), unification structurelle complète d'`exitnorm.go`, `go mod tidy` (`modernc.org/sqlite` direct) et injection `-X main.Version`/`-X main.Commit` + `-tags embed_ui` dans `Makefile` et `scripts/cockpit.ps1`.

---

## 9. Stratégie de vérification & critères d'acceptation

Toute implémentation est considérée **terminée** uniquement lorsque **toutes** les preuves réelles ci-dessous sont exécutées et vertes, sous contrainte absolue **0 CU** :

### 9.1 Suite de validation automatisée (0 CU strict)
1. **Backend Go (`cockpit/`)** :
   - `go vet -tags embed_ui ./...` (`exit 0`).
   - `go test -race -tags embed_ui -count=1 ./...` : **100 % PASS**, incluant :
     - `TestCockpitInvariants` (5/5), `TestCockpitPS1IsPS51ASCII`, `TestErrorCodesAndTargetsAndWebStub` (22 codes),
     - Nouveaux tests `-race` : rollback concurrent `LockManager`, arrêt gracieux `< 1 s` avec 2 clients SSE ouverts, expiration `DefaultTimeoutSec` (avec `default_timeout_sec` personnalisé court), persistance `PersistingEventSink` → `GET /api/v1/jobs/{id}` `logs`, rechargement `JSONLStore` depuis `runs-*.jsonl.bak`, `GET /api/v1/benchmarks` & `/{jobId}`, SSE `locks.updated` + `expert.completed` (y compris résultat partiel `differentiel` exit 3 + `extra_kind`/`extra_result`), `TestTelemetryThrottlesDuringBenchmark` + maintien `telemetry.gpu` (à `2 s`) sur run `heavyRamMu` non-benchmark, `CUBalance: null` (pas de `0.0`), `stop-all 409` en `ErrorEnvelope`, `handleSPA 404` sur `/assets/missing.js` (0 fuite `__COCKPIT_TOKEN__`), `Cache-Control`/`ETag`/`304`, CSP + en-têtes compagnons (`docs_test.go`), pré-vol benchmark mixte Colab fail-fast `422` + `override_warnings`.
2. **Frontend TypeScript / Vite (`cockpit/web/`)** :
   - `npx tsc --noEmit` (`exit 0`, cible `ES2023`).
   - `npx vitest run` : **100 % PASS**, incluant `tokensAndConfig.test.ts` étendu (AA/AAA/1.4.11 + 0 `https?://` sur tous les `src/styles/*.css`), `shellAndModal.test.tsx` (`<dialog>` natif via `setup.ts`, rail replié `aria-label`), `architectureView.test.tsx` (sync thème + drilldown + `aria-pressed` libellé fixe), tests `LogRingBuffer` $O(1)$, `<TabList>` APG, persistance `theme` via `hydrateConfig={true}`, raccords `BenchmarksView` (`<ColabConfirmModal>`) et vues expertes, sélecteur multi-trames `FibcInspectorView`.
   - `npm run build` (`exit 0`, vérification de la présence des chunks lazy, de **0 prop JSX `style={{`** dans `cockpit/web/src/` — hors écriture CSSOM `--lv-total-h`/`--lv-offset-y` dans `LogViewer.tsx` — et de **0 `eslint-disable`/`@ts-ignore`**).
3. **Binaire intégré & vérification live 0 CU** :
   - Recompilation de `cockpit/build/cockpit.exe` avec `-tags embed_ui` et vérification live sur port éphémère `127.0.0.1:0` (en-têtes CSP/compagnons, `404` sans jeton sur `/favicon.ico` ou `/assets/missing.js`, `/architecture-docs/*` en `SAMEORIGIN` + `connect-src 'none'`, `architecture/presentation.html` toujours `400`/`403` hors `os.Root`).
4. **Playwright E2E (`cockpit/web/e2e/`) contre le vrai binaire `cockpit.exe`** :
   - `e2e/smoke-mvp.spec.ts` : `zero_external_network`, `0 console.error`, `0 ?token=`, premier rendu `< 1500 ms`.
   - `e2e/v2-colab-mock.spec.ts` : `0 CU` quand OFF, `CUBalance: null` sans flash `Solde CU bas`, `stop-all 409` `ErrorEnvelope` puis `200`.
   - **Nouvelles preuves E2E obligatoires** :
     - Persistance `high-contrast` après rechargement complet (`F5`) + navigation hash `#experts/fibgpu-colab`, Précédent/Suivant navigateur.
     - Responsive `375×812` (tiroir mobile, 0 débordement horizontal) et `768×1024`, topbar `1280×720` avec alertes Colab dans le bandeau secondaire sans clipping.
     - `LogViewer` avec 10 000 lignes SSE : virtualisation active, recherche, auto-scroll, `Space` n'empêche pas le scroll hors `LogViewer`.
     - `ArchitectureView` : 0 double chrome en `?embed=1`, bascule `Haut contraste` sans rechargement d'iframe (vérification `data-contrast="high"` via `postMessage`), drilldown resynchronisant la pilule active et préservant `data-present="true"`, vérification réelle des exports SVG (en Black Dark Blueprint standard), PNG / Share Card / WebM (incluant High Contrast) et du rendu 3D `.a3d` `analysis-root-ts.html` sous CSP `connect-src 'none'`, et ouverture autonome `file://` de `architecture/atlas/index.html` (`0 console.error`).
5. **Captures visuelles obligatoires inspectées** :
   - Dashboard, Studio, FibGPU Colab, Architecture (Portail + 1 diagramme Blueprint + 1 diagnostic) en **Black Dark Blueprint** (`1440×900` et `768×1024`) et en **High Contrast AAA** (`1440×900`).
6. **Contrôle final 0 CU** :
   - `FibGPU/build/fibgpu.exe colab status --json` (`sessions: []`, `0` orphelin) et `cu_balance` rigoureusement inchangé avant/après toute la campagne.

---

## 10. Décisions laissées aux bâtisseurs & décisions à confirmer par l'utilisateur

### 10.1 Décisions laissées aux bâtisseurs (hors contrat externe)
- Nomenclature interne des classes utilitaires dans `utilities.css` et dessin exact des 7 pictogrammes SVG inline du rail.
- Mécanisme interne du fenêtrage virtuel dans `LogViewer.tsx` (hauteur fixe `22px` + overscan) dès lors que le budget DOM reste `< 80` nœuds pour 10 000 lignes et préserve recherche, copie et *follow tail*.
- Découpage interne des sous-composants dans `FibGpuColabView` (4 fichiers suggérés) et `StudioView` (3 fichiers + `StudioResultsPanel`), tant que les sélecteurs de tests critiques (`#studio-n-input`, `data-testid="colab-topbar-banner"`, `decimal-preview-text`, etc.) restent intacts.
- Mécanisme interne de batching des écritures `SQLiteStore.AppendJobLog` (tampon canal + flush périodique ou cache de budget en mémoire).

### 10.2 Décisions d'architecture prises dans cette spec — à confirmer par l'utilisateur
1. **`POST /api/v1/colab/stop-all` `409 Conflict`** : réutilisation de `code: "ERR_LOCK_BUSY"` dans `ErrorEnvelope` avec `details: { stopped, remaining }` afin de préserver l'invariant `len(config.AllErrorCodes()) == 22` (alternative : ajouter un 23e code `ERR_COLAB_STOP_PARTIAL` et mettre à jour `config_test.go`).
2. **`cockpit/web/tsconfig.json` → `ES2023`** : montée de `ES2022` à `ES2023` (Baseline Widely Available) pour adopter `toSorted()` et résoudre le seul constat `legacy-scan` dans `cockpit/web/src/`.
3. **Isolation `iframe` `/architecture-docs/*`** : maintien sans attribut `sandbox` pour préserver `localStorage`, le sync `contentWindow.location.pathname` (drilldowns) et les téléchargements d'exports SVG/PNG/WebM sur des artefacts générés versionnés localement (alternative : `sandbox="allow-scripts allow-downloads allow-popups"` qui coupe le sync pathname et `localStorage` mais bloque l'accès DOM parent à `<meta name="cockpit-token">`).
4. **Exports Archify High Contrast sans édition du JS Archify 3.3.5 (§7.3)** : maintien de « zéro édition du JS Archify 3.3.5 » ; les exports raster (PNG / Share Card / WebM) héritent du mode High Contrast tandis que les exports SVG restent en Black Dark Blueprint standard.
5. **Discriminant `extra_kind` + `extra_result` (§8.2 F)** : conservation de `JobRecord.Kind` pour rétrocompatibilité, ajout de `extra_kind` (`fibpoly_bench` | `differentiel` | `echelle` | `identities` | `fibc_verify`) et émission/persistance même en échec partiel (`differentiel.ts` exit 3) ; `identities` encapsulé dans `{ results }`.
6. **Formule `DefaultTimeoutSec` (§8.1 #3)** : les planchers `300s`/`600s`/`900s` ne s'appliquent que sur le défaut non personnalisé (`300` ou `<= 0`) ; toute valeur personnalisée dans `[1, 86400]` est honorée et bornée à `3600s` local / `7200s` Colab.
7. **Porte `0 prop JSX style={{` + CSSOM `LogViewer` (§5.3, §6.2)** : interdiction totale de `style={{...}}` en JSX, avec exception CSSOM bornée à `--lv-total-h` et `--lv-offset-y` via `ref.current.style.setProperty(...)` dans `LogViewer.tsx`.
8. **Pré-vol benchmark Colab mixte & `override_warnings` (§8.2 G)** : ajout de `override_warnings` à `BenchmarkRequest`, rejet *fail-fast* `422 ERR_USAGE` (à `0 CU`) sur options inapplicables à l'une des cibles Colab mixtes, et réutilisation de `<ColabConfirmModal>` dans `BenchmarksView`.
9. **Périmètre `IsBenchmarkActive()` & `telemetry.gpu` (§8.2 B)** : `IsBenchmarkActive()` couvre `bench`, `fibpoly_bench`, `calibrate` et `echelle` ; `telemetry.gpu` reste actif à `IdleInterval` (`2 s`) pendant les runs CUDA `N >= 1B` hors benchmark.
10. **Convention `aria-pressed` & `<dialog>` natif (§4.2, §5.4, §6.2)** : libellés fixes + `aria-pressed` conservé (`Haut contraste`, `Pause logs`, `Plein écran`), `<dialog>` natif sans `role="dialog"`/`aria-modal` redondants, hydratation `getConfig()` via `hydrateConfig={true}` dans `App.tsx`, et 16e constante `ErrorActionUseColabGPU = "use_colab_gpu"` (`0 CU`).
11. **Sort des 3 sous-systèmes backend orphelins (Vague P2)** : confirmer s'il faut **câbler** ou **retirer** `FibGPUBenchRunner` (`fibgpu/bench.go`), `fibpoly/tsbridge.go` (`cockpit/tools/fibpoly_bridge.ts`) et `fibcpu.ComputeIndicatorsO1`.
12. **Périmètre `architecture/presentation.html` & `<nav>` rail** : confirmation que seule `architecture/presentation/styles.css` est harmonisée (`presentation.html` reste hors `os.Root`) et migration de `aria-label="Navigation principale"` → `aria-label="Principale"` (`shellAndModal.test.tsx:175`).
