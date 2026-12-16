# Politique Browser Support & Modern Web Guidance (Fibonacci Cockpit & Atlas)

## Support navigateur & Baseline

- **Baseline Widely Available** : adoption directe sans fallback ni polyfill (`<dialog>`, `inert`, `@layer`, `@container`, `color-scheme`, `@media (forced-colors: active)`, `@media (prefers-reduced-motion: no-preference)`, `clip-path: inset(50%)`, `dvh`/`dvw`, `<search>`, `:user-invalid`, `:has()`, `replaceChildren()`, `AbortSignal.timeout()`, `AbortSignal.any()`, `Error(..., { cause })`, `event.isComposing`, `Array.prototype.toSorted()`).
- **Baseline Newly Available / Limited** : autorisés uniquement avec dégradation gracieuse CSS (`@supports`) ou fallback JS maison `<= 20` lignes (`closedby="any"` + fallback `pointerdown`/`pointerup`, `scrollbar-color` + `@supports not`, `content-visibility: auto` + `@supports not`, `document.startViewTransition` gardé par détection de fonction et `prefers-reduced-motion`).
- **Hors ligne strict** : zéro CDN, zéro requête réseau externe, zéro polyfill externe, zéro nouvelle dépendance npm lourde.
- **TypeScript (`cockpit/web/tsconfig.json`)** : `"target": "ES2023"` et `"lib": ["ES2023", "DOM", "DOM.Iterable"]`.

## Garde-fous d'ingénierie frontend

- **Design System « Black Dark Blueprint »** : cascade CSS en `@layer reset, tokens, base, layout, components, views, utilities;` ; texte WCAG AA `>= 4.5:1` (`--accent-gpu-text`, `--accent-rose-text`, `--accent-colab`), non-texte WCAG 1.4.11 `>= 3.0:1` (`--border-control`, `--focus-ring`), thème `[data-theme="high-contrast"]` WCAG AAA `>= 7.0:1` (grille blueprint désactivée en HC et `forced-colors`).
- **Zéro style inline JSX** : `0` prop `style={{...}}` dans `cockpit/web/src/**/*.tsx` (seule exception CSSOM : `--lv-total-h` et `--lv-offset-y` via `ref.current.style.setProperty(...)` dans `LogViewer.tsx`, compatible CSP `style-src 'self'`).
- **Zéro contournement** : aucun `@ts-ignore`, `@ts-expect-error`, `eslint-disable`, `nolint` ou `nosec`.
- **Périmètre des 4 moteurs** : le Cockpit (`cockpit/`) et l'Atlas (`architecture/atlas/`) couvrent les quatre moteurs autonomes du monorepo (`FibCPU`, `FibPolyglotte`, `FibGPU`, `FibCPUGPU`), pilotés exclusivement en boîte noire (`0` import interne inter-modules, `TestNoNeighborInternalImports`).
- **Invariants de sécurité** : `0 CU` par défaut (`SEC-CU-01`, `TestZeroCULocalPaths`), bannissement AST de `--target hybrid` hors `cockpit/internal/colab/` (`NoHybridFlagOutsideColab` / `TestNoHybridFlagOutsideColab`), boucle locale `127.0.0.1` seule, jeton `X-Cockpit-Token` hors URL, `architecture/presentation.html` hors `os.Root` (`6` invariants AST dans `cockpit/internal/invariants_test.go`).
