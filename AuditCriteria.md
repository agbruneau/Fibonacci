# Critères d'audit exhaustif du code — Monorepo `Fibonacci`

Référentiel de validation d'un audit détaillé de bout en bout du monorepo `agbruneau/Fibonacci`, en **régime Production**. Il couvre les quatre moteurs (`FibCPU/`, `FibPolyglotte/`, `FibGPU/`, `FibCPUGPU/`), la suite consolidée (`tests/`), le Web Cockpit (`cockpit/`), la chaîne documentaire (`architecture/`) et l'outillage racine (`scripts/`).

- **Base de vérification** : révision `6d7b643` (`2026-12-17`). Elle ne diffère de `d73651f` (base de la rédaction initiale) que par la suppression de `FibCPUGPU/PRD.md` et `PLAN.md`, l'ajout d'un cache Vitest suivi (`0e5c819`) et les révisions de ce document : aucun fichier de code n'a changé. Les constats de la [section 2](#2-constats-pré-identifiés) sont vérifiés sur cette base; tout le reste est un critère à exécuter.
- **Ordre de lecture** : tableau de bord → protocole (§ 0) → légende (§ 1) → constats ouverts (§ 2) → portes à exécuter (§ 3) → critères par domaine (§ 4 à § 10) → clôture (§ 11).

### Tableau de bord

| Domaine | Préfixe | Critères | P0 | P1 | P2 |
|---|---|---:|---:|---:|---:|
| Hygiène et chaîne d'approvisionnement | `HYG` | 13 | 4 | 6 | 3 |
| Architecture et contrats | `ARC` | 8 | 4 | 3 | 1 |
| Moteurs (communs, CPU, Polyglotte, GPU, hybride) | `ENG` | 28 | 16 | 11 | 1 |
| Suite consolidée | `TST` | 5 | 3 | 2 | 0 |
| Cockpit, backend | `CKP-BE` | 8 | 4 | 4 | 0 |
| Cockpit, frontend | `CKP-FE` | 7 | 4 | 3 | 0 |
| Atlas et documentation | `DOC` | 6 | 1 | 2 | 3 |
| **Total** | | **75** | **36** | **31** | **8** |

**Constats pré-identifiés** : 16 (1 Haute, 6 Moyennes, 9 Mineures), aucun Critique. **Critères `Matériel`** (WSL2, GPU CUDA ou bibliothèque native) : 12, à marquer `NON EXÉCUTÉ` si le prérequis manque (`PROTO-02`).

---

## 0. Protocole d'audit

| ID | Règle |
|---|---|
| **`PROTO-01`** | **Preuve réelle sur artefact exécuté.** Un critère n'est validé que par une sortie de commande, un rapport de couverture, un désassemblage (`objdump -d`, `nm -u`, `ldd`), un journal `ptxas -v`, une exécution sous sanitizer (`-race`, TSan, ASan/UBSan, `compute-sanitizer`), une capture E2E ou une preuve de mutation. « Ça compile » ou une lecture de code ne suffit pas. |
| **`PROTO-02`** | **Vérifié ≠ déduit.** Si un prérequis manque (GPU CUDA, WSL2, `libgmp-dev`, FLINT, `pandoc`/`typst`, compte Colab), le critère est marqué **`NON EXÉCUTÉ — prérequis : <outil>`**, jamais extrapolé d'une revue statique. |
| **`PROTO-03`** | **Exhaustivité sans filtre.** Chaque constat est consigné, mineurs compris, selon le [gabarit du § 11.3](#113-gabarit-de-constat). |
| **`PROTO-04`** | **Les gardes doivent pouvoir échouer.** Chaque invariant AST ou script de vérification est prouvé par une violation témoin (test de rejet existant ou mutation temporaire annulée ensuite). Un garde qui reste vert sur une violation est un constat. |
| **`PROTO-05`** | **`0 CU` par défaut.** Les phases 1 à 5 du [§ 3.2](#32-séquence-dexécution) consomment `0` Compute Unit Colab. La phase 6 est opt-in, plafonnée et close par `stop-all`. |
| **`PROTO-06`** | **Preuves traçables.** Chaque preuve indique le SHA Git audité, l'hôte (OS, CPU, GPU, pilote), les versions d'outils (`go version`, `node -v`, `rustc -V`, `nvcc --version`) et est archivée hors de l'arbre suivi (dossier ignoré ou artefact externe). |
| **`PROTO-07`** | **Clone neuf.** Les portes s'exécutent au moins une fois sur un clone neuf (`git clone` + `core.autocrlf` par défaut de l'hôte), pas seulement sur l'arbre de travail du mainteneur : le [constat `PRE-01`](#2-constats-pré-identifiés) montre que les deux divergent. |
| **`PROTO-08`** | **Dérive de base.** Avant de conclure, `git diff --stat <SHA de base> HEAD` : tout fichier cité par un critère ou un constat qui a changé est revérifié. Une suppression de fichier (voir `PRE-16`) rend caduc chaque lien ou renvoi qui le cite. |

---

## 1. Légende

| Colonne | Valeurs |
|---|---|
| **P** (priorité) | **`P0`** bloque le GO · **`P1`** requis pour un audit complet · **`P2`** recommandé |
| **Mode** | **`Auto`** porte ou test existant · **`Outiller`** aucun garde automatique : l'auditeur scripte la vérification (et propose de l'encoder) · **`Manuel`** revue humaine ligne par ligne · **`Matériel`** exige WSL2, GPU CUDA ou bibliothèque native |

| Sévérité | Définition opérationnelle |
|---|---|
| **Critique** | Résultat numérique faux présenté comme vérifié, exécution de commande arbitraire, exposition réseau hors `127.0.0.1`, fuite du jeton maître, dépense CU non sollicitée. |
| **Haute** | UB C/C++/CUDA, data race, corruption ou perte de données persistées, contournement d'un invariant de sécurité, porte qualité rouge sur clone neuf. |
| **Moyenne** | Garde incomplet (faux négatif possible), cas limite non traité sans corruption, dérive entre copies d'une même règle, outil de qualité absent d'un module. |
| **Mineure** | Incohérence documentaire, commentaire inexact, hétérogénéité de versions, hygiène sans effet fonctionnel. |

---

## 2. Constats pré-identifiés

Établis sur `d73651f`, puis revérifiés à `6d7b643` pour `PRE-01` (octets CR et nombre de fichiers), `PRE-05`, `PRE-06`, `PRE-08`, `PRE-10`, `PRE-11` et `PRE-12` (lignes de code et comportement); `PRE-09` a changé de nature et `PRE-16` est nouveau; les autres sont inchangés, car aucun code n'a bougé entre les deux révisions. `PRE-02` reste une déduction à confirmer par mutation. À confirmer, corriger ou justifier en priorité. La colonne **Critère** renvoie au critère qui les couvre.

| ID | Sév. | Constat et preuve | Critère |
|---|---|---|---|
| **`PRE-01`** | Haute | **Porte Cockpit rouge sur clone neuf Windows.** Pas de `.gitattributes` racine; avec `core.autocrlf=true`, `git checkout-index` produit `scripts/cockpit.ps1` avec `310` octets CR et `scripts/test-consolidated.ps1` avec `168`. `TestCockpitPS1IsPS51ASCII` rejette tout CR → échec. Aujourd'hui, `46` fichiers suivis sont en CRLF dans l'arbre de travail (index en LF) : `NOTICE`, `cockpit/**/*.go`, `cockpit/web/src/**`. Seuls `FibCPU/`, `FibGPU/`, `FibCPUGPU/` et `FibPolyglotte/` épinglent `eol=lf`. | `HYG-01` |
| **`PRE-02`** | Moyenne | **Garde `SEC-EXEC-01` du Cockpit contournable par concaténation.** `unquoteStringExpr` ([invariants_test.go](cockpit/internal/invariants_test.go)) ne résout que `*ast.BasicLit`; `exec.Command("bash", "-"+"lc", x)` échappe donc au contrôle de tranche. La copie de `FibCPUGPU` gère `*ast.BinaryExpr`. La liste de littéraux interdits du Cockpit omet aussi `"sh -c"`. Évasion déduite de la lecture du code, à confirmer par mutation (`PROTO-04`). | `CKP-BE-02` |
| **`PRE-03`** | Moyenne | **`TestZeroCULocalPaths` (Cockpit) scanne une liste blanche de 7 répertoires** (`discovery`, `adapters`, `telemetry`, `fibcapi`, `docsapi`, `store`, `proc`). `api`, `scheduler`, `preflight`, `config` et `cmd` ne sont pas scannés, et un nouveau paquet local ne l'est pas automatiquement. | `CKP-BE-04` |
| **`PRE-04`** | Moyenne | **Le Cockpit et `tests/` n'ont ni lint ni audit de vulnérabilités.** Aucun `.golangci.yml` dans `cockpit/` ni `tests/`; `cockpit/Makefile` `check` n'exécute ni `golangci-lint`, ni `govulncheck`, ni plancher de couverture; pas d'ESLint dans `cockpit/web/` (la règle « `0` `eslint-disable` » y est donc vide de sens, `tsc` est le seul analyseur TS). `tests/` n'a pas de `arch_test.go`. | `CKP-BE-07`, `ARC-02` |
| **`PRE-05`** | Moyenne | **Shell dynamique dans `tests/` sans invariant.** [discover.go](tests/runner/discover.go) (lignes 381 et 534) lance `wsl -e bash -lc <script fmt.Sprintf>`. L'échappement `shellSingleQuote` est correct en POSIX (`'` → `'\''`), mais aucun garde AST ne couvre `tests/`. | `TST-01` |
| **`PRE-06`** | Moyenne | **Aucune CI distante.** Pas de `.github/` racine; `FibCPU/.github/workflows/ci.yml` n'est pas exécuté par GitHub dans ce dépôt. Toute garantie repose sur les portes locales. | `HYG-11` |
| **`PRE-07`** | Mineure | **Dérive entre copies d'invariants.** `checkPowerShell51` de `FibGPU` n'exige pas `Set-StrictMode` (celui de `FibCPUGPU` l'exige); `FibGPU` n'a pas de `NoShellInjection`; le garde du Cockpit diffère des deux (`PRE-02`). Les 6 scripts `.ps1` contiennent bien `Set-StrictMode` aujourd'hui. | `ARC-08` |
| **`PRE-08`** | Mineure | **Commentaire et documentation inexacts.** [invariants_test.go](cockpit/internal/invariants_test.go) ligne 57 annonce « all 5 » invariants, le test en exécute 6. `AGENTS.md` parle de « 6 invariants AST », alors que `PowerShell51ASCII` est un scan d'octets, pas un contrôle AST. | `DOC-04` |
| **`PRE-09`** | Mineure | **`node_modules/` racine non ignoré et partiellement suivi.** Le `.gitignore` racine ne le couvre pas, et le commit `0e5c819` a fait suivre `node_modules/.vite/vitest/<hash>/results.json`, un cache Vitest généré. `git status` est propre à `6d7b643`, mais tout `npm install` ou `vitest` lancé depuis la racine réintroduit du bruit; à confirmer pendant G10 si Vitest réécrit ce fichier. | `HYG-06` |
| **`PRE-10`** | Mineure | **CSP de `/architecture-docs/*` avec `'unsafe-inline'`** pour `script-src` et `style-src` ([security.go](cockpit/internal/api/security.go) ligne 26). Probablement requis par les artefacts Archify autonomes; compensé par `connect-src 'none'` et `frame-ancestors 'self'`. À justifier explicitement. | `CKP-BE-01` |
| **`PRE-11`** | Mineure | **`.dev-token` : erreur `Chmod` ignorée** (`_ = tmp.Chmod(0o600)`, [security.go](cockpit/internal/api/security.go) ligne 56). Sous Windows, `Chmod` ne restreint pas l'ACL : le fichier hérite des droits du dossier de données. | `CKP-BE-01` |
| **`PRE-12`** | Mineure | **`isAllowedHost` accepte tout port tant que `boundPort == 0`** ([security.go](cockpit/internal/api/security.go) ligne 202). Vérifier qu'aucune requête n'est servie avant `SetBoundPort` lorsque `--port 0`. | `CKP-BE-01` |
| **`PRE-13`** | Mineure | **`-race` désactivable sans échec.** `FibCPU/scripts/check.ps1` affiche `race detector: SKIPPED` puis `Overall: PASS` si CGO ou `gcc` manque. Même logique dans `cockpit/Makefile` (`RACE_FLAG` vide). | `PROTO-01`, `HYG-03` |
| **`PRE-14`** | Mineure | **Politiques de liaison CUDA divergentes.** `FibGPU/engines/cuda/Makefile` lie `-lcufft -lzstd` dynamiquement et `check-static` ne contrôle que `libcudart`; `FibCPUGPU` interdit `libcufft.so` et `libzstd.so`. À documenter comme choix ou à aligner. | `ENG-GPU-03` |
| **`PRE-15`** | Mineure | **Versions hétérogènes.** Directive `go` : `1.26` (`FibGPU`, `FibCPUGPU`, `tests`, `FibPolyglotte/go`), `1.26.0` (`cockpit`), `1.26.1` (`FibCPU`). TypeScript : `^5.8.3` (`cockpit/web`) contre `^7.0.2` (`FibPolyglotte`). `scripts/cockpit.ps1` utilise `npm install` (pas `npm ci`), donc le lockfile peut dériver. | `HYG-10` |
| **`PRE-16`** | Moyenne | **Références orphelines depuis la purge de `FibCPUGPU/PRD.md` et `PLAN.md`** (commit `6d7b643`). `9` fichiers Markdown pointent encore vers ces cibles supprimées (`FibCPUGPU/README.md`, `CONTEXT.md`, `docs/adr/0001-architecture.md` et `dossiers/03`, `04`, `05`, `07`, `08`, `09`), et `26` commentaires Go de `FibCPUGPU` citent « PRD § … » ou « PRD 5.2 » (ex. [cli_contract_test.go](FibCPUGPU/contracts/cli_contract_test.go) ligne 622). La spécification ne vit plus que dans l'historique Git; les liens sont brisés. | `DOC-05` |

> [!NOTE]
> **Fausse alerte à ne pas reconduire** : les 11 artefacts de `architecture/atlas/artifacts/` contiennent environ 1 100 chaînes `http(s)://`, mais ce sont des espaces de noms XML (`http://www.w3.org`), des hyperliens `<a href>` et des mentions de licences. Aucun chargement de ressource externe n'a été trouvé. `DOC-01` teste donc les **chargements**, pas les chaînes.

---

## 3. Portes à exécuter

### 3.1 Matrice des portes

Source unique des commandes, référencée par les critères. Sous Windows, `make` n'est pas supposé installé : les commandes Go et npm sont données directement.

| # | Porte | Hôte | Commande | Signal de succès attendu |
|---|---|---|---|---|
| G1 | FibCPU | Win | `powershell -NoProfile -File FibCPU\scripts\check.ps1` | `race detector: ENABLED`, couverture `>= 90.0%`, `Overall: PASS` |
| G2 | FibCPU (`-tags gmp`) | WSL | `cd FibCPU && bash scripts/check.sh` | étape `gmp` exécutée (pas sautée), `PASS` |
| G3 | FibPolyglotte | Win | `npm --prefix FibPolyglotte ci` puis `npm --prefix FibPolyglotte run check` | `549` tests contrat verts, `clippy -D warnings` vert |
| G4 | FibPolyglotte (étendu) | Win | `npm --prefix FibPolyglotte run differentiel` et `npm --prefix FibPolyglotte run echelle` | `0` divergence octet, parité SHA-256 inter-langages |
| G5 | FibGPU | Win | `powershell -NoProfile -File FibGPU\scripts\check.ps1` | `10/10` sous-tests `TestRepoInvariants`, couverture `>= 90%` |
| G6 | FibGPU natif | WSL | `cd FibGPU && bash scripts/check-wsl.sh` | `cpu-flint + FibCPU: PASS`, `cuda: PASS (host + GPU)` |
| G7 | FibCPUGPU | Win | `powershell -NoProfile -File FibCPUGPU\scripts\build-cpu.ps1` puis `...\check.ps1` | `12/12` invariants, couverture `>= 90%`, `internal/fibc >= 95%` |
| G8 | FibCPUGPU natif | WSL | `cd FibCPUGPU && bash scripts/check-wsl.sh && bash scripts/check-wsl.sh --stream-cpu` | `0 zmm`, `PTXAS_BAD` absent, `ldd` propre, condensés `0..100M` égaux sur 1/4/12/24 threads |
| G9 | Cockpit Go | Win | `npm --prefix cockpit/web ci`, `npm --prefix cockpit/web run build`, puis `go -C cockpit vet -tags embed_ui ./...` et `go -C cockpit test -race -tags embed_ui -shuffle=on -count=1 ./...` | `ok` sur tous les paquets, `TestCockpitInvariants` `6/6` (`dist/` est requis par `//go:embed all:dist`) |
| G10 | Cockpit Web | Win | `npm --prefix cockpit/web run typecheck`, `run test`, `run test:e2e` | `tsc` sans erreur, `22` suites Vitest, `4` specs Playwright, `0` violation CSP en console |
| G11 | Atlas et présentation | Win | `node architecture/scripts/verify-atlas-portal.mjs` | toutes les assertions vertes |
| G12 | SAD PDF arXiv | Win/WSL | `node architecture/scripts/verify-sad-pdf.mjs` | `[OK] 4/4` |
| G13 | Suite consolidée | Win + WSL | `powershell -NoProfile -File scripts\test-consolidated.ps1 -Tier <tier> -Report <chemin>` | rapport `.json` + `.md`, décompte `PASS`/`SKIP` justifié |
| G14 | Fuzzing | Win | `go test -run=^$ -fuzz=^<Cible>$ -fuzztime=30s <paquet>` pour chacune des **11** cibles | `0` échec, corpus de régression conservé |
| G15 | Colab (opt-in) | WSL | `FibGPU/scripts/check-colab-smoke.sh`, `FibCPUGPU/scripts/check-colab-{cpu,gpu}-smoke.sh` | CU consommés `<=` plafond annoncé, `stop-all` final |

### 3.2 Séquence d'exécution

1. **Phase 1 — Statique et hygiène (`0 CU`, quelques minutes)** : § 4 (`HYG`), `DOC-04`, `DOC-05`, clone neuf (`PROTO-07`), dérive de base (`PROTO-08`).
2. **Phase 2 — Portes Windows** : G1, G3, G4, G5, G7, G9, G10, G11, G12.
3. **Phase 3 — Portes natives WSL2 et sanitizers** : G2, G6, G8, plus ASan/UBSan sur `engines/cpu-flint` et `engines/cpu`, `compute-sanitizer` sur `engines/cuda`.
4. **Phase 4 — Parité consolidée et fuzzing** : G13 (`standard` → `high` → `extreme` → `ultra` selon matériel), G14.
5. **Phase 5 — Revue manuelle et mutations** : critères `Manuel` et `PROTO-04`; `git status --porcelain` propre sur tous les modules à la fin.
6. **Phase 6 — Colab, sur demande explicite seulement** : G15.

Les phases 2 et 3 et les sept domaines des § 4 à § 10 sont indépendants : ils se parallélisent sans conflit.

### 3.3 Traçabilité porte → critères

Couverture indicative, déduite de la colonne « Preuve attendue » de chaque critère; cette dernière fait foi en cas d'écart. Un critère absent de ce tableau relève d'une revue `Manuel` ou d'un script `Outiller`.

| Porte | Critères principalement prouvés |
|---|---|
| G1 | `ENG-CPU-02` à `ENG-CPU-07`, `ENG-ALL-02`, `HYG-02`, `HYG-03` |
| G2 | `ENG-CPU-01`, `ENG-CPU-03` |
| G3 | `ENG-POLY-01` à `ENG-POLY-03`, `ARC-03`, `HYG-04` (`clippy`) |
| G4 | `ENG-POLY-02`, `ENG-POLY-04`, `ARC-03` |
| G5 | `ENG-GPU-04`, `ARC-01`, `ARC-02`, `ARC-08`, `HYG-05`, `HYG-07` |
| G6 | `ENG-GPU-01` à `ENG-GPU-05` |
| G7 | `ENG-HYB-06`, `ENG-HYB-07`, `ARC-02`, `HYG-02` |
| G8 | `ENG-HYB-01` à `ENG-HYB-04` |
| G9 | `CKP-BE-01` à `CKP-BE-06`, `CKP-BE-08`, `ARC-01`, `HYG-01` |
| G10 | `CKP-FE-01` à `CKP-FE-07` |
| G11 | `DOC-01`, `DOC-02`, `DOC-06` |
| G12 | `DOC-03` |
| G13 | `TST-02` à `TST-04`, `ARC-03`, `ARC-05`, `ARC-07`, `ENG-ALL-02` |
| G14 | `ARC-03` à `ARC-05`, `ENG-CPU-02`, `ENG-CPU-03`, `ENG-HYB-06` |
| G15 | `ENG-HYB-07`, `PROTO-05` |

---

## 4. Hygiène transversale, portabilité et chaîne d'approvisionnement (`HYG`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`HYG-01`** | P0 | Outiller | **Encodage UTF-8 sans BOM et `LF`, dans l'index et sur clone neuf.** Contrôler la colonne `i/` de `git ls-files --eol` (index), puis l'arbre d'un clone neuf. Sous `core.autocrlf=true`, un CR dans l'arbre de travail n'est un défaut que si aucun `.gitattributes` ne l'empêche, ce qui est le cas hors des 4 moteurs (`PRE-01`). Rejeter BOM UTF-8/UTF-16 et `\r`. Exclure les binaires (`.fibc`, `.fibs`, `.fibm`, `.zst`, `.pdf`, `.png`, `.ico`, `.pgo`). | `git ls-files --eol` sans `i/crlf` ni `i/mixed`; clone neuf sans CR; G9 vert sur ce clone. |
| **`HYG-02`** | P0 | Auto + Outiller | **PowerShell 5.1 strict sur les 6 `.ps1`** (`scripts/cockpit.ps1`, `scripts/test-consolidated.ps1`, `FibCPU/scripts/check.ps1`, `FibGPU/scripts/check.ps1`, `FibCPUGPU/scripts/check.ps1`, `FibCPUGPU/scripts/build-cpu.ps1`). ASCII 7 bits (PS 5.1 lit l'UTF-8 sans BOM en page de code ANSI), `Set-StrictMode -Version Latest`, `$ErrorActionPreference = 'Stop'`, ni `&&`, ni `\|\|`, ni `$IsWindows`, ni `Set-Content -Encoding UTF8`; `-coverprofile coverage.out` sans `=`; nombres parsés en `InvariantCulture` (la locale `fr-CA` utilise la virgule). Aucun garde ne couvre `scripts/test-consolidated.ps1`, `FibCPU/scripts/check.ps1` ni `build-cpu.ps1`. | Sous-tests `PowerShell51Rules` et `TestCockpitPS1IsPS51ASCII` verts; scan identique sur les 3 scripts non couverts; exécution réelle sous `powershell.exe` 5.1. |
| **`HYG-03`** | P1 | Auto + Manuel | **Robustesse des 14 `.sh` et des `Makefile`.** `set -euo pipefail`, sélection d'un Go `>= 1.26` quand celui d'apt est en 1.22, `trap ... EXIT` pour chaque `mktemp -d`, aucune variable de toolchain écrasée (`BUILD_FLAGS` et non `GOFLAGS` dans `cockpit/Makefile`). Une étape facultative sautée (`-race`, GPU, `gmp`) doit apparaître dans le résumé final, pas seulement dans le flux (`PRE-13`). | `bash -n` sur les 14 scripts; relecture des résumés finaux. |
| **`HYG-04`** | P0 | Outiller | **Zéro commentaire-alibi ni suppression injustifiée.** **Go** : pas de `//nolint` nu ou `:all`, pas de `#nosec` sans `Gxxx` et justification; chaque `_ = f.Close()` / `_ = w.Write()` sur un chemin d'écriture est justifié ou corrigé; exclusions `.golangci.yml` revues (`G104`, `G115`, `SA1019`, `SA6002`, les 3 exceptions `gocyclo` de `FibCPU`). **TS** : pas de `@ts-ignore`, `@ts-expect-error`, `@ts-nocheck`; chaque `as unknown as T`, `as any` et `!` est justifié. **Rust** : pas de `#[allow]` sur un lint de justesse, pas de `unwrap()` / `expect()` atteignable par une entrée externe, chaque `unsafe` porte un `// SAFETY:` vérifiable. **Python** : pas de `# noqa`, `# type: ignore`, `except: pass`. **C/C++/CUDA** : `-Wall -Wextra -Werror` partout, pas de `#pragma ... diagnostic ignored`. | Scan regex sur `git ls-files`; `golangci-lint` (`nolintlint`); `cargo clippy --all-targets -- -D warnings`; `tsc --noEmit`. |
| **`HYG-05`** | P1 | Auto + Outiller | **Aucun résidu base 10** sur un chemin actif : `flint/radix.h`, `mpz_get_str`, `fmpz_get_str`, `decimal.Decimal`, `sys.set_int_max_str_digits`, `toString(10)` sur un `F(n)`, `--export-dec`, `mod10e18`, `top18_digits`. | `NoBase10Residuals` (`FibGPU`, `FibCPUGPU`) + même scan sur `FibCPU/`, `FibPolyglotte/`, `cockpit/`, `tests/`. |
| **`HYG-06`** | P1 | Outiller | **Arbre propre après build et tests complets** : aucun binaire, objet, `.spill`, profil, `coverage.*`, `.dev-token` ni `node_modules/` non ignoré ou partiellement suivi (`PRE-09`). | `git status --porcelain --ignored` après G1 à G13. |
| **`HYG-07`** | P2 | Auto | **Skills d'agent locaux** : pas de `.agents/skills.json` racine; chaque `SKILL.md` commence par `---\n` à l'octet 0, porte `name:` et `description:` non vides, sans BOM ni CRLF. | Sous-test `SkillsHygiene` (`FibGPU`, `FibCPUGPU`). |
| **`HYG-08`** | P0 | Auto + Outiller | **Dépendances et vulnérabilités.** Modules sans dépendance (`FibGPU`, `FibCPUGPU`, `tests`, `FibPolyglotte/go`) : pas de `go.sum`, aucune directive `require`/`replace`/`exclude`/`retract`/`toolchain`/`tool` (vérifier aussi `tests/` et `FibPolyglotte/go`, que le sous-test `ZeroThirdPartyDeps` ne couvre pas). Modules avec dépendances : `govulncheck ./...` à `0` vulnérabilité atteignable dans `FibCPU`, `cockpit` et `tests`; `npm audit --omit=dev` sur `cockpit/web` et `FibPolyglotte`; `cargo audit` si disponible. Dépendances runtime de `cockpit/web` limitées à `react` et `react-dom`; Rust limité à `num-bigint`. Outils Go épinglés dans `scripts/tools.env` et lancés par `go run` (classe d'erreur `GATE-01`). | Sorties `govulncheck`, `npm audit`, `cargo audit` (ou `NON EXÉCUTÉ`). |
| **`HYG-09`** | P1 | Manuel | **Licences et attributions.** Apache 2.0 à la racine et dans `FibCPU/LICENSE` (embarquée par `FibCPU/Dockerfile`); `NOTICE`, `FibCPU/NOTICE` et `FibCPU/internal/bigfft/LICENSE` (BSD-3-Clause) cohérents; `oracle.fibc` généré par Binet, non copié de l'OEIS; implications LGPL de la liaison statique `libflint.a`, `libmpfr.a`, `libgmp.a` évaluées si un binaire est redistribué. | Lecture croisée des quatre fichiers et du `Dockerfile`. |
| **`HYG-10`** | P2 | Outiller | **Alignement des versions d'outils** (`PRE-15`) : directive `go` identique ou écart justifié, versions TypeScript et `@types/node` cohérentes, `npm ci` dans les lanceurs (lockfile respecté), `Cargo.lock` suivi. | Tableau des versions relevées par module. |
| **`HYG-11`** | P1 | Manuel | **Parité locale en l'absence de CI distante** (`PRE-06`) : chaque porte produit le même verdict sous Windows et sous WSL2 sur le même SHA; les étapes propres à un hôte sont listées. Recommandation à consigner : une CI racine minimale (G1, G3, G5, G7, G9 à G12). | Verdicts G1/G2, G5/G6, G7/G8 comparés. |
| **`HYG-12`** | P1 | Outiller | **Secrets et historique.** Aucun jeton, clé ni fichier `.env` dans l'arbre ni dans l'historique complet; `.env` et `.cockpit-data/` ignorés (`.dev-token` n'est écrit que dans `.cockpit-data/`); le jeton maître et les tickets n'apparaissent dans aucun journal, historique de job ni capture E2E (`redact.go`); `FibCPU/.github/` n'expose aucun secret. | `gitleaks detect --log-opts="--all"` (ou `trufflehog git file://.`, ou balayage regex équivalent); sinon `NON EXÉCUTÉ — prérequis : gitleaks`. |
| **`HYG-13`** | P2 | Auto + Manuel | **Image `FibCPU/Dockerfile`.** Bases épinglées par condensé SHA-256 (constaté à `6d7b643` : `golang:1.26-bookworm@sha256:…` et `distroless/base-debian12@sha256:…`), exécution `USER nonroot:nonroot`, build multi-étapes sans outils de compilation dans l'image finale, licences embarquées (`HYG-09`); le binaire démarre dans le conteneur. | `docker build`, puis `docker run --rm <image> --help`; `trivy image` ou `grype` si disponible (sinon `NON EXÉCUTÉ`). |

---

## 5. Architecture, isolation et contrats inter-modules (`ARC`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`ARC-01`** | P0 | Auto + Outiller | **Isolation boîte noire.** Aucun import Go d'un moteur par un autre; seul `cockpit` importe `github.com/agbruneau/Fibonacci/tests` (paquets publics, jamais `tests/internal`). Une porte n'écrit rien dans un répertoire voisin. Les contrôles `MonorepoIsolation` qui s'appuient sur `git status ../FibCPU` échouent dès que le mainteneur a des modifications locales dans un voisin : en tenir compte (`TST-05`). | `NoNeighborInternalImports`, `MonorepoIsolation`; `go list -deps` sur `tests/` et `FibCPU/`. |
| **`ARC-02`** | P0 | Auto + Outiller | **DAG de paquets bijectifs et acycliques.** `FibCPU` : 23 paquets, 48 arêtes, `cmd → app → orchestration → fibonacci → bigfft`, `bigfft` feuille. `FibGPU` : 9/9. `FibCPUGPU` : 11/12, 5 feuilles. `cockpit` (21 paquets) et `tests` (4 paquets) n'ont pas de test bijectif (`PRE-04`) : vérifier par `go list` qu'il n'y a ni cycle ni dépendance montante des feuilles (`config`, `proc`, `docsapi`, `fibcapi`, `store`, `telemetry`) vers `api`, `scheduler` ou `colab`. | `TestArchitectureLayering` (3 moteurs); graphe `go list -f '{{.ImportPath}} {{.Imports}}' ./...` pour les deux autres. |
| **`ARC-03`** | P0 | Manuel + Auto | **Interopérabilité octet à octet de `"FIBC"` v1 sur toutes les implémentations** : `FibCPU/internal/fibc`; `FibPolyglotte` (`go/fibc.go`, `rust/src/fibc.rs`, `ts/src/fibc.ts`, `python/fib.py`, `contracts/oracle.ts`); `FibGPU` (`internal/fibc`, `engines/cpu-flint/src/fibc_io.c`, `engines/cuda/include/fibc.hpp`); `FibCPUGPU` (`internal/fibc`, `engines/common/fibc_io.hpp`); `tests/fibc`; `cockpit/internal/fibcapi`. Règles : en-tête 24 o LE (`"FIBC"`, `version = 1`, `n`, `bitlen`); `n == 0 ⇔ bitlen == 0 ⇔ L == 0` (`F(1)` et `F(2)` ont `bitlen = 1`, `L = 1`); pour `bitlen > 0`, `L = (bitlen - 1) / 64 + 1`, limbe de tête non nul, aucun bit au-dessus de `bitlen`; `24 + 8·L` calculé sans débordement `uint64` (rejeter `bitlen > 2^61` en entrée); multi-trames lues en flux `O(1)`, jamais par `io.ReadAll` sur le flux entier. | Revue des 14 codecs; `GoldenVectorsAligned`; `FuzzValidateFIBCFrame`; trames tronquées, dénormalisées et à `bitlen` incohérent rejetées par chaque décodeur. |
| **`ARC-04`** | P1 | Auto + Manuel | **`"FIBS"` v1, `"FIBM"` v1 et `zstd` (RFC 8878).** `"FIBS"` : en-tête 32 o, blocs de 64 termes, `delta_exp10_mask`, pied SHA-256. `"FIBM"` : en-tête 32 o, bijection `word_bytes ↔ (modulus_id, modulus_value)`, `crt2x32`, pied SHA-256. Un bit altéré ou une troncature donne le code `3`, jamais un succès. `zstd` : parité entre le sous-processus sans shell (`FibGPU`, `FibCPUGPU`, avec `cmd.Wait()` vérifié et repli Windows → WSL2) et `klauspost/compress/zstd` (`cockpit`), en mémoire constante. | `FuzzValidateFIBS`, `FuzzValidateFIBM`, `TestStreamFormatsRoundTripCorruptionAndZstdFM14`; `.fibc.zst` croisés entre les trois producteurs. |
| **`ARC-05`** | P0 | Auto | **Notation scientifique `O(1)`**, `P ∈ [1, 34]`, défaut 7 : `"0"` pour `F(0)`; `<d>.<P-1 chiffres>e+<exp>` (`<d>e+<exp>` si `P = 1`); exposant sur au moins 2 chiffres; aucun `float64` sur le chemin; *half-to-even* exact, report `9.99… → 1.00…e+(exp+1)` compris; cas quasi-équidistants tranchés par arithmétique d'intervalles. | `FuzzFormatScientificFromTopLimbs`, `tests/conformance/scientific_test.go` (`P ∈ {1, 7, 15, 34}`), `TestSciStreamParityContractFM11`. |
| **`ARC-06`** | P1 | Manuel | **IPC JSONL Go ↔ workers natifs** (`FibGPU` : `protocol_version = 2`; `FibCPUGPU` : `protocol_version = 3`). Version vérifiée à la poignée de main; plafond de ligne `bufio.Scanner` explicite et suffisant pour les plans DAG; `stdout` et `stderr` drainés en parallèle (pas d'interblocage sur tube plein); écriture atomique (`atomic_commit.go` : temporaire, `Sync`, `Close`, `Rename`, nettoyage sur échec); aucun worker orphelin sur `SIGINT`, `SIGTERM` ou expiration du contexte. | Revue de `internal/protocol/` et `engines/*/protocol*`; tests d'annulation et de crash simulé du worker. |
| **`ARC-07`** | P1 | Auto | **Codes de sortie** : `0` et `3` identiques partout; `tests/runner` et `cockpit/internal/adapters/exitnorm.go` traduisent sans perte les codes propres (`FibCPU` : `2` timeout, `4` config/RAM, `130` signal; `FibPolyglotte` : `2` usage; `FibGPU` et `FibCPUGPU` : `2` usage, `4` infra/RAM/VRAM/disque, `5` timeout/signal). | `exitnorm_test.go`, `identities_errors_test.go`, `cli_contract_test.go`. |
| **`ARC-08`** | P2 | Outiller | **Dérive des copies d'invariants** (`PRE-07`). L'isolation interdit une source partagée; il faut donc une table de correspondance des contrôles (`EncodingAndLF`, `PowerShell51`, `NoShellInjection`, `ZeroCU`, `NoUnjustifiedNolint`…) par module, et toute différence justifiée ou alignée. | Table de correspondance; diff des fonctions `check*` homologues. |

---

## 6. Moteurs de calcul (`ENG`)

### 6.0 Critères communs aux quatre moteurs (`ENG-ALL`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`ENG-ALL-01`** | P0 | Outiller | **Analyse de `n` et des listes** dans les 7 CLI (`fibcalc`, `fib` ×4, `fibgpu`, `fibcpugpu`) : négatif, `+5`, zéros de tête, espaces, `1e9`, `0x10`, vide, `2^64`, `2^64 - 1`, au-delà du plafond certifié, plage inversée `B..A`, doublons. Comportement attendu : code d'usage et message stable, sans panique ni calcul lancé. | Matrice d'entrées × CLI avec codes et `stderr` observés. |
| **`ENG-ALL-02`** | P0 | Auto + Outiller | **Déterminisme** : même `n` → même SHA-256 sur 3 exécutions, quel que soit le nombre de threads ou de workers, et quel que soit l'algorithme ou le moteur. | Condensés répétés (`-count=3`, `--threads`, `-algo`). |
| **`ENG-ALL-03`** | P1 | Manuel | **Gardes de ressources homogènes** : RAM, VRAM et disque insuffisants détectés **avant** l'allocation fatale, avec code `4` et message chiffré (besoin, disponible). | Exécutions sous `-memory-limit` réduit, VRAM saturée, disque presque plein. |
| **`ENG-ALL-04`** | P1 | Manuel | **Erreurs Go idiomatiques** : `%w` et `errors.Is`/`errors.As`, aucune `panic` atteignable par une entrée utilisateur, aucune goroutine qui survit à la fin d'un calcul ou à son annulation. | Revue + test de fuite (comptage `runtime.NumGoroutine` avant/après). |
| **`ENG-ALL-05`** | P1 | Matériel | **Reproductibilité des performances publiées** (`README.md`, ADR) : chaque temps cité porte le matériel et le SHA; une re-mesure sur matériel comparable reste dans une tolérance déclarée (ex. ±10 %), sinon le chiffre est marqué « historique ». | Re-mesure de 3 points par moteur avec hôte documenté. |

### 6.1 `FibCPU/` — Go pur (`ENG-CPU`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`ENG-CPU-01`** | P0 | Outiller | **`0 unsafe` et variantes de build** (`default`, `purego`, `gmp`, 32 bits via `limbs_32.go` et `ntt_words_32.go`). | Scan d'import `unsafe`; `GOARCH=386 go build ./...`; G2. |
| **`ENG-CPU-02`** | P0 | Auto + Manuel | **Moteur hybride Fermat + NTT 3×64 bits `5-smooth`** (`ADR-0017`) : aucun effet de bord à la frontière de `192M` mots; longueurs `2^a·3^b·5^c` valides; réductions modulaires sans débordement; CRT et retenue finale exacts; modes `Direct` et `Compact` identiques bit à bit. | `go test -race ./internal/bigfft/... ./internal/fibonacci/...`; `FuzzMul`, `FuzzSqr`, `FuzzNTTMulSqr`; tests de part et d'autre du seuil. |
| **`ENG-CPU-03`** | P0 | Auto | **Équivalence inter-algorithmes** (`fast`, `matrix`, `fft`, `all`, `gmp`) aux bascules de `thresholds.go` et pour `n ∈ {0, 1, 2, 93, 94, 95}`. | `calculator_equivalence_test.go`, `fibonacci_property_test.go`, 3 fuzzers `Fuzz*Consistency`/`Identities`. |
| **`ENG-CPU-04`** | P1 | Auto + Manuel | **Pools, arènes et GC** (`ADR-0005`, `ADR-0007`) : aucun aliasing ni coefficient résiduel après remise en `sync.Pool`; `memory_est.go` fidèle à l'allocation réelle; `debug.SetGCPercent` toujours restauré, y compris en concurrence ou après panique. | `fft_poly_pool_leak_test.go`, `pool_release_test.go`, `gc_control_test.go` sous `-race`. |
| **`ENG-CPU-05`** | P1 | Auto | **Annulation et politique `recover`** (`ADR-0002`, `0003`, `0006`) : l'expiration du contexte interrompt la récursion FFT/NTT rapidement; `recover` ne convertit que les paniques documentées et ne renvoie jamais un résultat partiel comme valide. | `fft_recover_policy_test.go`, `fermat_panic_test.go`, `recursion_concurrency_test.go`. |
| **`ENG-CPU-06`** | P2 | Auto | **CLI, TUI, complétions, calibration** : drapeaux et `completion/registry.go` synchronisés; échappement shell sûr; aucune goroutine bloquée à la fermeture du TUI; profil de calibration JSON validé (bornes, `NaN`, négatifs); `default.pgo` présent et utilisé. | Tests de `internal/cli`, `internal/tui`, `internal/calibration`, `test/e2e`. |
| **`ENG-CPU-07`** | P1 | Auto | **Seuils** : couverture `>= 90 %`; tous les préfixes d'identifiants d'audit résolus dans `docs/audits/INDEX.md`; régression `<= 5 %` contre `bench-baseline.txt` (`benchstat`). | G1, G2, `TestAuditIdentifiersResolve`, sortie `benchstat`. |

### 6.2 `FibPolyglotte/` — quatre implémentations sous contrat (`ENG-POLY`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`ENG-POLY-01`** | P1 | Manuel | **Indépendance et analyse manuelle des arguments** (`ADR-0001`, `ADR-0002`) : aucun fichier partagé entre `go/`, `rust/`, `ts/`, `python/`; erreurs d'usage en ASCII sur `stderr`, code `2`. | Lecture des quatre arbres; cas `CLI-*`. |
| **`ENG-POLY-02`** | P0 | Auto + Manuel | **Sûreté arithmétique jusqu'au plafond de chaque langage** : Go et Rust NTT 2×64 bits jusqu'à `10B` (allocations bornées, `rust/tests/alloc.rs`); TS NTT 3×32 bits jusqu'à `1B`, pool `worker_threads` terminé dans tous les chemins (erreur, `EPIPE`); Python exécuté sous `-I -S`, sans conversion en base 10. | G3, G4; revue des multiplications modulaires et du cycle de vie des workers. |
| **`ENG-POLY-03`** | P1 | Auto | **Listes et bornes** : sortie identique à l'octet près pour `--list N`, `A..B` et `n1,n2,…` en `bin`, `exp` et `none`; `MAX_LIST = 100 000`; entiers `> u64::MAX`; `stdout` fermé (`EPIPE`). | `node contracts/cli.test.ts` (`549` tests). |
| **`ENG-POLY-04`** | P1 | Outiller | **Oracle et harnais** : `python contracts/generer_oracle.py` régénère `oracle.fibc` à l'identique (`229 464` o, `2 001` trames); `terms()` et `rawFrames()` gelés. | Régénération puis `git diff --exit-code contracts/oracle.fibc`. |

### 6.3 `FibGPU/` — FLINT, CUDA et orchestrateur Go (`ENG-GPU`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`ENG-GPU-01`** | P0 | Auto + Matériel | **Moteur `cpu-flint` (C17)** : aucun `fmpz_t`, `mpz_t`, `fmpz_fib_ui`, `mpz_fib_ui`, `radix_*` en source ni en symbole importé; `libflint`, `libmpfr` et `libgmp` liées statiquement; retours d'allocation vérifiés; aucun débordement `mp_size_t`/`size_t` au dimensionnement; aucun décalage de 64 bits (UB en C); tampons AVX2 alignés. | `NoLegacyFlintTypes`; `make check-static test test-mpn64`; tests C recompilés avec `-fsanitize=address,undefined`. |
| **`ENG-GPU-02`** | P0 | Matériel | **`cuda-cufft` (FP64)** : borne d'erreur d'arrondi de la convolution strictement `< 0,5` (en valeur absolue, avant arrondi à l'entier), refus au-delà; ratio FP32/FP64 `> 8` refusé sans `--allow-slow-fp64` sur `run`, toujours refusé sur `list`; VRAM sondée avant allocation, sortie code `4` à `10B` sur 16 Gio. | `make test-host test-gpu test-scale`; `TestHighValueVRAMGuard10B`. |
| **`ENG-GPU-03`** | P0 | Matériel | **`cuda-ntt` (2×64 bits + CRT + CUB)** : chaque appel CUDA, cuFFT et `cub::DeviceScan` vérifié, y compris les erreurs asynchrones de kernel avant la copie vers l'hôte; retenue en chaîne maximale (`0xFFFF…` sur des milliers de limbes) exacte; `--cudart static` sur les 5 binaires; fatbin `sm_75..sm_120` + PTX `compute_90`. Liaison dynamique de cuFFT et zstd documentée (`PRE-14`). | `make all check-static test-ntt test-crt`; `compute-sanitizer --tool memcheck` sur `n = 10^6`. |
| **`ENG-GPU-04`** | P0 | Auto | **Vérification *commit-then-challenge* (`< 2 Ko`) et oracle Go** : `bitlen`, `low64`, résidus sur premiers (arithmétique 128 bits), Cassini, cohérence des pas Takahashi, parité SHA-256 sur les 26 cas de `fibonacci_golden.json`. | G5, G6. |
| **`ENG-GPU-05`** | P1 | Manuel | **`fibgpu colab doctor` est une étape bloquante de la porte « `0 CU` »** (`check-wsl.sh`, étape 4) : prouver qu'il n'ouvre aucune session et ne consomme aucune CU. | Lecture de `internal/colab/doctor.go`; exécution sous surveillance réseau ou solde CU. |

### 6.4 `FibCPUGPU/` — C++20 AVX2, CUDA 13.0, DAG et flux `0..100B` (`ENG-HYB`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`ENG-HYB-01`** | P0 | Matériel | **Worker CPU C++20** : `0` instruction `zmm` (`objdump -d`); `0` lien dynamique `libgmp`/`libzstd`; build MinGW-w64 et GCC; primitives exactes (`primes_3p64.hpp` Montgomery `0 DIVQ`, `mul_sub.hpp` contre GMP, `garner_192.hpp` sans débordement 192 bits, `carry_2pass.hpp`, alignement de `bump_arena.hpp`, parité SHA-NI / scalaire de `sha256_cpuid.hpp`); aucune course dans `parallel_steal.hpp`, `stride_qdelta.cpp`, `transform_cache.hpp`. | `build-cpu-wsl.sh`, `build-cpu.ps1`, `make test` (dont TSan); ASan/UBSan sur `test-no-gmp` et `test-c2`. |
| **`ENG-HYB-02`** | P0 | Matériel | **Paliers mémoire CUDA, de `0` à `100B`** : continuité exacte à chaque transition entre `C(0-compact)` (100 % VRAM, `0 → 25B`) et `C(0)` … `C(iii)`, avec `C(i)` prioritaire devant `C(ii-b)`; Bailey 4 étapes sans accès hors bornes; `Pipeline3Stage` (`cap_words = 2·L + 8`) synchronisé par événements sur la mémoire épinglée (`cudaHostAlloc`); `"spill-odirect"` : tampons et offsets alignés sur 4 Kio, lectures/écritures courtes et `EINTR` gérées, `.spill` supprimés sur tous les chemins, garde d'espace disque (`disk_guard.go`, code `4`). | `make test` (6 cibles); `compute-sanitizer` sur des tailles réduites qui forcent chaque palier et `--spill on`. |
| **`ENG-HYB-03`** | P0 | Matériel | **Zéro spill PTX** : aucun des **32 kernels chauds** listés dans `engines/cuda/Makefile` n'a de `stack frame`, `spill stores` ou `spill loads` non nul sur `sm_75`, `sm_80`, `sm_89`, `sm_90`, `sm_120`; `fibcpugpu-cuda` sans `libcudart`, `libcufft`, `libgmp` ni `libzstd` dynamiques; `remote-build` (`-arch=native`) sans avertissement. | `build-cuda-wsl.sh` (`check-ptxas-spill` + `ldd`). |
| **`ENG-HYB-04`** | P0 | Matériel | **Flux `0..100B` en mémoire `O(1)`** : sur `0..100M`, `xor64 = 5e63c8710f048701`, `sum64 = ac5626fcced45757`, `indexed_mix_xor64 = bcd2c465d15cc36b` pour 1, 4, 12 et 24 threads et en CUDA; repli `tiebreak_bf512` exact quand l'intervalle chevauche le point milieu; RSS bornée sur `stream 0..1B`. | `check-wsl.sh --stream-cpu`; `TestHighValueUltraStreamParity1B`; RSS relevée. |
| **`ENG-HYB-05`** | P1 | Auto + Matériel | **`Milestone DAG`** : planification acyclique, sous-problèmes partagés (ex. `{1B, 10B, 50B, 100B}`); `liveness.go` ne libère aucun tampon avant son dernier lecteur et n'en retient aucun de mort; chaque terme produit par le DAG est identique au calcul isolé. | `go test -race ./internal/dag/...`; `test_dag_ops` (CPU et CUDA). |
| **`ENG-HYB-06`** | P0 | Auto + Matériel | **`internal/fibc` et preuves en vol** : couverture `-race >= 95 %`; tables `pow10Table2J`/`invPow10Table2J` vérifiées sur 2048 bits; contrôles GPU de corruption silencieuse actifs jusqu'à `100B` (`k_check_tail_zero`, `k_reduce_mersenne61_pair`, `k_reduce_challenge8_mont_pair`). | `go test -race -cover ./internal/fibc`; 4 fuzzers; injection d'une erreur de limbe détectée. |
| **`ENG-HYB-07`** | P0 | Auto | **`0 CU` et gouvernance Colab (`J5`)** : `TestZeroCULocalPaths` (qui exclut `internal/cli/` par conception : vérifier à la main `colab_exec.go` et `hybrid_exec.go`), `TestNoColabTPU`, budget vérifié avant et pendant l'exécution, erreurs réseau et quota gérées en `--target hybrid`; `12/12` invariants; couverture `>= 90 %`. | G7, G8; revue des deux fichiers exclus. |

---

## 7. Suite de tests consolidée (`TST`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`TST-01`** | P0 | Outiller | **`0 CU` et exécution sûre dans `tests/`** : aucun appel à `colab`, `fibgpu colab` ou `--target colab\|hybrid` (`ErrColabForbidden` testé dans les deux sens); les sondes `wsl -e bash -lc` de `discover.go` (`PRE-05`) n'interpolent que des valeurs passées par `shellSingleQuote`, y compris un chemin contenant `'`, une espace ou `$`. Proposer un garde AST équivalent à `SEC-EXEC-01`. | Scan des arguments de `tests/runner`; test unitaire de `shellSingleQuote` sur chemins hostiles. |
| **`TST-02`** | P0 | Matériel | **13 cibles + 2 vérificateurs actives sur un hôte qualifié** (Windows + WSL2 + FLINT + CUDA). `t.Skip` uniquement si le runtime ou le matériel manque, jamais sur un échec de build ou d'exécution. Aucune fuite de processus ou de descripteur sur un flux `stdout` de 868 Mio (`10B`). | Rapport G13 : `13/13` ou chaque `SKIP` justifié (`PROTO-02`). |
| **`TST-03`** | P0 | Auto | **Conformité** : golden `0..200000`; parité FIBC octet à octet (terme, plage, liste éparse); scientifique `P ∈ {1, 7, 15, 34}`; identités (récurrence, Cassini, doublement, divisibilité); vérifications croisées vers `fibgpu verify` et `fibcpugpu verify`; cas négatifs. | `go -C tests test -race -shuffle=on -count=1 ./fibc ./runner ./conformance`. |
| **`TST-04`** | P1 | Auto + Matériel | **Oracle modulaire et paliers** : `tests/fibc/oracle.go` (8 premiers dans `[2^62, 2^63)`, `bits.Mul64` + `bits.Div64`) sans débordement pour tout `n` `uint64`; paliers `standard`, `high`, `extreme` (`10B` en flux), `ultra` (`50B` et `100B` en preuve `< 2 Ko`, `stream 0..1B` CPU = CUDA); rapports `.json` et `.md` cohérents entre eux. | G13 par palier. |
| **`TST-05`** | P1 | Outiller | **Stabilité** : aucun test dépendant de l'état local du dépôt (modifications dans un voisin, heure, locale, présence d'un binaire stale) ou de l'ordre d'exécution; `-shuffle=on -count=3` vert dans les 5 modules Go. | Trois passes mélangées; un voisin volontairement modifié pour révéler les dépendances à `git status`. |

---

## 8. Web Cockpit — backend (`CKP-BE`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`CKP-BE-01`** | P0 | Auto + Manuel | **Réseau, jeton et en-têtes (`SEC-NET`) sur les 52 routes** (47 REST + 2 SSE + 2 docs + 1 SPA). Écoute sur `127.0.0.1` seulement (`--addr`, `--allow-remote`, IPv6 et `0.0.0.0` refusés). `Host` limité à `127.0.0.1` ou `localhost` sur le port lié; fenêtre `boundPort == 0` fermée (`PRE-12`). `Origin` et `Sec-Fetch-Site` contrôlés sur `POST`/`PUT`/`DELETE`, exception `--dev-origin` uniquement avec `--dev`, jamais d'`Access-Control-Allow-Origin`. Jeton 256 bits (`crypto/rand`), comparé en temps constant, `403` si `?token=` apparaît, injecté seulement dans `index.html`; un `/assets/*` absent ou un chemin à extension inconnu renvoie un `404` JSON, jamais l'`index.html` porteur du jeton. `.dev-token` écrit atomiquement, `0600` sous POSIX et ACL restreinte sous Windows (`PRE-11`). Tickets de téléchargement : 30 s, usage unique sous concurrence, liés au chemin canonique et à la requête. En-têtes : `DENY` + `style-src 'self'` sur `/`; `SAMEORIGIN` + `connect-src 'none'` sur `/architecture-docs/*`, `'unsafe-inline'` justifié (`PRE-10`); `405` API en JSON avec `http.Flusher` préservé. | `go test -race ./internal/api/...`; requêtes forgées (`Host: evil.test`, `Origin` croisé, `?token=`, double consommation d'un ticket, `/foo.js`, `%2e%2e%2f`); ACL de `.dev-token` relevée (`icacls`). |
| **`CKP-BE-02`** | P0 | Auto + Manuel | **Exécution sans shell (`SEC-EXEC-01`)** : garde AST étendu aux concaténations et à `"sh -c"` (`PRE-02`), prouvé par mutation; seule exception, le script constant de `BuildWSLWrappedArgs` (`internal/proc/proc.go`), où toute valeur variable passe par `"$@"`; arbre de processus entier terminé à l'annulation ou à l'arrêt (`proc_windows.go`, `proc_unix.go`); `redact.go` masque jeton, tickets et secrets dans les journaux SSE et l'historique; captures `stdout`/`stderr` plafonnées. | `TestNoShellInjection` + mutation `"bash -"+"lc"`; `go test -race ./internal/proc/...`; arbre de processus vérifié après annulation. |
| **`CKP-BE-03`** | P0 | Auto + Manuel | **Système de fichiers (`SEC-FS`)** : `docsapi/store.go` confiné par `os.OpenRoot` à `architecture/atlas/` (`presentation.html` hors racine), 7 extensions autorisées, `Lstat` anti-lien sur la racine, chaque segment et la feuille, `os.SameFile` après ouverture, `manifest.json <= 4 Mio`; `fibcapi` et `store/export.go` : `fileId` sans séparateur, décompression `.zst` et inspection bornées en mémoire et disque; aucun `os.Remove`/`RemoveAll` sur `.build/revisions` (`TestNoDirectRevisionsDeletion`). | Tests `docsapi`, `fibcapi`, `TestDocs*`, avec liens symboliques réels (POSIX) et jonctions (Windows). |
| **`CKP-BE-04`** | P0 | Auto + Outiller | **`0 CU` (`SEC-CU-01`)** : `TestZeroCULocalPaths` étendu par liste d'exclusion (tout sauf `internal/colab`) plutôt que par liste blanche (`PRE-03`); `TestNoHybridFlagOutsideColab`; `colabTelemetryHub` ne sonde rien si `colab_enabled == false` ou sans abonné SSE, cadence `>= 60 s`; double confirmation, plafond CU et `stop-all` effectifs. | Invariants; mutation dans `internal/api`; `go test -race ./internal/colab/... ./internal/api -run Colab`. |
| **`CKP-BE-05`** | P1 | Auto + Manuel | **Ordonnanceur et SSE** : transitions d'état atomiques; `locks.go` empêche un benchmark concurrent d'un calcul lourd; un client SSE lent ne bloque pas le producteur (anneau borné, perte documentée); aucune panique `send on closed channel` à l'arrêt simultané; nettoyage à l'annulation de `r.Context()`. | `go test -race -shuffle=on -count=3 ./internal/scheduler/... ./internal/api/...`. |
| **`CKP-BE-06`** | P1 | Auto + Manuel | **Persistance et prévol** : `jsonl.go` (écriture atomique, `.bak`, dernière ligne tronquée tolérée) et `sqlite.go` (`modernc.org/sqlite`, `journal_mode = WAL`, `busy_timeout = 5000`, connexion unique, requêtes paramétrées) au même contrat; `UUIDv7` monotone; `migrate.go` idempotent; règles de `preflight` et options des adaptateurs alignées sur les vraies CLI des moteurs. | Tests `store`, `preflight`, `adapters`, `discovery`; crash simulé en cours d'écriture. |
| **`CKP-BE-07`** | P1 | Outiller | **Porte qualité complète** (`PRE-04`) : `golangci-lint` (configuration alignée sur les moteurs), `govulncheck`, plancher de couverture déclaré et `-race` obligatoire, dans `cockpit/` et `tests/`. Exécuter une passe ponctuelle même sans configuration versionnée, et consigner les constats. | Sorties `golangci-lint run ./...`, `govulncheck ./...`, `go tool cover -func`. |
| **`CKP-BE-08`** | P1 | Auto + Manuel | **Limites de ressources HTTP, même en boucle locale.** `ReadHeaderTimeout` et `IdleTimeout` définis sur `http.Server`; `http.MaxBytesReader` sur chaque corps JSON entrant; nombre de flux SSE simultanés et taille des tampons bornés; arrêt gracieux (`Shutdown`) borné par un contexte avec délai, sans fuite de goroutine ni de processus fils. | `go test -race ./internal/api/...`; requête à corps surdimensionné (`413` attendu) et en-têtes envoyés au compte-gouttes; `runtime.NumGoroutine` avant et après l'arrêt. |

---

## 9. Web Cockpit — frontend (`CKP-FE`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`CKP-FE-01`** | P0 | Auto + Outiller | **Politique navigateur (`AGENTS.md`)** : `tsconfig` `target` et `lib` en `ES2023`, `tsc` vert; aucun chargement externe dans `index.html`, `src/**` et `src/styles/**`; API récentes gardées : `closedby="any"` avec repli `pointerdown`/`pointerup` (`ModalDialog.tsx`, détection `"closedBy" in HTMLDialogElement.prototype`), `startViewTransition` sous détection et `prefers-reduced-motion` (`useNavUi.tsx`), `scrollbar-color` et `content-visibility` sous `@supports not`. | G10; `tokensAndConfig.test.ts`; relevé des usages d'API récentes et de leurs gardes. |
| **`CKP-FE-02`** | P0 | Outiller | **Aucun style inline et conformité CSP** : `0` attribut `style=` dans `src/**/*.tsx`; seule écriture CSSOM autorisée, `style.setProperty("--lv-total-h" \| "--lv-offset-y")` dans `LogViewer.tsx`; aucune violation `securitypolicyviolation` dans Chromium. | Recherche `\bstyle\s*=` et `\.style\.` (relevé actuel : `LogViewer.tsx` lignes 132 et 136, plus deux lectures en test); écouteur CSP pendant G10. |
| **`CKP-FE-03`** | P1 | Auto + Manuel | **Cascade `@layer`** : `index.css` déclare `reset, tokens, base, layout, components, views, utilities`; chaque feuille, dont `academic.css`, place ses règles dans une couche (une règle hors couche l'emporte sur toutes les couches); `.topbar-mobile-menu-btn` après `.btn` dans `components`; `forced-colors` dans `utilities`; jetons identiques entre `cockpit/web/src/styles/tokens.css`, `architecture/atlas/styles.css` et `architecture/presentation/styles.css`. | `tokensAndConfig.test.ts`; recherche de règles hors `@layer`; diff des valeurs de jetons. |
| **`CKP-FE-04`** | P0 | Auto + Outiller | **Contrastes** : texte `>= 4,5:1` sur `#111622`, `#171E2E` et les badges composités; non-texte `>= 3:1` (`--border-control`, `--focus-ring`); haut contraste `>= 7:1` sur `#000000`, `#0A0A0A`, `#141414`, sans grille ni `--hero-gradient`; aucun texte coloré en `--accent-gpu` ou `--accent-rose` au lieu des variantes `-text`; pas de `0.01ms !important`. | `tokensAndConfig.test.ts`; recherche `color:\s*var\(--accent-(gpu\|rose)\)`. |
| **`CKP-FE-05`** | P1 | Auto + Manuel | **Clavier et lecteurs d'écran** : `<dialog>` natif (`ModalDialog`, `ColabConfirmModal`, `KeyboardHelpModal`) qui rend le focus au déclencheur, se ferme sur `Escape` et rend le fond `inert`; raccourcis `g d/s/e/b/i/h/a` et `?` ignorés dans les champs, avec modificateurs et pendant une composition IME; ARIA correct pour `TabList`, `DataTable` (`<caption>`, `scope`, `aria-sort`) et graphiques SVG (nom accessible ou équivalent tabulaire). | `shellAndModal.test.tsx`, `ringBufferAndShortcuts.test.tsx`, `chartsAndPrimitives.test.tsx`; parcours clavier complet sous Playwright. |
| **`CKP-FE-06`** | P0 | Manuel | **Entiers 64 bits en JS** : aucune valeur `uint64` (condensés `low64`, `xor64`, `sum64`, résidus, entrées proches de `2^64`) transportée en `number` au-delà de `2^53 - 1` dans `types/api.ts`, `client.ts`, `validators.ts`, `indicatorsO1.ts`, `format.ts`, `FibcInspectorView.tsx`; côté Go, ces champs sont sérialisés en chaîne. Flux SSE bornés (`RingBuffer`), `EventSource` fermé et `AbortController`/minuteries annulés au démontage. | Revue des types `number` vs `string`/`bigint` et des `json:"…,string"` Go; `validatorsAndFormat.test.ts`, `ringBuffer.test.ts`, `apiAndSse.test.ts`. |
| **`CKP-FE-07`** | P1 | Auto | **Pont `postMessage` et couverture E2E** : `fibonacci:theme-sync` émis avec `targetOrigin = window.location.origin` (jamais `"*"`) et origine vérifiée à la réception; les 7 vues couvertes par les 22 suites Vitest et les 4 specs Playwright sur binaire embarqué. | G10; recherche de `postMessage(` et de ses cibles. |

---

## 10. Atlas, présentation, SAD PDF et fidélité documentaire (`DOC`)

| ID | P | Mode | Critère et cas limites | Preuve attendue |
|---|---|---|---|---|
| **`DOC-01`** | P0 | Auto + Outiller | **Atlas hors ligne** : aucun **chargement** externe (`<script src>`, `<link rel=stylesheet>`, `@import`, `url()`, `fetch`, `import` ESM vers `http(s)://`) dans `atlas/index.html`, `styles.css`, `app.js` et les 11 artefacts; les hyperliens `<a href>` et les espaces de noms XML sont admis (voir la note du § 2). `manifest.json` et `manifest-data.js` concordent et chaque fichier référencé existe. `app.js` rejette `fibonacci:theme-sync` venant d'une origine externe, `"null"`, vide, `file://`, d'un autre port ou de l'autre nom d'hôte de bouclage. | G11; scan des chargements externes dans les artefacts; ouverture hors réseau sans requête sortante. |
| **`DOC-02`** | P2 | Auto + Manuel | **Présentation** (`presentation.html`, 15 diapositives) : hors ligne, jetons et haut contraste conformes, navigation clavier, chiffres de `slides-content.js` et `diagrams.js` exacts. | G11; recoupement avec `DOC-04`. |
| **`DOC-03`** | P1 | Auto | **SAD PDF arXiv** : 8 SVG en thème clair (pas de `#090C12`, aucun reste sombre ni `rgba()`); dry-run Pandoc + Typst sans Mermaid ni LaTeX brut; PDF avec `%PDF-`, `> 250 Kio`, `>= 25` pages, polices `NewCM10-*` et `NewCMMath-*` embarquées; aucun tableau débordant. | G12; inspection visuelle des pages à tableaux. |
| **`DOC-04`** | P1 | Outiller | **Compteurs publiés = code à `HEAD`** dans `README.md`, `AGENTS.md`, `architecture/*.md`, `cockpit/README.md`, `tests/README.md` et les 4 README moteurs. Valeurs publiées (ADR, fuzzers, suites Vitest, specs Playwright, `.ps1` et `.sh` recomptés à `6d7b643`) : 52 routes (47 REST + 2 SSE + 2 docs + 1 SPA), alors qu'un relevé brut compte `54` appels `Handle`/`HandleFunc` hors tests dans `cockpit/internal/api/` : écart à expliquer; 25 ADR (17 + 6 + 1 + 1, `FibCPU/docs/adr/0000-template.md` exclu); 11 fuzzers (7 `FibCPU`, 4 `FibCPUGPU`); 32 kernels chauds; 22 suites Vitest; 4 specs Playwright; 6 invariants Cockpit (dont 1 non AST, `PRE-08`); 6 `.ps1`; 14 `.sh`. À recompter : graphes de paquets, 549 tests contrat, révision Git de `atlas/manifest.json` contre `HEAD`. | Script de comptage; tableau valeur publiée / valeur mesurée. |
| **`DOC-05`** | P2 | Outiller | **Liens et langue** : chaque lien relatif et ancre des `.md` résout (cas connu : `PRE-16`, `9` fichiers vers `PRD.md` et `PLAN.md` supprimés); les renvois dans les commentaires de code visent des cibles existantes; rédaction en français canadien, termes techniques et identifiants en anglais. | Vérificateur de liens sur `git ls-files '*.md'`; `git grep -E 'PRD\.md\|PLAN\.md'`; relecture. |
| **`DOC-06`** | P2 | Auto + Manuel | **Accessibilité de l'Atlas et de la présentation.** `lang="fr-CA"` et lien d'évitement (constatés dans `atlas/index.html`), repères sémantiques (`<main>`, `<nav>`), noms accessibles des contrôles et des artefacts embarqués, ordre de tabulation, focus visible, contrastes issus des jetons du Cockpit (`CKP-FE-04`), repli `prefers-reduced-motion`. | G11; balayage axe-core (ou `pa11y`) sur `atlas/index.html` et `presentation.html`; parcours clavier manuel. |

---

## 11. Clôture

### 11.1 Conditions GO / NO-GO

L'audit est **GO** si et seulement si :

- [ ] tous les critères **`P0`** sont validés ou marqués `NON EXÉCUTÉ` avec prérequis nommé, et aucun constat **Critique** ou **Haute** n'est ouvert (dont `PRE-01`);
- [ ] les portes G1 à G12 sont vertes **sur clone neuf** (`PROTO-07`), avec `-race` réellement actif (`race detector: ENABLED`) et les planchers de couverture atteints (`>= 90 %` pour `FibCPU`, `FibGPU`, `FibCPUGPU`; `>= 95 %` pour `FibCPUGPU/internal/fibc`);
- [ ] G13 rapporte `13/13` cibles plus 2 vérificateurs convergents à l'octet et au SHA-256, ou chaque `SKIP` est justifié;
- [ ] les contrôles binaires tiennent : `0` instruction `zmm`, `0` spill PTX sur les 32 kernels, `0` bibliothèque dynamique interdite, `0` vulnérabilité atteignable, `0` style inline, `0` chargement externe;
- [ ] chaque garde AST ou script a été prouvé capable d'échouer (`PROTO-04`);
- [ ] chaque constat **Moyenne** ou **Mineure** est corrigé à la cause racine ou consigné avec son plan d'encodage.

### 11.2 Livrables

1. **Rapport** : synthèse GO/NO-GO, matrice critère → statut (`VALIDÉ` / `ÉCHEC` / `NON EXÉCUTÉ`) → preuve, liste des constats.
2. **Dossier de preuves** hors arbre suivi : sorties des portes, rapports G13 `.json`/`.md`, journaux `ptxas`, `ldd`, `objdump`, sanitizers, captures Playwright, en-tête d'environnement (`PROTO-06`).
3. **Propositions d'encodage** : pour chaque constat corrigeable mécaniquement, le niveau visé de la pyramide (architecture → type/AST/lint → test → prose) et le garde proposé.

### 11.3 Gabarit de constat

```text
ID          AUDIT-<DOMAINE>-<NNN>            (ex. AUDIT-CKP-BE-004)
Sévérité    Critique | Haute | Moyenne | Mineure
Critère     <ID du critère>                  (ex. CKP-BE-02)
Lieu        <chemin>:<ligne>
Preuve      <commande exacte + extrait de sortie, ou mutation et résultat>
Cause       <cause racine, pas le symptôme>
Remède      <niveau de pyramide> — <correctif ou garde proposé>
Statut      Ouvert | Corrigé (<SHA>) | Accepté (motif, date d'expiration, approbateur)
```
