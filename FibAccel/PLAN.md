# Plan d'exécution opérationnel — `FibAccel` (`J0` à `J3`)

**Version** : 1.2 (révision intégrale — discipline de construction et vérification IA `IA-R1`–`IA-R5`) · **Date** : 2026-12-05
**PRD normatif source** : [`PRD.md`](PRD.md) v1.3 (spécification normative + cadre de vérification IA `IA-R1`–`IA-R5`)
**Cadre de construction IA** : *« SpaceX Engineer Explains: The New Rules of Building With AI »* (Nate Herk, 2026-12-05, [`M7DZS0WnrGA&t=252s`](https://www.youtube.com/watch?v=M7DZS0WnrGA&t=252s) — synthétisant Lauren Tan / SpaceX Grokbot, Anthropic / Boris Cherny, Laurie Voss, Armin Ronacher, Matt Pocock et Cognition/Devin) ; traduit normativement en `IA-R1`–`IA-R5` dans `PRD.md` § 8.1
**Références de discipline** : [`../FibGo/internal/arch_test.go`](../FibGo/internal/arch_test.go), [`../FibGo/scripts/tools.env`](../FibGo/scripts/tools.env), [`../FibGo/scripts/check.ps1`](../FibGo/scripts/check.ps1), [`../FibGo/scripts/check.sh`](../FibGo/scripts/check.sh), [`../FibGo/.golangci.yml`](../FibGo/.golangci.yml)
**Régime** : Production (code versionné, livrables auditables, isolation absolue de `FibGo/` et `FibPolyglotte/`)

> **Note historique (`83fd139` → `1011a05` → v1.2 → v1.3 / `PLAN.md` v1.2)** : [`PRD.md`](PRD.md) v1.3 étend la base normative v1.2 et inclut le présent [`PLAN.md`](PLAN.md) v1.2 ainsi que les trois artefacts de vérification IA (`internal/invariants_test.go`, `contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md`) dans son arborescence (§ 6.1). Les deux artefacts d'audit v1.1 (`docs/audits/prd-audit-2026-12-05.md` et `docs/audits/prd-check/verify_prd_constants.py`) ont été archivés dans l'historique Git au commit `83fd139`, retirés de l'arbre de travail au commit `1011a05` et nettoyés des références actives en `PRD.md` v1.2. Le présent plan porte de façon autonome le registre complet des 6 familles de faits externes à reconfirmer (`EXT-01`–`EXT-06`, § 3.3) ; les constantes mathématiques (71 vérifications v1.1 + correctifs d'audit v1.2) sont gardées nativement par les suites compilées Go (`T02`), C (`T04`) et CUDA (`T06`/`T08`/`T09`), sans aucun script Python dans les portes qualité. La révision v1.2 opérationnalise le basculement *génération → vérification* (~70 % de l'effort de tokens dédié à prouver l'exactitude) à travers les 5 règles `IA-R1`–`IA-R5` sans modifier aucune constante mathématique ni aucun invariant matériel.

---

## Principes non négociables d'exécution

1. **Un ticket, un livrable, un commit atomique (*Conventional Commits*) et preuve exécutable (`IA-R1`, `IA-R3`)** : Chaque ticket `T01` à `T12` produit exactement un commit atomique en anglais au format `<type>(<scope>): <description> (TNN)` (ex. `feat(oracle): add FIBC v1 codec, modular oracle and JSONL protocol (T02)`). Aucun commit ne mélange une mise à niveau d'outil (`scripts/tools.env`) et un changement de logique applicative, hors initialisation initiale (`T01`, `T04`). **Aucun ticket n'est commité ni clôturé sans dossier de preuve exécutable (`IA-R1`) et verdict `PASS` d'un évaluateur à contexte vierge (`IA-R3`).**
2. **Doctrine de langue, commentaires minimaux et bannissement des commentaires d'excuse (`IA-R5`)** :
   - **Français canadien** pour les documents narratifs (`PRD.md`, `PLAN.md`, `README.md`, `CONTEXT.md`, `contracts/feature_map.md`, `docs/adr/*.md`, `docs/audits/*.md`, `docs/colab-antigravity-setup.md`).
   - **Anglais** pour le code source (`Go`, `C17`, `C++20/CUDA`), les commentaires, les identifiants, les messages d'erreur CLI, `.golangci.yml` et les sujets de commits.
   - **Commentaires strictement factuels, zéro excuse (`IA-R5`)** : seuls de rares commentaires brefs en anglais expliquant *pourquoi* un invariant mathématique ou matériel non trivial existe (complétés par un pointeur `(T04)` ou `(ADR-0001 D9)`) sont admis. Tout commentaire d'excuse ou de rationalisation justifiant un contournement, un test relâché ou une non-conformité est formellement banni et bloqué en revue `IA-R3` ainsi que par `internal/invariants_test.go`.
3. **Isolation absolue de `FibGo/` et `FibPolyglotte/` — Porte à sens unique dure (`IA-R4`, `IA-R5`)** : Interdiction formelle de créer, modifier ou supprimer un seul fichier dans `FibGo/` ou `FibPolyglotte/` durant `J0`–`J3`. Les 47 arêtes de [`../FibGo/internal/arch_test.go`](../FibGo/internal/arch_test.go), sa couverture de 93,3 %, son lint à zéro alerte et son absence de dépendance réseau/CUDA/WSL restent strictement intacts. L'accès à `../FibGo/fibcalc` et `../FibGo/internal/fibonacci/testdata/fibonacci_golden.json` est en lecture seule ; lorsque `../FibGo/fibcalc(.exe)` est absent du disque (ignoré par `FibGo/.gitignore`), les scripts compilent un binaire jetable dans `$TMP_DIR/fibcalc` via `go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc` sans rien écrire dans `FibGo/`. Ce verrou est contrôlé mécaniquement (`git status --short ../FibGo ../FibPolyglotte` vide à chaque ticket/gate et rejeu complet de `../FibGo/scripts/check.{sh,ps1}` en `T12`).
4. **Zéro dépendance tierce dans `go.mod` et épinglage centralisé (mécanisé `IA-R5`)** : `FibAccel/go.mod` (`module github.com/agbruneau/Fibonacci/FibAccel`, `go 1.26`, sans directive `toolchain` ni `tool`) repose exclusivement sur la bibliothèque standard Go — vérifié mécaniquement par `internal/invariants_test.go` et par `check.sh`/`check.ps1`. Les outils qualité Go (`GOLANGCI_LINT`, `GOVULNCHECK`) et les bibliothèques natives (`GMP`, `MPFR`, `FLINT` + empreintes SHA-256) sont épinglés dans l'unique fichier `scripts/tools.env`. Les outils Go s'exécutent via `go run <pkg>@<ver>` (reconstruits sur la chaîne Go active). Côté C/CUDA, seules GMP 6.3.0, MPFR, FLINT 3.6.0, CUDA 13.0 (`cudart`, `cufft`, `CCCL`/`CUB`) et `libzstd` sont autorisées ; `apt install libflint-dev` (FLINT 3.0.1 sur Ubuntu 24.04) est strictement interdit.
5. **Budget 0 CU par défaut, hygiène anti-fuite et garde financière (*One-Way Door*, `IA-R4`)** : `--target local` est le défaut et consomme **0 CU**. Les portes `make check` (`scripts/check.sh`), `scripts/check.ps1` et `make check-wsl` consomment strictement **0 CU** et ne provisionnent aucune VM. Toute exécution Colab (`make check-colab-smoke`, `T05`, `T07`, `T10`, `T11`) constitue une **porte à sens unique financière** : opt-in explicite, précédée d'un pré-vol 0 CU (`colab doctor`), protégée par `SessionGuard` idempotent armé **avant** `colab new` (`sync.Once` + `context.WithoutCancel`, 30 s), bornée par les plafonds jalons (`0,50 / 5,00 / 12,00 / 7,50 CU`, alerte humaine `25,00 CU`, arrêt dur `30,00 CU`) et contrôlée avant/après par `colab --auth=adc sessions` (0 session orpheline) et `colab --auth=adc usage`.
6. **Non-tautologie, séparation des oracles et exécution du binaire compilé (`IA-R2`, `IA-R3`, `IA-R5`)** :
   - Les attendus ne sont jamais recalculés par le moteur testé.
   - Dans le protocole JSONL (`< 2 Ko`, borne dure **2 048 octets/ligne** `\n` compris), le worker calcule `sha256`, `top18_digits`, `mod10e18` et les 16 résidus de `PROOF` par réduction directe des **mêmes tampons de limbs** produits par le moteur (jamais par récurrence modulaire ni par Binet côté worker).
   - Les 8 premiers de `CHALLENGE` sont tirés uniformément dans `[2^62, 2^63)` hors `FORBIDDEN_PRIMES` (36 premiers) par **échantillonnage par rejet** (`crypto/rand` + `big.Int.ProbablyPrime(0)`), jamais par « premier suivant ».
   - Tous les tests de contrat CLI et parcours `contracts/feature_map.md` / `.agents/skills/fibaccel-verify/SKILL.md` invoquent le binaire compilé `build/fibaccel(.exe)` — **jamais `go run`** (qui écrase les codes `2/3/4/5` par `1` et pollue `stderr`), interdiction vérifiée mécaniquement par `internal/invariants_test.go`.
   - Les revues et juges LLM (`IA-R3`) auditent les tests (anti-tautologie), le code, les diffs et la fidélité factuelle des rapports/audits — ils **ne remplacent jamais** les oracles mathématiques exacts (100 % déterministes).
7. **Intangibilité des gardes qualité (mécanisée `IA-R5`)** : Ne jamais relâcher `.golangci.yml` (v2, 0 alerte exigée), ne pas masquer d'alerte par un `//nolint` ou `#nosec` non justifié (vérifié par `internal/invariants_test.go`), ne pas abaisser le plancher de couverture Go (`>= 90,0 %`), ne pas contourner `allowedImports` dans `internal/arch_test.go`, et ne jamais basculer silencieusement sur `--no-fibgo` ou `--allow-slow-fp64` pour verdir une porte. Les tests Go tournent systématiquement avec `-shuffle=on -count=1` (et `-race` garanti sous WSL, auto-détecté sous Windows si CGO + compilateur C présents).
8. **Encodage UTF-8 sans BOM + LF et règles Windows PowerShell 5.1 (mécanisées `IA-R5`)** :
   - Tous les fichiers texte du dépôt sont encodés en **UTF-8 sans BOM** avec fins de ligne **LF (`\n`)**, verrouillés par `.gitattributes` et vérifiés mécaniquement en Go stdlib par `internal/invariants_test.go` (y compris **ASCII 7 bits pur** pour `scripts/check.ps1` afin d'éviter le décodage Windows-1252 sans BOM de PowerShell 5.1).
   - Sous Windows PowerShell 5.1 : zéro `&&` ni `||` (utiliser `;` et `$LASTEXITCODE`) ; zéro `Set-Content -Encoding UTF8` (écrit BOM `EF BB BF` + CRLF qui casse le YAML de `SKILL.md`) ; fixer `[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)` et `$OutputEncoding = [System.Text.UTF8Encoding]::new($false)` avant toute capture d'outil natif (`wsl`, `go`) ; passer `-coverprofile coverage.out` en deux arguments et parser les décimaux avec `[System.Globalization.CultureInfo]::InvariantCulture` (évite la virgule décimale `fr-CA`).
9. **Faits mesurés vs estimations, reconfirmations `EXT-01`–`EXT-06`, artefacts jetables et exécution série (`IA-R1`, `IA-R3`)** :
   - Toute estimation analytique (`PRD.md` § 3.5) ou fait externe non encore vérifié reste explicitement qualifié comme tel jusqu'à sa reconfirmation en `T03`–`T07` et `T10`–`T11`. Aucun chiffre non mesuré n'entre dans `README.md` (`T12`) ; chaque chiffre des audits `docs/audits/j*.md` et de `README.md` est recoupé en contexte vierge (`IA-R3`) contre sa capture brute source.
   - Tout artefact temporaire (binaire `fibcalc` de repli, export de test, capture brute, tarball GMP/MPFR/FLINT) vit exclusivement hors dépôt (`t.TempDir()`, `TMP_DIR="$(mktemp -d)"` + `trap`, `$HOME/.cache/fibaccel-deps`) et est supprimé en fin de tâche.
   - Toute campagne `bench` ou session GPU Colab (`T05`, `T07`, `T10`, `T11`) tourne **strictement en série, une seule session active à la fois**, sur session chaude.
10. **Discipline de construction et de vérification IA (`IA-R1`–`IA-R5`, `PRD.md` § 8.1)** :
    - **`IA-R1` (`Done means proven`)** : Un agent s'arrête dès que le travail *a l'air* fini ; « tous les tests passent » ne suffit pas. Chaque ticket (`T01`–`T12`) et chaque porte (`GATE-J0`–`GATE-J3`) exige un **dossier de preuve exécutable** (commandes exactes, sorties littérales, oracles vérifiés, écarts `EXT`) conforme à sa *Definition of Good*.
    - **`IA-R2` (`Use it like a real person`, repère `t=252s`)** : Tests unitaires et typage ne prouvent pas l'intention comportementale. Chaque livrable est exercé de bout en bout sur le **binaire compilé réel** selon la carte orientée utilisateur `contracts/feature_map.md` et le skill persistant `.agents/skills/fibaccel-verify/SKILL.md` (rejoué à l'identique à chaque ticket et chaque `GATE-J*`).
    - **`IA-R3` (`The builder never grades`)** : En raison du biais positif d'auto-évaluation (73 faux « tout marche » sur 100 rondes) et des tests tautologiques (*« checks can lie »*), le bâtisseur n'évalue jamais son propre livrable. Tout ticket et tout gate passe par une revue indépendante à **contexte vierge** (avec passe inter-modèles recommandée sur les tickets mathématiques/CUDA critiques) vérifiant anti-tautologie, anti-« faux vert », anti-régression globale et fidélité factuelle.
    - **`IA-R4` (`Guard the one-way doors`)** : L'attention humaine cible exclusivement les actions irréversibles ou coûteuses (*one-way doors* : dépenses CU, isolation `FibGo/`/`FibPolyglotte/`, secrets ADC/`mcp_config.json`, contrat `"FIBC"` v1/JSONL, statut *Accepted* des ADR `0001`–`0003`, git destructif), protégées par *hard block* technique ou approbation humaine explicite. Les actions réversibles (*two-way doors* : itérations locales 0 CU dans `FibAccel/`) tournent librement sous contrôles automatisés.
    - **`IA-R5` (`Every correction becomes a check`)** : Toute erreur détectée est convertie en **session fraîche** en contrôle déterministe `PASS/FAIL` en code (`internal/invariants_test.go`, `contracts/`, tests C/CUDA ou `scripts/check*`), validé par casse volontaire **rouge → vert**. Interdiction d'empiler des règles en prose dans `CONTEXT.md` (strictement limité à un index minimal de contexte et au vocabulaire de vague) ; **plafond anti-*slop*** de 2 itérations consécutives sur un même défaut sans nouveau check déterministe avant escalade `Stop / Re-plan` (§ 5.4).

---

## 1. Topologie d'exécution, propriété exclusive et graphe d'architecture

### 1.1 Catalogue des 6 rôles unifiés, séparation *Builder ≠ Grader* (`IA-R3`) et propriété exclusive

| Rôle | Mission principale & rôle *Builder* / *Grader* (`IA-R3`) | Propriété exclusive des fichiers (hors 10 fichiers de jonction séquentiels) | Tickets attribués |
|---|---|---|---|
| `orchestrator` | Pilote les vagues et jalons (`J0`–`J3`), fusionne les worktrees, verrouille les *one-way doors* (`IA-R4`), maintient `CONTEXT.md` en index minimal (`IA-R5`), gère `ADR-0001`/`0003`, `PLAN.md`, `README.md`, et assure la **revue factuelle à contexte vierge (`IA-R3`)** des rapports d'audit rédigés par `qa-bench` | `PRD.md` *(lecture seule, source normative v1.3)*, `PLAN.md`, `CONTEXT.md`, `README.md`, `docs/adr/0001-architecture.md`, `docs/adr/0003-integration-fibgo.md` | `T01` (gouvernance/`CONTEXT.md`/`ADR-0001`), `T05` (màj `ADR-0001` + `CONTEXT.md` `J0→J1` + revue `j0`), `GATE-J0` (`ADR-0001` *Accepted* + contrôle `CONTEXT.md`), `T07` (revue `j1` + `CONTEXT.md` `J1→J2`), `T10` (co-revue `ADR-0002` + revue `j2` + `CONTEXT.md` `J2→J3`), `GATE-J1`/`J2` (contrôle `CONTEXT.md`), `T12` (`README.md`/`CONTEXT.md`/`ADR-0003`), `GATE-J3` |
| `go-core` | *Builder* : implémente le socle Go/CLI/portes et la base `invariants_test.go` + `feature_map.md` + `fibaccel-verify` (`T01`), le format `"FIBC"` v1, l'oracle 64 bits + Binet `big.Float` + adaptateur `FibGo`, le protocole JSONL `< 2 Ko`, les vecteurs dorés et `verify` (`T02`) | `go.mod`, `.golangci.yml`, `.gitignore`, `.gitattributes`, `scripts/check.sh`, `scripts/check.ps1`, `cmd/fibaccel/main.go` (gelé après `T01`), `internal/cli/{doc,exitcodes,parse,render,cli,cmd_verify}.go` + `{parse,render,cli,cmd_verify}_test.go`, `internal/fibc/**`, `internal/oracle/**`, `internal/protocol/**`, `contracts/{cli_contract_test.go,fib_*.fibc,vectors.json,fibc_vectors_test.go}` | `T01` (socle Go/CLI/gates/invariants/feature_map/fibaccel-verify), `T02`, appoint `parse.go`/`cmd_run.go` en `T06`/`T07`/`T09` |
| `colab-ops` | *Builder* : implémente l'adaptateur WSL `google-colab-cli`, `SessionGuard`, `fibaccel colab` (`T03`), le déploiement SSH `deploy.go` et le runner `internal/bench` (`T05`), `--remote-build` (`T07`), le streaming `export.go` (`T11`) et le skill `colab-operator` | `internal/colab/**` (dont `deploy.go` en `T05`/`T07`, `export.go` en `T11`), `internal/bench/**`, `internal/cli/cmd_{colab,bench}_test.go`, `scripts/check-colab-smoke.sh`, `docs/colab-antigravity-setup.md`, `.agents/skills/colab-operator/SKILL.md` | `T03`, `T05` (code/smoke), `T07` (`deploy.go`), `T11` (`export.go` + câblage) |
| `cpu-flint` | *Builder* : implémente le moteur C17 `cpu-flint` (FLINT 3.6.0 statique AVX2 + GMP `--enable-fat` + `radix`), `build-flint-wsl.sh` (`T04`) et les tests 64 bits `flint_mpn_*` > `1,98 × 10^11` (`T11`) | `engines/cpu-flint/**`, `scripts/build-flint-wsl.sh` | `T04`, `T11` (`test_mpn_64bit.c` + garde RAM) |
| `cuda-eng` | *Builder* : implémente `cuda-cufft` (`T06`), les noyaux `cuda-ntt` 2×64 bits + CRT + CUB (`T08`, `T09`), `ADR-0002` (`T10`), l'extension mixte `3 · 2^30` + serrage VRAM *in-place* (`T11`) et `build-cuda-wsl.sh` | `engines/cuda/**`, `scripts/build-cuda-wsl.sh`, `docs/adr/0002-h100-specialization.md` *(co-revue `orchestrator`)* | `T06`, `T08`, `T09`, `T10` (`ADR-0002`), `T11` (`3 · 2^30` + VRAM) |
| `qa-bench` | **Évaluateur indépendant à contexte vierge (*Grader*, `IA-R3`)** sur tous les tickets `T01`–`T12` (revue diff/anti-tautologie, rejeu compilé `fibaccel-verify`, anti-régression globale ; passe inter-modèles recommandée sur `T02`/`T04`/`T06`/`T08`/`T09`/`T11`) **et** métrologue exclusif en série au repos : exécute les bancs Colab réels, rédige `docs/audits/j0..j3` *(audités à leur tour en contexte vierge par `orchestrator`)*, pilote `GATE-J0`–`GATE-J3` et vérifie la non-régression `../FibGo/` | `docs/audits/j0-cpu-flint.md`, `docs/audits/j1-cuda-cufft.md`, `docs/audits/j2-cuda-ntt-compare.md`, `docs/audits/j3-scale-record.md` | Passe *Grader* vierge `T01`–`T12`, `T05` (audit J0), `T07` (banc J1), `T10` (banc J2), `T11` (validation GPU `10^11+`), `T12` (audit J3 + non-régression + revue `README.md`/`ADR-0003`), `GATE-J0`–`GATE-J3` |

**Verrou exclusif séquentiel sur les 10 fichiers de jonction / passation** (jamais édités par deux rôles en parallèle) :
- `internal/cli/cmd_run.go` (+ `cmd_run_test.go`) : `T01` (`go-core`, stub) → `T04` (`cpu-flint`, local `cpu-flint` + `cmd_run_test.go`) → `T05` (`colab-ops`, branche `--target colab`) → `T06`/`T07`/`T09` (`go-core`, branches `cuda-cufft`/`--remote-build`/`cuda-ntt`) → `T11` (`colab-ops`, streaming `--export-bin`/`--export-dec` Colab).
- `internal/cli/cmd_colab.go` : `T01` (`go-core`, stub) → `T03` (`colab-ops`, câblage complet).
- `internal/cli/cmd_bench.go` : `T01` (`go-core`, stub) → `T05` (`colab-ops`, câblage complet).
- `internal/arch_test.go` : `T01` (`go-core`, table 9 paquets / 9 arêtes + garde directe) → `T05` (`colab-ops`, activation bijection stricte).
- `internal/invariants_test.go` *(paquet `internal`, 0 nouvelle arête, `IA-R5`)* : `T01` (`go-core`, création : UTF-8 sans BOM/LF, ASCII `check.ps1`, 0 dep `go.mod`, zéro `go run` dans `contracts/`, zéro `//nolint`/`#nosec` non justifié) → `T02` (`go-core`, bornes vecteurs/JSONL) → `T03` (`colab-ops`, sans BOM `SKILL.md`, absence `Fibonacci/.agents/skills.json`, garde secrets) → `T04` (`cpu-flint`, zéro `fmpz_fib_ui`/`mpz_t`/`fmpz_t` dans `engines/cpu-flint/src/`) → `T05`–`T12` (tout contrôle issu de la boucle *Correction → Check* `IA-R5`, plus zéro estimation non sourcée dans `README.md` en `T12`).
- `contracts/feature_map.md` *(carte d'usage réel, `IA-R2`)* : `T01` (`go-core`, parcours CLI noyau) → `T02` (`go-core`, `verify` + 6 `"FIBC"` v1 + fautes `3`) → `T03` (`colab-ops`, `colab`) → `T04` (`cpu-flint`, `run` local + exports) → `T05` (`colab-ops`, `run`/`bench` Colab) → `T06`/`T07` (`cuda-eng`/`colab-ops`, `cuda-cufft`/`--remote-build`) → `T09` (`cuda-eng`/`go-core`, `cuda-ntt`) → `T11` (`colab-ops`/`cuda-eng`, `10^11+` + export streamé) → `T12` (`orchestrator`, clôture).
- `.agents/skills/fibaccel-verify/SKILL.md` *(skill persistant de vérification compilée, `IA-R2`, sans créer `Fibonacci/.agents/skills.json`)* : `T01` (`go-core`, socle CLI + portes) → enrichi en série à chaque livraison de parcours `T02`–`T11` en synchronisation stricte avec `contracts/feature_map.md`.
- `scripts/tools.env` : `T01` (`go-core`, bloc Go) → `T04` (`cpu-flint`, bloc natif GMP/MPFR/FLINT + SHA-256).
- `scripts/check-wsl.sh` : `T04` (`cpu-flint`, création + volet `cpu-flint`) → `T05` (`colab-ops`, étape 4 `colab doctor` passée HARD) → `T06` (`cuda-eng`, ajout étape 3 `engines/cuda` si `nvcc`).
- `Makefile` : `T01` (`go-core`, cibles Go de base) → `T04` (`cpu-flint`, `build-flint` + `check-wsl`) → `T05` (`colab-ops`, `check-colab-smoke`) → `T06` (`cuda-eng`, `build-cuda`).

### 1.2 Ordonnancement bi-mode, rythme *Two-Way / Grader / One-Way* et parallélisme sûr

**Rythme normatif d'exécution en 4 temps (appliqué à chaque ticket `T01`–`T12`)** :
1. **Boucle locale réversible (*Two-Way Door*, 0 CU, `IA-R4`)** : le *Builder* charge uniquement son **paquet de contexte minimal** (`CONTEXT.md` + sections exactes `PRD.md` v1.3 + son ticket § 4 + clauses `ADR-0001` concernées), reconfirme son `EXT-XX` si assigné, implémente en TDD, exécute les portes 0 CU et le parcours compilé `contracts/feature_map.md` / `fibaccel-verify` (`IA-R2`), puis produit son **dossier de preuve exécutable (`IA-R1`)**.
2. **Passe *Grader* à contexte vierge (`IA-R3`)** : `qa-bench` (sans historique de construction du *Builder* ; passe inter-modèles recommandée sur `T02`, `T04`, `T06`, `T08`, `T09`, `T11`) audite le diff, les tests contre la tautologie et le « faux vert », rejoue `fibaccel-verify` sur le binaire compilé et vérifie l'anti-régression globale (`FibGo/` intact inclus). Lorsque `qa-bench` est auteur d'un audit (`j0`–`j3`), `orchestrator` joue le *Grader* factuel en contexte vierge sur ce rapport.
3. **Boucle *Correction → Check* (`IA-R5`)** : tout défaut relevé par le *Grader* ou une porte est converti en **session fraîche** en contrôle déterministe `PASS/FAIL` (`internal/invariants_test.go`, `contracts/`, ou suite native C/CUDA), validé par casse volontaire **rouge → vert** avant correction (plafond anti-*slop* : 2 itérations max sans nouveau check avant escalade § 5.4).
4. **Franchissement contrôlé des *One-Way Doors* (`IA-R4`)** : aucune exécution Colab facturée (`T05`, `T07`, `T10`, `T11`), aucune fusion sur la branche principale, aucun passage d'ADR en *Accepted* sans pré-vol 0 CU, barrière `GATE-J*` et feu vert humain si requis (§ 5.3).

- **Mode A — Espace de travail partagé (`workspace: "inherit"`)** :
  Deux rôles ne tournent en parallèle que sur des **répertoires de paquets Go ou dossiers natifs strictement disjoints** (vagues numérotées `V0`–`V10`, identiques à § 7) :
  - `V0` (`J0`, séquentielle) : `T01` (`go-core` + `orchestrator`, puis passe *Grader* vierge `qa-bench`).
  - `V1` (`J0`, parallèle à 2) : `T02` (`go-core` : `internal/{fibc,oracle,protocol}`, `contracts/fib_*.fibc`) en parallèle de `T03` (`colab-ops` : `internal/colab`, `docs/colab-antigravity-setup.md`, `.agents/skills/colab-operator/SKILL.md`). En sortie de `V1`, le câblage CLI (`cmd_verify.go` puis `cmd_colab.go`), les ajouts séquentiels aux 3 fichiers de jonction IA (`internal/invariants_test.go`, `contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md`), les passes *Grader* vierges et les deux commits atomiques s'enchaînent en série.
  - `V2` (`J0`) : `T04` (`cpu-flint`, puis *Grader* vierge `qa-bench`) démarre après `T02` + `T03` (évite tout `SKIP` transitoire de `colab doctor` dans `check-wsl.sh`).
  - `V3` (`J0`, séquentielle) : `T05` (`colab-ops`, puis banc `qa-bench`, puis revue factuelle vierge `orchestrator` + màj `ADR-0001`) → `GATE-J0` (`qa-bench` + `orchestrator`).
  - `V4`–`V10` (`J1`–`J3`, séquentielles par jalon) : `V4: T06` → `V5: T07 → GATE-J1` → `V6: T08` → `V7: T09` → `V8: T10 → GATE-J2` → `V9: T11` → `V10: T12 → GATE-J3`. Au sein de `V9` (`T11`), `cuda-eng` (`engines/cuda/`), `cpu-flint` (`engines/cpu-flint/`) et `colab-ops` (`internal/colab/export.go`) préparent leurs dossiers disjoints en parallèle avant l'intégration séquentielle, la passe *Grader* vierge et la validation GPU réelle (`qa-bench`).

- **Mode B — Isolation par `git worktree` / `workspace: "share"`** :
  - `T02` et `T03` tournent entièrement en parallèle (y compris `cmd_verify.go` vs `cmd_colab.go`, sans toucher `internal/arch_test.go` ; la fusion des 3 fichiers de jonction IA s'effectue séquentiellement lors de l'intégration sur la branche cible).
  - `T04` peut démarrer dès que `T02` est intégré (recouvrement avec la fin de `T03` ; étape 4 de `scripts/check-wsl.sh` en `SKIP` transitoire *uniquement* avant fusion de `T03`, puis **HARD** dès `T05`/`GATE-J0`).
  - Recouvrement local **0 CU uniquement** (*two-way doors*) autorisé dans des worktrees isolés sur fichiers disjoints dès que les bloqueurs techniques sont intégrés : développement natif `engines/cuda/` de `T06` (après `T02`+`T04`), noyaux NTT `primes_ntt.cuh`/`ntt_2p64.cu` de `T08` (après `T06`), et préparations de `T11` sur `engines/cpu-flint/` (après `T04`), `engines/cuda/` (après `T09`) et `internal/colab/export.go` (après `T05`+`T07`). **La fusion sur la branche principale et toute exécution GPU Colab (*one-way doors*, `IA-R4`) restent strictement bloquées derrière la passe *Grader* vierge (`IA-R3`) et `GATE-J0`, `GATE-J1`, `GATE-J2`.**

### 1.3 Diagramme DAG des vagues et barrières (`J0`–`J3`)

```mermaid
flowchart TD
    T01["T01 (go-core + orchestrator | Grader qa-bench): Socle, gates, CLI, invariants_test, feature_map, fibaccel-verify, ADR-0001"]
    T02["T02 (go-core | Grader qa-bench): FIBC v1, oracle 64b, protocole JSONL, contracts et verify"]
    T03["T03 (colab-ops | Grader qa-bench): Adaptateur WSL colab, SessionGuard, doctor et skill Antigravity"]
    T04["T04 (cpu-flint | Grader qa-bench): Moteur C17 cpu-flint FLINT 3.6.0 AVX2 et check-wsl.sh"]
    T05["T05 (colab-ops + qa-bench + orchestrator): Runner bench, deploy SSH, Colab CPU High-RAM et audit J0"]
    GJ0["GATE-J0 (qa-bench + orchestrator): check.ps1, check-wsl, invariants, fibaccel-verify, doctor, smoke, ADR-0001 Accepted"]

    T06["T06 (cuda-eng + go-core | Grader qa-bench): Moteur GPU cuda-cufft FP64, SignedCarryOp, maxROE et auto -> cuda-cufft"]
    T07["T07 (colab-ops + go-core + qa-bench | Grader orchestrator): --remote-build et banc cuda-cufft A100/H100 (audit J1)"]
    GJ1["GATE-J1 (qa-bench + orchestrator): Parité SHA-256 GPU 1e8, certificats 1e9-1e10, fibaccel-verify et 0 orphelin"]

    T08["T08 (cuda-eng | Grader qa-bench): Noyaux CUDA NTT 2 premiers 64 bits p1/p2 et fatbinary"]
    T09["T09 (cuda-eng + go-core | Grader qa-bench): CRT uint128, CarryOp CUB, VRAM 2 tampons et auto -> cuda-ntt"]
    T10["T10 (qa-bench + cuda-eng + orchestrator): Banc comparatif A100/G4/H100 (audit J2) et ADR-0002 (one-way)"]
    GJ2["GATE-J2 (qa-bench + orchestrator): Concordance croisée moteurs, revue factuelle J2/ADR-0002 et 0 orphelin"]

    T11["T11 (cuda-eng + cpu-flint + colab-ops + qa-bench): VRAM in-place 1e11+, mpn 64b et export streamé"]
    T12["T12 (orchestrator + qa-bench): Audit J3, README/CONTEXT consolidés, ADR-0003 (one-way) et non-régression FibGo"]
    GJ3["GATE-J3 (qa-bench + orchestrator): Gates locaux/WSL, invariants, fibaccel-verify, FibGo intact et revue diff vierge"]

    T01 --> T02
    T01 --> T03
    T02 --> T04
    T03 --> T05
    T04 --> T05
    T05 --> GJ0

    GJ0 --> T06
    T06 --> T07
    T07 --> GJ1

    GJ1 --> T08
    T08 --> T09
    T09 --> T10
    T10 --> GJ2

    GJ2 --> T11
    T11 --> T12
    T12 --> GJ3
```

> **Légende DAG** : les arêtes `T* → T*` traduisent les dépendances techniques minimales (en Mode A, `T04` attend aussi `T03` ; les bloqueurs techniques `T07 → T09` et `T07 → T11` de `PRD.md` § 9 sont transitivement garantis via `GATE-J1` / `GATE-J2`) ; chaque transition sortante d'un ticket inclut son dossier de preuve (`IA-R1`), le rejeu compilé `fibaccel-verify` (`IA-R2`) et la passe *Grader* à contexte vierge (`IA-R3`) ; les arêtes `GJ* → T*` matérialisent les barrières *one-way* (`IA-R4`) de fusion sur la branche principale et d'exécution GPU Colab (recouvrement local 0 CU permis en Mode B selon § 1.2).

### 1.4 Graphe d'imports autorisés (`FibAccel/internal/arch_test.go`)

Calqué sur [`../FibGo/internal/arch_test.go`](../FibGo/internal/arch_test.go), `FibAccel/internal/arch_test.go` inspecte `go list -f "{{.ImportPath}}{{range .Imports}} {{.}}{{end}}" github.com/agbruneau/Fibonacci/FibAccel/...` et impose une **liste blanche exacte** : **9 paquets, 9 arêtes d'import internes, 3 feuilles pures (`colab`, `fibc`, `oracle`), 2 paquets `*_test.go`-only (`internal`, `contracts`), zéro cycle**.

> **Précision `go list` et intégration `IA-R5`** : comme `"internal": nil` et `"test/e2e": nil` dans `FibGo/internal/arch_test.go`, `go list ./...` énumère les dossiers ne contenant que des fichiers `*_test.go` avec 0 import de production. Le nouveau fichier `internal/invariants_test.go` (`IA-R5`) réside dans le paquet `internal` existant (`*_test.go`-only), et `contracts/feature_map.md` (`IA-R2`) est un document Markdown dans `contracts/` : **zéro nouveau paquet Go et zéro nouvelle arête d'import interne** — la bijection stricte **9 paquets / 9 arêtes** demeure rigoureusement intacte.

| Paquet (relatif à `github.com/agbruneau/Fibonacci/FibAccel/`) | Imports internes autorisés (`allowedImports`) | Arêtes | Ticket créateur | Rôle architectural |
|---|---|---|---|---|
| `cmd/fibaccel` | `internal/cli` | 1 | `T01` (gelé ensuite) | Point d'entrée mince (signaux OS, `os.Exit`) |
| `contracts` | *(aucun — `nil`)* | 0 | `T01` / `T02` | Harnais contrat binaire (`cli_contract_test.go`), carte d'usage (`feature_map.md`) et vecteurs dorés (`fibc_vectors_test.go`) |
| `internal` | *(aucun — `nil`)* | 0 | `T01` | Gardes mécanisées uniquement (`arch_test.go` + `invariants_test.go`) |
| `internal/cli` | `internal/bench`, `internal/colab`, `internal/fibc`, `internal/oracle`, `internal/protocol` | 5 | `T01` (câblage `T02`–`T05`) | Façade CLI manuelle, sous-commandes, mapping codes `0/2/3/4/5`, rendu LF/JSON |
| `internal/bench` | `internal/colab`, `internal/protocol` | 2 | `T05` | Campagnes en série sur session chaude, statistiques `min/median/p95/max`, delta CU |
| `internal/protocol` | `internal/oracle` | 1 | `T02` | Machine à états JSONL *commit-then-challenge* (`< 2 Ko`) agnostique du transport |
| `internal/colab` | *(aucun — `nil`)* | 0 | `T03` | Feuille pure : WSL `google-colab-cli`, `CommandRunner`, `SessionGuard`, `doctor`, `deploy`, `export` |
| `internal/oracle` | *(aucun — `nil`)* | 0 | `T02` | Feuille pure : `FastDoublingModPairUint64` (0 alloc), Binet `big.Float`, 36 `FORBIDDEN_PRIMES`, `FibGoAdapter` |
| `internal/fibc` | *(aucun — `nil`)* | 0 | `T02` | Feuille pure : codec `"FIBC"` v1, SHA-256 canonique, détection/seam `zstd` RFC 8878 |
| **Total** | **9 paquets · 3 feuilles pures (`colab`, `fibc`, `oracle`)** | **9 arêtes** | `T01` → `T05` | **DAG strict à 5 niveaux (profondeur max 4 arêtes), zéro cycle, zéro import inverse vers `cli`** |

**Invariants d'API et verrouillage en 2 temps** :
1. **Invariant `protocol.Config` (`ADR-0001 D1`)** : `protocol.Config` accepte uniquement des types primitifs (`FibGoBin string`, `NoFibGo bool`, etc.) et **n'expose jamais de type `oracle.*`** dans ses signatures exportées, afin que `internal/bench` n'ait jamais à importer `internal/oracle`. Symétriquement, `internal/colab` n'importe jamais `internal/protocol` (il expose des flux `io.Reader`/`io.WriteCloser` raccordés par `cli` et `bench`).
2. **Temps 1 (`T01`–`T04`)** : `allowedImports` déclare déjà les 9 paquets et 9 arêtes ; `TestArchitectureLayering` active immédiatement les deux règles **directes** (tout paquet absent de `allowedImports` ou tout import non listé échoue). `T02` et `T03` travaillent en parallèle sans éditer `internal/arch_test.go`.
3. **Temps 2 (`T05` → `GATE-J3`)** : dès que `internal/bench` est créé et câblé en `T05`, `T05` active les deux boucles **inverses** (identiques aux lignes 103–113 de `FibGo/internal/arch_test.go`) : tout paquet ou toute arête listé dans `allowedImports` mais absent de `go list` échoue. La bijection stricte **9 paquets / 9 arêtes** reste verrouillée jusqu'à `GATE-J3`.

```go
const modulePath = "github.com/agbruneau/Fibonacci/FibAccel/"

var allowedImports = map[string][]string{
	"cmd/fibaccel": {"internal/cli"},
	"contracts":    nil,
	"internal":     nil,
	"internal/bench": {
		"internal/colab",
		"internal/protocol",
	},
	"internal/cli": {
		"internal/bench",
		"internal/colab",
		"internal/fibc",
		"internal/oracle",
		"internal/protocol",
	},
	"internal/colab":    nil,
	"internal/fibc":     nil,
	"internal/oracle":   nil,
	"internal/protocol": {"internal/oracle"},
}
```

---

## 2. Décisions pré-arbitrées et règles d'arbitrage ADR (`ADR-0001` à `ADR-0003`)

Tous les ADR suivent le gabarit [`../FibGo/docs/adr/0000-template.md`](../FibGo/docs/adr/0000-template.md) (`Status`, `Date`, `Deciders`, `Context source`, `Context`, `Decision`, `Consequences`, `Alternatives Considered`, `References`) et sont rédigés en français canadien. Le passage en statut *Accepted* (ou toute dérogation ultérieure) de chaque ADR constitue une **porte à sens unique architecturale (*one-way door*, `IA-R4`)** exigeant une revue factuelle à contexte vierge (`IA-R3`) et une validation humaine explicite.

### 2.1 Décisions pré-arbitrées `ADR-0001` (`docs/adr/0001-architecture.md`, `D1` à `D13`)

Créé en `T01` en statut *Proposed*, mis à jour en `T05` avec les verdicts `EXT-01`–`EXT-04`, puis passé en statut *Accepted* (commit propre, *one-way door* `IA-R4` après revue vierge `IA-R3`) à `GATE-J0`.

| # | Sujet d'architecture | Arbitrage pré-validé pour exécution autonome | Tickets impactés |
|---|---|---|---|
| **D1** | Module Go, 0 dep tierce, graphe d'imports et invariant `protocol.Config` | `module github.com/agbruneau/Fibonacci/FibAccel`, `go 1.26` (sans `toolchain` ni `tool`), stdlib seule. Graphe de **9 paquets / 9 arêtes** dans `internal/arch_test.go` (garde directe `T01`, bijection stricte `T05` ; `internal/invariants_test.go` réside dans le paquet `internal` existant `*_test.go`-only, sans ajouter ni paquet ni arête). `protocol.Config` n'expose aucun type `oracle.*` ; `colab` n'importe pas `protocol`. Les paquets bas niveau exposent des erreurs sentinelles typées ; seul `internal/cli` mappe `errors.Is`/`errors.As` vers `{0, 2, 3, 4, 5}`. | `T01`–`T05` |
| **D2** | Résolution de `--engine auto`, validations CLI sur moteur effectif et cas limites | Résolution centralisée dans `internal/cli/parse.go` : `auto` résout à `cpu-flint` si `--target local` ou `--accelerator cpu`. Sur accélérateur GPU (`T4\|L4\|A100\|G4\|H100`) : en `J0` (avant `T06`), refus pré-vol code `4` (0 CU, moteur GPU non livré) ; en `J1` (`T06`–`T08`, bascule en `T06`), `auto` résout à `cuda-cufft` (garde pré-vol FP64 code `2` sur `T4\|L4\|G4` sans `--allow-slow-fp64`) ; dès `T09` (`J2`), `auto` résout à `cuda-ntt`. Toutes les contraintes d'options portent sur le **moteur effectif** : `--remote-build` interdit sur `--target local` ou moteur effectif `cpu-flint` (code `2`) ; `--colab-config PATH` interdit avec `--target local` (code `2`) ; `--fibgo-bin` interdit avec `--no-fibgo` (code `2`) ; `--high-mem` sur `L4` émet un avertissement sur `stderr` puis est ignoré (`PRD.md` § 5.2) ; `--target local --engine cuda-{cufft,ntt}` est autorisé (exécute `build/fib_cuda` local ou code `4` si absent) ; `-q`/`--quiet` est accepté sur les 4 sous-commandes ; `--version`/`-V` exige arité 1 (sinon code `2`), `--help`/`-h` est prioritaire au 1er argument ou après sous-commande valide (`fibaccel colab badaction --help` → `0`, mais `fibaccel --bogus --help` et `fibaccel <invalide> --help` → `2`) ; `--timeout > 0` (sous `bench`, couvre aussi `colab new` + `deploy`), `--warmup >= 0`, `--runs >= 1` ; chemins normalisés (`filepath.Clean`/`Abs`) pour `--export-bin` vs `--export-dec` ; `verify` sur fichier absent/répertoire/inaccessible → code `2` (E/S lecture → `4`), `verify --parity` avec `--no-fibgo` ou `n > 10^8` → code `2` ; `colab stop-all` refus TTY `n`/EOF → code `0` (`stopped: []`) ; sur code `4`, `colab doctor` (`checks`) et `colab stop-all` (`remaining` non vide) font exception explicite à `stdout` vide. | `T01`, `T02`, `T03`, `T05`, `T06`, `T07`, `T09` |
| **D3** | Source unique `scripts/tools.env` | Format `KEY=VALUE` sans espaces ni guillemets (compatible `Makefile` `include`, bash `.`, regex PowerShell 5.1). Bloc Go (`T01`, repris de `FibGo/scripts/tools.env`) : `GOLANGCI_LINT=github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0`, `GOVULNCHECK=golang.org/x/vuln/cmd/govulncheck@v1.7.0`. Bloc natif (`T04`, vérifié par SHA-256) : `GMP_VERSION=6.3.0`, `GMP_SHA256`, `MPFR_VERSION`, `MPFR_SHA256`, `FLINT_VERSION=3.6.0`, `FLINT_SHA256`. | `T01`, `T04` |
| **D4** | Résolution locale `--fibgo-bin` et repli `$TMP_DIR/fibcalc` | `fibcalc` s'exécute **toujours en local** (jamais sur VM Colab). Défaut : `<racine FibAccel>/../FibGo/fibcalc(.exe)`, `<racine FibAccel>` étant le parent de `build/` contenant `fibaccel` (`os.Executable()` + `filepath.EvalSymlinks`). Introuvable sans `--no-fibgo` → **code `4`** (0 CU) nommant `--fibgo-bin` et `--no-fibgo`. Invocation par drapeaux nommés uniquement (`-n <N> -last-digits 18 -q -machine` ; `-n <N> -algo fast -q -machine` pour `verify --parity`). Dans `scripts/check-wsl.sh` et `scripts/check-colab-smoke.sh`, si `../FibGo/fibcalc` est absent sur disque (gitignored), compiler en lecture seule via `go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc` et passer `--fibgo-bin "$TMP_DIR/fibcalc"`. | `T01`, `T02`, `T04`, `T05` |
| **D5** | `ln` / `exp` en `big.Float` et intervalles dans `internal/oracle` | `math/big` n'offrant ni `Log` ni `Exp`, `internal/oracle` implémente `bigFloatLn` ($x = m \cdot 2^e$, $m \in [\sqrt{2}/2, \sqrt{2}]$, série en $t=(m-1)/(m+1)$) et `bigFloatExp` ($x = k\ln 2 + r$, $\lvert r \rvert \le \frac{\ln 2}{2}$, Taylor + mise au carré) sur précision initiale **320 bits** avec encadrement dirigé `[lo, hi]`. Exact en entiers pour `n < 100` ; pour `n >= 100`, Binet avec doublement `320 → 640 → 1280 → 2560 → 4096` bits si un bord entier est chevauché ; au-delà de `4 096` bits → `oracle.ErrPrecisionExhausted` (**code `4`**). | `T02` |
| **D6** | Échantillonnage par rejet, non-tautologie, modèle de menace et codes workers | 8 premiers tirés dans `[2^62, 2^63)` hors des 36 `FORBIDDEN_PRIMES` par **échantillonnage par rejet** (`crypto/rand` + `big.Int.ProbablyPrime(0)`). Borne **2 048 o/ligne** `\n` compris ; validation Go explicite de **présence de chaque champ requis** (en plus de `DisallowUnknownFields()`) ; entiers `> 2^53` encodés en chaînes décimales ASCII. **Non-tautologie** : le worker réduit les mêmes tampons de limbs que `sha256` et `mod10e18` + vérifie la primalité des 8 défis par Miller–Rabin 64 bits (7 bases Sinclair 2011). **Modèle de menace** (`PRD.md` § 4.2) : détecte les fautes accidentelles (matériel, FP64, retenue, transport) à `P_miss <= 1,60 × 10^-72` à `10^10` et `0` sur bit isolé ; ne protège pas contre un worker malveillant (le contrôle indépendant passe par `fibaccel verify` sur export). **Mapping codes worker** : `0 + PROOF` → `0`, `2` (`CHALLENGE` invalide) → `3`, `3` → `3`, `4` → `4`, JSONL invalide / champ manquant / octets parasites → `3`, tout autre code (`1`, `127`, crash, signal) → `4`, timeout/annulation → `5`. | `T02`, `T04`, `T06`, `T09` |
| **D7** | Décompression `.fibc.zst` sous contrainte 0 dépendance Go | `internal/fibc` détecte l'en-tête RFC 8878 (`28 B5 2F FD`, `0xFD2FB528` LE) et expose un seam `ZstdDecompressor`. Implémentation par défaut (0 dep `go.mod`) : invoque `zstd -dc`, avec repli sur `build/fib_flint --decompress-zstd` (contrat E/S : `stdin` → `stdout`, mutuellement exclusif avec `--n`, lié à `libzstd`, vérifie xxHash64 et sort code `3` sur cadre tronqué ou corrompu) **uniquement sur `exec.ErrNotFound`** ; si aucun outil n'est présent (ex. Windows natif sans `zstd.exe` sur `PATH`), sortie propre en **code `4`** (`ExitInfra`). Tout flux `.zst` tronqué ou somme xxHash64 invalide retourne `fibc.ErrInvalidFormat` (**code `3`**, sans repli). SHA-256 toujours calculé sur le flux `"FIBC"` v1 décompressé. | `T02`, `T04`, `T11` |
| **D8** | `SessionGuard`, discipline WSL `google-colab-cli`, signe `cu_delta`, `--json` et `bench` | Pré-vol 0 CU avant `colab new`. **`SessionGuard` est armé avec `<name>` avant d'appeler `colab --auth=adc new -s <name>`** (pour toute session que `fibaccel` s'apprête à créer, jamais une `--session NAME` préexistante réutilisée ni `--keep`), protège `Close()` par `sync.Once`, tolère proprement « session inexistante » si la VM n'a jamais été créée, et exécute `colab --auth=adc stop -s <name>` sous `context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)`. Toujours `--auth=adc` **avant** la sous-commande ; pilotage de `colab ssh` via `--timeout` Go et `COLAB_CLI_REQUEST_TIMEOUT` pour le provisioning HTTP (**ne jamais passer `--timeout 0` à `colab ssh`** ; `--timeout 0` ou entier positif, à valider en `EXT-02`, réservé à `colab exec`/`run`) ; `</dev/null` sur les commandes `colab --auth=adc ssh` sans `stdin` utile ; `--yes` obligatoire hors TTY pour `colab stop-all` (sinon code `2`). **Signe `cu_delta` et valeurs locales `--json`** : toujours **`cu_delta >= 0`** (`0` en local ; `cu_before`/`cu_after`: `null` en local ; `accelerator`: `"local"` en local ; `fibgo_cross_check`/`parity_ok`: `true\|null`). **Stats & format `bench --out PATH`** : `median` (moyenne des 2 centraux si `R` pair), `p95` *nearest-rank* `sorted[ceil(0.95*R)-1]` ; texte d'audit structuré déterministe (aligné sur `FibGo/docs/audits/`, ou JSON avec `--json`). | `T03`, `T05`, `T07`, `T10`, `T11` |
| **D9** | `cpu-flint` : zéro `fmpz_fib_ui`/`mpz_t`, GMP `--enable-fat`, `-fPIC`, règle `k=7`, garde RAM et `radix` | Interdiction absolue de `fmpz_fib_ui` et de `mpz_t`/`fmpz_t` (gardée mécaniquement par `internal/invariants_test.go` et `nm` dès `T04`). Tampons `mp_ptr` indexés par `mp_size_t` 64 bits, Takahashi 2 carrés via `flint_mpn_sqr`. **Portabilité CPUID & PIE** : prérequis WSL incluant `xz-utils` (`gmp-6.3.0.tar.xz`) ; compiler GMP 6.3.0 avec `--enable-fat --with-pic` et passer `--with-pic` + `CFLAGS="-O3 -march=haswell -mavx2 -mfma -fPIC"` à MPFR et FLINT 3.6.0 (`--enable-avx2`) pour éviter tout `SIGILL` entre Arrow Lake local et Xeon Colab ainsi que tout échec PIE `R_X86_64_PC32` sous `gcc-13` Ubuntu 24.04. `--threads 0` : plus grande puissance de 2 `<= min(nproc, 8)` (`T = 8` sur Colab 8 vCPUs), bascule `T = 7` dans `bn ∈ (144 789 875, 613 493 872]` si `MemAvailable` couvre `np = 7` mais pas `np = 8`. Garde pré-allocation `V_ram <= 0,90 * MemAvailable` (facteur initial `10,5 * S`, calibré en `T04`/`T05`) → code `4`. `--export-dec` convertit depuis les limbs `mpn` via `<flint/radix.h>` (`radix_init(rad, 10, 19)`). | `T04`, `T05`, `T11` |
| **D10** | Atomicité post-`PROOF` des exports et livraison graduée (`T04` local → `T11` Colab) | Aucun fichier final `--export-bin`/`--export-dec` n'est visible avant validation intégrale de `PROOF`. **Séquence worker** (`PRD.md` § 4.2/§ 5.2) : `compute → COMMIT → CHALLENGE → PROOF + fflush → écriture <tmp> → exit 0` (évite notamment la conversion `--export-dec` 15–35× plus lente avant validation). L'orchestrateur valide `PROOF` d'abord (tue le worker et supprime `<tmp>` sur échec), puis attend `exit 0`. En `--target local` (`T04`) : `os.Rename` atomique du temporaire du même répertoire vers `PATH`. En `--target colab` : livré en **`T11`** (`internal/colab/export.go`) via streaming brut `colab --auth=adc ssh -s <name> -- cat <tmp> </dev/null` vers un temporaire local renommé atomiquement, suivi d'un `defer rm -f <tmp> </dev/null` distant sous **`context.WithoutCancel`** (essentiel sur `--keep`/session réutilisée ; avant `T11`, `--target colab --export-*` retourne `ExitInfra` explicite). | `T04`, `T05`, `T06`, `T11` |
| **D11** | `colab-mcp` Windows natif, confidentialité `mcp_config.json` et portée Antigravity | `colab-mcp` tourne uniquement côté Windows natif (`uvx git+https://github.com/googlecolab/colab-mcp`), fusionné dans la seule clé `mcpServers.colab-mcp` (`command` + `args`, sans `"timeout"` ni `"timeoutSeconds"`) de `%USERPROFILE%\.gemini\config\mcp_config.json` (résolu via `os.UserHomeDir()`, ex. `C:\Users\agbru\.gemini\config\mcp_config.json`). Les deux skills projet (`FibAccel/.agents/skills/fibaccel-verify/SKILL.md` dès `T01` et `FibAccel/.agents/skills/colab-operator/SKILL.md` en `T03`) sont versionnés en UTF-8 sans BOM + LF, avec copie globale `%USERPROFILE%\.gemini\config\skills\colab-operator\SKILL.md`, **sans jamais créer `Fibonacci/.agents/skills.json`** (vérifié mécaniquement par `internal/invariants_test.go`). `colab doctor --check-mcp` inspecte uniquement `mcpServers.colab-mcp` sans lire ni afficher aucun autre serveur/secret ; hors Windows (`runtime.GOOS != "windows"`), résout le profil Windows via `cmd.exe`/`wslpath` + `uvx.exe` ou signale explicitement d'exécuter `build/fibaccel.exe colab doctor --check-mcp` côté Windows sans jamais lire `/home/<user>`. | `T01`, `T03` |
| **D12** | Exclusion des TPU du chemin critique, `README.md` unique en `T12` et gouvernance CU | Les TPU Colab (`v5e-1`/`v6e-1`) restent hors chemin critique (`tpu-exp/` exclu des portes `check*`, régime exploratoire proportionné aux enjeux `IA-R4`). `FibAccel/README.md` est créé une seule fois en `T12` avec chiffres exclusivement mesurés (recoupés en contexte vierge `IA-R3`). Budget CU gouverné par plafonds jalons (`0,50 / 5,00 / 12,00 / 7,50`, somme `25,00 CU`), alerte `25,00 CU` et arrêt dur `30,00 CU`, avec `--remote-build` autorisé si `nvcc` 13.0 manque en WSL. | `T01`–`T12` |
| **D13** | **Gouvernance de vérification IA (`IA-R1`–`IA-R5`), `invariants_test.go`, `feature_map.md`, `fibaccel-verify` et boucle *Correction → Check*** | Opérationnalise `PRD.md` § 5.6, § 7.4 et § 8.1 : (1) **`IA-R1`** dossier de preuve exécutable exigé pour chaque ticket/gate ; (2) **`IA-R2`** parcours utilisateur compilé consigné dans `contracts/feature_map.md` et rejoué via le skill persistant `.agents/skills/fibaccel-verify/SKILL.md` (créés en `T01`, enrichis en `T02`–`T12`) ; (3) **`IA-R3`** séparation stricte *Builder ≠ Grader* à contexte vierge (+ passe inter-modèles recommandée sur tickets mathématiques/CUDA critiques), les juges LLM auditant tests/code/diffs/rapports sans jamais remplacer les oracles mathématiques exacts ; (4) **`IA-R4`** matrice *One-Way Doors* vs *Two-Way Doors* (§ 5.3) avec *hard blocks* et approbations humaines ciblées ; (5) **`IA-R5`** mécanisation des invariants en Go stdlib dans `internal/invariants_test.go` (paquet `internal`, 0 nouvelle arête), conversion obligatoire en session fraîche de chaque correction en contrôle `PASS/FAIL` validé **rouge → vert**, bannissement des commentaires d'excuse, `CONTEXT.md` strictement index minimal par jalon (jamais dépotoir de règles en prose), et **plafond anti-*slop*** de 2 itérations consécutives sans nouveau check déterministe avant escalade `Stop / Re-plan`. | `T01`–`T12`, `GATE-J0`–`GATE-J3` |

### 2.2 Règle d'arbitrage déterministe `ADR-0002` (`docs/adr/0002-h100-specialization.md`, `T10`)

**Objet** : décider si un chantier post-`J3` de spécialisation `H100` (`cuFFTDx` FP64 ou `3×50b` FMA FP64) est justifié face à `cuda-ntt` unifié.
**Gouvernance `IA-R3` / `IA-R4`** : `ADR-0002` est une **porte à sens unique architecturale (*one-way door*, `IA-R4`)**. Avant passage en statut *Accepted* (ou *Proposed* différé), une **revue factuelle à contexte vierge (`IA-R3`)** recoupe chaque grandeur mesurée et la clause déclenchée de la partition 1 → 4 contre les captures brutes de `docs/audits/j2-cuda-ntt-compare.md`, suivie d'une approbation humaine explicite.
**Grandeurs mesurées en `T10`** (médiane sur `runs = 5`, `warmup = 1`, session chaude unique `H100`) :
- `T_ntt(GPU, N)` : médiane `compute_ms` de `cuda-ntt` pour `GPU ∈ {A100, G4, H100}`, `N ∈ {10^9, 10^10}`.
- `T_fft(H100, N)` : médiane `compute_ms` de `cuda-cufft` sur `H100` (`maxROE < 0,40`).
- `R_H100(N) = T_ntt(H100, N) / T_fft(H100, N)`.
- `Cost_CU(GPU, 10^10) = (wall_ms_median / 3_600_000) * CU_per_hour_real`.

**Partition logique fermée (évaluée strictement dans l'ordre 1 → 2 → 3 → 4)** :

| Priorité | Condition mesurée exacte | Verdict `ADR-0002` | Action et portée |
|---|---|---|---|
| **1 — Absence `H100`** | `H100` indisponible durant tout le créneau `T10` (`HTTP 412`/`429` documenté après 2 essais espacés) | **Statut `Proposed` (différé)** : `cuda-ntt` conservé comme unique moteur GPU par défaut | Consigner codes HTTP et mesures `A100`/`G4` ; ne bloque ni `GATE-J2` ni `J3`. |
| **2 — Rejet net (Option A)** | `R_H100(10^10) <= 1,25` **OU** (`T_ntt(G4, 10^10) <= 1,15 * T_fft(H100, 10^10)` **ET** `Cost_CU(G4, 10^10) < 0,60 * Cost_CU(H100, 10^10)`) | **Statut `Accepted` — Option A : pas de spécialisation `H100`** | Zéro 4e moteur ; maintenance concentrée sur `cuda-ntt` (`sm_75..sm_120`, exactitude déterministe, `1,4847e11..2,227e11`). |
| **3 — Chantier futur `J4` (Option B)** | **Toutes** vraies simultanément : (a) `R_H100(10^10) > 1,54` *(implique gain `> 35 %` sur `H100`)* **ET** `R_H100(10^9) > 1,35` ; (b) `T_fft(H100, 10^10) <= 0,75 * T_ntt(G4, 10^10)` *(ou `G4` indisponible)* | **Statut `Accepted` — Option B : recommander un chantier `J4` hors périmètre `J0`–`J3`** | Préférer `3×50b` FMA FP64 si exactitude déterministe + `n >= 10^11` requis ; sinon `cuFFTDx` FP64 + `maxROE` (jusqu'à `~2,17 × 10^10` en `N_fft = 2^30` sous `W_carry` non tuilé, ou `~4,0 × 10^10` à `N_fft = 2^31` avec `SignedCarryOp` tuilé / *in-place*). **Aucune implémentation avant clôture `J3`** (`PRD.md` § 10). |
| **4 — Zone intermédiaire (Option C)** | **`Sinon`** *(tous les autres cas après 1 → 2 → 3)* | **Statut `Accepted` — Option C : statu quo outillé** (`cuda-ntt` par défaut ; `--engine cuda-cufft` explicite sur `H100` pour `n <= ~2,17 × 10^10` en `N_fft = 2^30` sous `W_carry` non tuilé, ou `<= ~4,0 × 10^10` à `N_fft = 2^31` si `workSize < 15,8 GiB` ou `SignedCarryOp` tuilé) | Documenter le compromis latence vs déterminisme/capacité dans `README.md` (`T12`) ; pas de 4e moteur. |

### 2.3 Règle d'arbitrage déterministe `ADR-0003` (`docs/adr/0003-integration-fibgo.md`, `T12`)

**Objet** : statuer sur le maintien strictement autonome de `FibAccel/` ou la spécification d'un adaptateur opt-in post-`J3` côté `FibGo/` (`PRD.md` `A6`).
**Gouvernance `IA-R3` / `IA-R4`** : `ADR-0003` est une **porte à sens unique d'architecture monorepo (*one-way door*, `IA-R4`)** (l'Option 3 est bloquée durement par construction). Avant passage en *Accepted*, `qa-bench` (en contexte vierge vis-à-vis de la rédaction par `orchestrator`, `IA-R3`) vérifie chaque grandeur dans `j0`–`j3` et la preuve de non-régression `../FibGo/`, avant approbation humaine explicite.
**Invariants communs** : le build standard de `FibGo/` reste 100 % autonome (0 dep réseau/CUDA/WSL, **47 arêtes exactes** dans `FibGo/internal/arch_test.go`, couverture `>= 90 %`, codes `0, 1, 2, 3, 4, 130`), et `T12` ne modifie aucun fichier de `FibGo/`.
**Grandeurs mesurées en `J0`–`J3`** : `N_cross_hot` / `N_cross_cold`, `wall_ms_chaud(FibAccel GPU + export FIBC, 10^9)`, et `R_reliability` (taux de succès Colab `J0`–`J3`, avec 0 session orpheline).

**Partition logique fermée (évaluée strictement dans l'ordre 1 → 2 → 3)** :

| Priorité | Conditions objectives vérifiées | Verdict `ADR-0003` | Justification normative |
|---|---|---|---|
| **1 — Rejet systématique (Option 3)** | Intégration directe d'un client Colab/WSL/CUDA dans `FibGo/` (ex. sous un tag `-tags colab` dupliquant `internal/colab`/`protocol`/`SessionGuard`) | **Rejetée par construction** | Duplique la garde anti-fuite CU, couple `FibGo/` à WSL/Colab et compromet les 47 arêtes de `FibGo/internal/arch_test.go` (interdit par `PRD.md` § 10 ; seule la voie du pont sous-processus opt-in `//go:build fibaccel` de l'Option 2 est conforme à `A6`). |
| **2 — Pont sous-processus opt-in post-`J3` (Option 2)** | **Toutes** vraies simultanément : (a) `N_cross_cold < 10^10` et `wall_ms_chaud(FibAccel GPU + export FIBC, 10^9) <= 0,33 * FibGo(10^9)` (gain net `>= 3×` transfert compris) ; (b) `R_reliability >= 95 %` et **0 session orpheline** sur `J0`–`J3` ; (c) le pont projeté (`//go:build fibaccel`) se limite à invoquer le binaire externe `fibaccel` + lire `"FIBC"` v1 (0 dep `go.mod`, 0 code WSL/CUDA dans `FibGo/`, 47 arêtes inchangées sur le build standard) ; (d) besoin utilisateur explicite confirmé pour `10^8 <= n <= 10^9` dans `fibcalc` | **Statut `Accepted` — Option 2 : maintenir `FibAccel/` autonome + spécifier un pont sous-processus opt-in `//go:build fibaccel` (chantier post-`J3`)** | Préserve l'isolation absolue du build standard `FibGo/` tout en offrant une passerelle mince compatible `*big.Int` sur `10^8..10^9`. |
| **3 — Autonomie stricte (Option 1, défaut)** | **`Sinon`** *(dès qu'au moins une des 4 conditions de l'Option 2 n'est pas satisfaite)* | **Statut `Accepted` — Option 1 : maintien strictement autonome de `FibAccel/`** | Frontière la plus propre : `FibGo/` reste l'étalon local pur Go (`n <= 10^9`), `FibAccel/` couvre l'échelle accélérée certifiée `< 2 Ko` (`10^8..10^11+`) et consomme `../FibGo/fibcalc` en lecture seule. |

---

## 3. Matrice de réconciliation, registre `EXT-01`–`EXT-06` et inventaire § 6.1

### 3.1 Vue par objectifs (`O1`–`O5`), critères d'acceptation (`A1`–`A7`) et règles IA (`IA-R1`–`IA-R5`)

| Objectif PRD | Critères d'acceptation | Règles IA clés | Tickets primaires | Tickets de soutien | Gate(s) | Faits `EXT` | Audits / ADR | Preuve vérifiable (*Definition of Good*, `IA-R1`–`IA-R2`) |
|---|---|---|---|---|---|---|---|---|
| **`O1`** Orchestration reproductible sans fuite de CU | `A1`, `A2`, `A7` | `IA-R1`, `IA-R2`, `IA-R4`, `IA-R5` | `T01`, `T03`, `T05` | `T12` | `GATE-J0`, `GATE-J3` | `EXT-02`, `EXT-03`, `EXT-04` | `docs/colab-antigravity-setup.md`, `ADR-0001`, `j0-cpu-flint.md` | `make check` / `check.ps1` verts (0 dep, `>= 90,0 %`, 0 lint/CVE, `invariants_test.go` vert) ; `colab doctor --check-mcp` vert (0 CU) ; `fibaccel-verify` rejoué sur binaire compilé ; `make check-colab-smoke` vert + 0 orphelin + tests `SIGINT`/`SIGTERM` `WithoutCancel`. |
| **`O2`** Étalon CPU AVX2 multithreadé et haute RAM (`cpu-flint`) | `A3`, `A4`, `A6` *(+ `A7`)* | `IA-R1`, `IA-R3`, `IA-R5` | `T04`, `T05`, `T11` | `T12` | `GATE-J0`, `GATE-J3` | `EXT-01`, `EXT-04`, `EXT-06` | `j0-cpu-flint.md`, `j3-scale-record.md` | `build/fib_flint` (FLINT 3.6.0 statique `--enable-avx2` + GMP `--enable-fat`, absence `fmpz_fib_ui`/`mpz_t`/`fmpz_t` dans `engines/cpu-flint/src/` prouvée par `invariants_test.go` + `nm`) certifie `10^9` et `10^10` sur Colab CPU High-RAM (`lscpu`, `free -h`, RSS réel, CU/h réel) ; tests `mp_size_t > 1,98e11` + refus code `4` ; revue factuelle vierge `j0`/`j3`. |
| **`O3`** Accélération GPU (`cuda-cufft`) puis déterminisme (`cuda-ntt`) | `A3`, `A5`, `A6` *(+ `A7`)* | `IA-R1`, `IA-R3`, `IA-R4`, `IA-R5` | `T06`–`T11` | `T12` | `GATE-J1`, `GATE-J2`, `GATE-J3` | `EXT-04`, `EXT-05`, `EXT-06` | `j1-cuda-cufft.md`, `j2-cuda-ntt-compare.md`, `ADR-0002`, `j3-scale-record.md` | `cuda-cufft` (`maxROE < 0,40`, garde `perfRatio > 8`) puis `cuda-ntt` (`p1`/`p2` + CRT + CUB, fatbinary `sm_75..sm_120`) démontrent le croisement dès `10^9`–`10^10`, comparent `A100`/`G4`/`H100`, et certifient `10^11` (jusqu'à `2,227 × 10^11` en `3 · 2^30` sur `G4` 96 Go) ; passe *Grader* vierge + `ADR-0002` *one-way*. |
| **`O4`** Certificat universel `< 2 Ko` et parité bit à bit | `A1`, `A3`, `A7` | `IA-R1`, `IA-R2`, `IA-R3`, `IA-R5` | `T02`, `T04`, `T06`, `T09` | `T05`, `T07`, `T10`, `T11` | `GATE-J0`–`GATE-J3` | `EXT-01`, `EXT-05` | `contracts/fib_*.fibc`, `contracts/feature_map.md`, `j0..j3-*.md` | Parité SHA-256 `"FIBC"` v1 contre `../FibGo/fibcalc` sur `{0, 1, 2, 93, 94, 1000, 10^6, 10^7, 10^8}` + 26 cas `fibonacci_golden.json` ; protocole JSONL `< 2 Ko` (8 défis par rejet, non-tautologie auditée `IA-R3`) validé à `10^9`–`10^11` ; toute faute injectée → code `3`. |
| **`O5`** Intégration `googlecolab` dans Antigravity et échelle `J3` | `A2`, `A6`, `A7` | `IA-R1`, `IA-R2`, `IA-R3`, `IA-R4` | `T03`, `T05`, `T11`, `T12` | `T01`, `T10` | `GATE-J0`, `GATE-J3` | `EXT-02`, `EXT-03`, `EXT-04`, `EXT-06` | `docs/colab-antigravity-setup.md`, `.agents/skills/fibaccel-verify/SKILL.md`, `j3-scale-record.md`, `ADR-0003`, `README.md` | Skills `colab-operator` + `fibaccel-verify` (sans BOM + LF, 0 `skills.json`) et `colab-mcp` Windows natif vérifiés ; certificat `< 2 Ko` à `n = 10^11` + export streamé sans PTY validé par `fibaccel verify --parity` ; `ADR-0003` tranché (*one-way*) ; `README.md` à 0 estimation non sourcée. |

> *Notes* :
> 1. **`A7` — Discipline de vérification IA (`IA-R1`–`IA-R5`, `PRD.md` § 8.3–§ 8.4)** est transversal à `O1`–`O5` : primaire sur `O1`/`O4`/`O5` dès `T01`–`T03` (`internal/invariants_test.go`, `contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md`, séparation *Builder ≠ Grader* et verrouillage *one-way doors*), et soutenu (`A7*`) sur `O2`/`O3` ainsi que sur l'ensemble des tickets `T01`–`T12` et portes `GATE-J0`–`GATE-J3`.
> 2. La colonne `Faits EXT` recense les familles externes directement associées à chaque objectif (voir la répartition exhaustive par ticket en § 3.2–§ 3.3).

### 3.2 Vue complète par ticket (`T01`–`T12`) et par gate (`GATE-J0`–`GATE-J3`)

| Ticket / Gate | Jalon | Objectifs | Critères | Bloqueurs | Faits `EXT` reconfirmés | Vérif. IA (`IA-R1`–`IA-R5`) & *Grader* | Porte(s) de validation | Audit / ADR livrable |
|---|---|---|---|---|---|---|---|---|
| **`T01`** | `J0` | `O1`, `O5`* | `A1`, `A7` | Aucun | — | Socle `invariants_test.go` (`IA-R5`), `feature_map.md` + `fibaccel-verify` (`IA-R2`), preuve (`IA-R1`), *Grader* `qa-bench` (`IA-R3`) | `make check`, `scripts/check.ps1`, `fibaccel-verify` | `docs/adr/0001-architecture.md` (*Proposed*) |
| **`T02`** | `J0` | `O4` | `A1`, `A3`, `A7` | `T01` | — | Anti-tautologie oracle/protocole *Grader* vierge + passe inter-modèles (`IA-R3`), parcours `verify` (`IA-R2`), checks JSONL (`IA-R5`) | `make check`, `scripts/check.ps1`, `verify`, `fibaccel-verify` | `contracts/fib_{0,1,2,10,93,94}.fibc` |
| **`T03`** | `J0` | `O1`, `O5` | `A2`, `A7` | `T01` | `EXT-02`, `EXT-03` | *One-way* ADC/`mcp_config.json` (`IA-R4`), garde secrets & sans BOM `SKILL.md` (`IA-R5`), parcours `colab` (`IA-R2`), *Grader* `qa-bench` (`IA-R3`) | `make check`, `scripts/check.ps1`, `doctor --check-mcp` | `docs/colab-antigravity-setup.md` |
| **`T04`** | `J0` | `O2`, `O4` | `A3`, `A4`, `A7`* | `T02` *(et `T03` en Mode A)* | `EXT-01` | Garde statique 0 `fmpz_fib_ui`/`mpz_t`/`fmpz_t` (`IA-R5`), parcours `run` local (`IA-R2`), *Grader* vierge + inter-modèles (`IA-R3`) | `make check-wsl` + parité `10^8` + `fibaccel-verify` | Preuves parité SHA-256 + calibration RSS |
| **`T05`** | `J0` | `O1`, `O2`, `O4`*, `O5` | `A2`, `A4`, `A7` | `T03`, `T04` | `EXT-01` (RSS), `EXT-02` (pipe non-PTY), `EXT-04` (CPU), `EXT-06` (`cpu-flint`) | *One-way* CU Colab (`IA-R4`), preuve audit J0 (`IA-R1`), revue factuelle vierge `orchestrator` sur `j0` (`IA-R3`), index `CONTEXT.md` `J0→J1` | `make check-wsl`, `make check-colab-smoke`, `fibaccel-verify` | **`docs/audits/j0-cpu-flint.md`** |
| **`GATE-J0`** | `J0` | `O1`, `O2`, `O4`, `O5` | `A1`, `A2`, `A3`(CPU), `A4`, `A7` | `T01`–`T05` | Clôture `EXT-01` (FLINT/RSS), `EXT-02`, `EXT-03`, `EXT-04`/`06` (CPU) | Rejeu complet `fibaccel-verify` (`IA-R2`), `invariants_test.go` (`IA-R5`), *one-way* `ADR-0001` *Accepted* (`IA-R4`) + contrôle `CONTEXT.md` | `check.ps1` + `check-wsl` + `doctor --check-mcp` + `check-colab-smoke` | `j0-cpu-flint.md` + `ADR-0001` (*Accepted*) |
| **`T06`** | `J1` | `O3`, `O4` | `A3`, `A5`, `A7`* | `T02`, `T04` *(fusion après `GATE-J0`)* | `EXT-05` | Anti-tautologie `SignedCarryOp`/`maxROE` *Grader* vierge + inter-modèles (`IA-R3`), parcours `cuda-cufft` (`IA-R2`), check rouge→vert (`IA-R5`) | `make build-cuda`, `make check-wsl`, `fibaccel-verify` | Tests hôte/GPU `cuda-cufft` |
| **`T07`** | `J1` | `O3`, `O4`* | `A3`, `A5`, `A7`* | `T05`, `T06` | `EXT-04` (`A100`/`H100`), `EXT-05`, `EXT-06` (`cufft`) | *One-way* GPU `A100` (`IA-R4`), preuve banc J1 (`IA-R1`), revue factuelle vierge `orchestrator` sur `j1` (`IA-R3`), index `CONTEXT.md` `J1→J2` | `fibaccel bench` `A100` (`cuda-cufft`), `fibaccel-verify` | **`docs/audits/j1-cuda-cufft.md`** |
| **`GATE-J1`** | `J1` | `O3`, `O4` | `A3`(`cufft`), `A5`(`J1`), `A7` | `T06`, `T07` | Clôture `EXT-05`, `EXT-04`/`06` (`cufft`) | Rejeu `fibaccel-verify` (`IA-R2`), `invariants_test.go` (`IA-R5`), 0 orphelin (`IA-R4`), contrôle `CONTEXT.md` | `check.ps1` + `check-wsl` + 0 orphelin | Validation `j1-cuda-cufft.md` |
| **`T08`** | `J2` | `O3` | `A5`, `A7`* | `T06` *(fusion après `GATE-J1`)* | — | Anti-tautologie `p1`/`p2` & NTT *Grader* vierge + inter-modèles (`IA-R3`), preuve `test-ntt` (`IA-R1`), checks `static_assert` (`IA-R5`) | `make build-cuda`, tests NTT | Suite tests NTT `p1`/`p2` |
| **`T09`** | `J2` | `O3`, `O4` | `A3`, `A5`, `A7`* | `T07`, `T08` | — | *One-way* `L4`/`T4` (`IA-R4`), anti-tautologie CRT/CUB *Grader* vierge + inter-modèles (`IA-R3`), parcours `cuda-ntt` (`IA-R2`) | `make check-wsl` + parité `10^8` + cert. `10^9`–`10^10` + `fibaccel-verify` | Parité SHA-256 `cuda-ntt` |
| **`T10`** | `J2` | `O3`, `O4`*, `O5`* | `A3`, `A5`, `A7`* | `T07`, `T09` | `EXT-04` (`G4`/`A100`/`H100`), `EXT-06` (`cuda-ntt`) | *One-way* multi-GPU & `ADR-0002` (`IA-R4`), revue factuelle vierge `orchestrator` sur `j2`/`ADR-0002` (`IA-R3`), index `CONTEXT.md` `J2→J3` | Banc `A100`/`G4`/`H100` + concordance `sha256` | **`j2-cuda-ntt-compare.md`**, **`ADR-0002`** |
| **`GATE-J2`** | `J2` | `O3`, `O4` | `A3`, `A5` (complets), `A7` | `T08`–`T10` | Clôture `EXT-04` (`G4`), `EXT-06` (`ntt` `10^8..10^10`) | Rejeu `fibaccel-verify` (`IA-R2`), validation humaine *one-way* `ADR-0002` (`IA-R4`), contrôle `CONTEXT.md` | `check.ps1` + `check-wsl` + 0 orphelin | Validation `j2-cuda-ntt-compare.md` + `ADR-0002` |
| **`T11`** | `J3` | `O2`, `O3`, `O4`*, `O5` | `A6`, `A7`* | `T07`, `T09` *(fusion/GPU après `GATE-J2`)* | `EXT-01` (`mp_size_t`), `EXT-04` (VRAM 80–96 Go), `EXT-06` (`10^11+`) | *One-way* GPU `G4`/`A100` (`IA-R4`), *Grader* vierge + inter-modèles (`IA-R3`), parcours `10^11` + export streamé (`IA-R2`) | Certificat `10^11` + `3 · 2^30`/`mpn` + `verify --parity` `10^8` + `fibaccel-verify` | Preuves record `10^11+` |
| **`T12`** | `J3` | `O1`*, `O2`*, `O3`*, `O5` | `A1`, `A6`, `A7` | `T10`, `T11` | `EXT-06` *(clôture : 0 estimation dans `README.md`)* | *One-way* `ADR-0003` & `FibGo/` intact (`IA-R4`), revue factuelle vierge croisée `qa-bench`↔`orchestrator` (`IA-R3`), check 0 estimation (`IA-R5`) | `check.ps1` + `check-wsl` + non-régression `../FibGo/` | **`j3-scale-record.md`**, **`ADR-0003`**, **`README.md`** |
| **`GATE-J3`** | `J3` | `O1`–`O5` | `A1`–`A7` (tous) | `T11`, `T12` | 100 % `EXT-01`–`06` archivés et clos | Rejeu complet `fibaccel-verify` (`IA-R2`), `invariants_test.go` (`IA-R5`), revue diff vierge (`IA-R3`), validation humaine `ADR-0003` (`IA-R4`) | `check.ps1` + `check-wsl` + `check-colab-smoke` + `../FibGo` intact | Clôture projet + revue diff finale |

*\* Pour `O*`, ticket de soutien en bijection stricte avec la colonne `Tickets de soutien` de § 3.1 et `PRD.md` § 8.4 ; pour `A7*`, notation opérationnelle désignant la couverture de soutien transverse de `A7` (correspondant à `(+ A7)` dans `PRD.md` § 8.4), clôturée pleinement à chaque `GATE-J*`.*

### 3.3 Registre autonome des 6 familles de faits externes à reconfirmer (`EXT-01`–`EXT-06`)

| ID | Famille externe | Détails exacts à reconfirmer contre les sources / environnements réels | Ticket(s) & Gate | Méthode obligatoire | Parade en cas de divergence |
|---|---|---|---|---|---|
| **`EXT-01`** | **Internes FLINT 3.6.0** | `src/fft_small/mpn_mul.c` (~L1933 `mpn_ctx_best_profile`, `thread_limit = 8`, filtre `np % P->nthreads != 0`, bornes `bn_bound` `np=4..8`, concordance exacte des **33 premiers `< 2^50`** avec `FORBIDDEN_PRIMES`), délégation `src/fmpz/fib_ui.c` → `flint_mpz_fib_ui` (`n >= 184`), signatures `<flint/mpn_extras.h>` et `<flint/radix.h>` (`radix_init`, `radix_set_mpn_need_alloc`, `radix_set_mpn`, `radix_get_str_decimal`, `radix_clear`), calibration du facteur RAM `V_ram ≈ 10,5 · S`. | `T04`, `T05` (`GATE-J0`) ; `T11` (`mp_size_t`, `GATE-J3`) | Inspection directe des sources extraites de FLINT 3.6.0 dans `$HOME/.cache/fibaccel-deps` ; mesure `VmHWM` / `/usr/bin/time -v` en WSL (`10^6..10^8`) puis sur Colab CPU High-RAM (`10^8..10^10`). | Ajuster `--threads 0`, signatures `radix_*` et facteur RAM dans `fib_flint.c` + `ADR-0001` avant `GATE-J0`. |
| **`EXT-02`** | **`google-colab-cli`** | Paquet `uv tool install google-colab-cli`, sous-commandes (`skill`, `whoami`, `sessions`, `status`, `usage`, `test-public-api`, `new`, `ssh`, `exec`/`run`, `stop --all`, `stop -s`), `--auth=adc` avant sous-commande, existence/portée exacte de `--config PATH` (drapeau global vs variable d'env), `--timeout 0` (ou entier positif) sur `exec`/`run` uniquement + `COLAB_CLI_REQUEST_TIMEOUT` (jamais `--timeout 0` sur `colab ssh`), code de sortie de `colab --auth=adc status` à 0 session active, comportement exact de `--high-mem` sur `L4`/`G4`/`H100`, formats réels `whoami`/`sessions` (orphelins `[?]`)/`usage` (sens du solde CU pour `cu_delta >= 0`), en-tête `X-Colab-Ssh-Pubkey` (`ed25519`/`ecdsa`, rejet `ssh-rsa` HTTP 400), `KEYRING_TIMEOUT_SECONDS = 30.0`, 4 scopes ADC, expiration jeton proxy ~1 h (`State.get_session()`), `src/colab_cli/*`, et **vérification que `colab --auth=adc ssh -s <name> -- <cmd>` n'alloue pas de PTY et préserve un flux brut lorsque `stdin` est un tube Go (`StdinPipe`)**. | `T03`, `T05` (`GATE-J0`) | Exécutions 0 CU (`colab --help`, `whoami`, `sessions`, `status`, `usage`, `test-public-api`), lecture des sources installées sous `~/.local/share/uv/tools/google-colab-cli/`, et test pipe binaire/JSONL en `T05`. | Adapter les parseurs, flags et transport dans `internal/colab` + `docs/colab-antigravity-setup.md` (si `colab ssh` force un TTY sur `stdin`, basculer sur `ssh -T` via le proxy ou commande dédiée documentée). |
| **`EXT-03`** | **`colab-mcp` & schéma Antigravity (`agy`)** | `colab-mcp` : Python `>= 3.13` (`pyproject.toml`), outil `open_colab_browser_connection`, `UI_CONNECTION_TIMEOUT = 60.0`, verrou mono-onglet WebSocket `1013 Server is busy` (`websocket_server.py`). Antigravity (`agy`) : `/skills reload`, `agy mcp add` et `timeoutSeconds` (`300`/`180` s, `-1` désactive) sont **confirmés** dans la doc en ligne (`antigravity.google/docs/{mcp,skills,cli/reference}.md`) ; restent à tester sur l'instance locale en `T03` : `agy --help`, `/skills reload` et le rechargement dynamique `notifications/tools/list_changed`. | `T03` (`GATE-J0`) | Sondage `uvx git+https://github.com/googlecolab/colab-mcp` côté Windows natif, `agy --help`, `fibaccel.exe colab doctor --check-mcp` (0 secret affiché), vérification UI *Additional Options (...) > MCP Servers*. | Garder `mcp_config.json` minimal (`command` + `args` seuls) ; consigner les commandes confirmées localement dans `docs/colab-antigravity-setup.md` (nouvelle conversation si rechargement dynamique absent). |
| **`EXT-04`** | **Images VM Colab, RAM hôte, quotas & taux CU/h** | Ubuntu 24.04.x LTS (`libc6` 2.39), paquets préinstallés (`gcc-13`, `cmake`, CUDA 13.0, `libcufft`, `libzstd1`, `libgmp10`, absence `libflint-dev`/`zstd` CLI), matériel réel (`lscpu` `avx2`/`fma`, `free -h` RAM hôte sur CPU High-RAM et GPU, `nvidia-smi`), disponibilité `T4`/`L4`/`A100` 80 Go/`G4` 96 Go/`H100` 80 Go et taux CU/h mesurés via `colab --auth=adc usage`. | `T05` (`GATE-J0`), `T07` (`GATE-J1`), `T10` (`GATE-J2`), `T11` (`GATE-J3`) | Relevés `uname -a`, `ldd --version`, `lscpu`, `free -h`, `nvidia-smi`, `nvcc --version`, `colab usage` avant/après chaque session archivés dans `j0`–`j3`. | Activer `--remote-build` si écart ABI/CUDA ; recalibrer les plafonds CU si écart `> +25 %` ; appliquer le plan de repli GPU (§ 5.3). |
| **`EXT-05`** | **CUDA 13.0, ratios FP64 & limites `cuFFT` 1D** | Retrait de `cudaDeviceProp::singleToDoublePrecisionPerfRatio` en CUDA 13.0 au profit de `cudaDeviceGetAttribute(&perfRatio, cudaDevAttrSingleToDoublePrecisionPerfRatio, dev)`, valeurs réelles `perfRatio` (`A100`/`H100` = 2, `T4` = 32, `L4`/`G4` = 64), compatibilité fatbinary `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90`, signatures et limites `cufftGetSizeMany64`/`cufftMakePlanMany64` 1D jusqu'à `N_fft = 2^31` (dont `workSize` effectif). | `T06`, `T07` (`GATE-J1`) | Compilation `nvcc` 13.0 (WSL ou `--remote-build`), inspection `<cuda_runtime.h>` / `<cufft.h>`, relevés réels `perfRatio` et `workSize` archivés dans `j1-cuda-cufft.md`. | Adapter `#if CUDART_VERSION` ou `--remote-build` (`-arch=native`) si toolkit WSL `< 13.0` ; ajuster `V_alloc,cufft` si `workSize` excède l'estimation. |
| **`EXT-06`** | **Latences CPU Colab & GPU CUDA (§ 3.5)** | Toutes les latences du § 3.5 du PRD sont des **estimations analytiques**, à remplacer intégralement par des médianes/p95 mesurées (`warmup >= 1`, `runs >= 5`, `compute_ms` pur, `wall_ms` chaud et froid) sur `10^8..10^10` puis `10^11+`. | `T05`, `T07`, `T10`, `T11`, `T12` (`GATE-J0`–`GATE-J3`) | Campagnes séquentielles sur session chaude via `fibaccel bench --out ...` et mesures `10^11+` archivées dans `j0`, `j1`, `j2`, `j3`. | Aucune estimation du § 3.5 dans `README.md` (`T12`) ; `ADR-0002` et `ADR-0003` tranchés exclusivement sur mesures réelles. |

> **Remplacement natif des 71 constantes mathématiques (ex-`verify_prd_constants.py`) et règle `IA-R5` sur `EXT-01`–`EXT-06`** :
> - **Go (`T02`, exécuté à chaque `make check` / `scripts/check.ps1`)** : 6 vecteurs dorés `"FIBC"` v1 (`n = 0, 1, 2, 10, 93, 94`), table `SMALL_FIB[94]` et préfixe `uint64`, 36 `FORBIDDEN_PRIMES`, échantillonnage par rejet `[2^62, 2^63)`, `top18_digits` et `bitlen` sur `n = 0..190`, 26 cas `fibonacci_golden.json` et table `10^6..10^12`.
> - **C (`T04`, `make check-wsl`)** : parité SHA-256 contre `FibGo`, Miller–Rabin déterministe 7 bases, `R64 = 2^64 mod 10^18`, bornes `mp_size_t`.
> - **CUDA (`T06`, `T08`, `T09`, `make check-wsl` / `make build-cuda`)** : table `b(N_fft)`, `SignedCarryOp` (`0x24`, 19 683 triplets, `N_ext = N_fft + 6`), `p1`/`p2`, `g1=7`/`g2=10`, `ω_{2^31}`/`ω_{2^32}`/`ω_{2^34}`, inverses CRT (`0x55555555`, `0xfffffffbaaaaaaad`), `CarryOp` (`0x01`, 27 triplets) et Takahashi `±2`.
> - **Conversion `IA-R5` de toute divergence `EXT`** : tout écart constaté contre un fait `EXT-01`–`EXT-06` est encodé immédiatement en **test déterministe permanent** validé **rouge → vert** (fixture anonymisée `colab_test.go`, `static_assert` C/CUDA, garde `internal/invariants_test.go`), jamais comme simple note en prose dans `CONTEXT.md`.

### 3.4 Inventaire complet des fichiers de `FibAccel/` (§ 6.1 du PRD v1.3)

Chaque fichier actif de `PRD.md` v1.3 § 6.1 (tous couverts dans `PRD.md` v1.3 § 9, incluant `CONTEXT.md`, `.gitignore`, `docs/adr/0001-architecture.md`, `internal/invariants_test.go`, `contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` en `T01`, et `scripts/check-wsl.sh` en `T04`) possède exactement **un ticket créateur unique** :

| Chemin dans `FibAccel/` | Créateur unique | Modifs ultérieures | Rôle propriétaire | Porte de validation |
|---|---|---|---|---|
| `PRD.md` | *(Préexistant v1.3 — spécification normative + cadre IA `IA-R1`–`IA-R5`)* | Aucune (source normative gelée pour `J0`–`J3`) | `orchestrator` | Revue humaine |
| `PLAN.md` | *(Présent document v1.2 — discipline IA `IA-R1`–`IA-R5`)* | `T01`–`T12` (tableau § 7) | `orchestrator` | Chaque `GATE-J*` |
| `README.md` | **`T12`** *(création unique)* | — | `orchestrator` | `GATE-J3` (0 estimation, revue factuelle vierge `IA-R3`, `invariants_test.go`) |
| `CONTEXT.md` | **`T01`** *(index minimal de contexte, zéro prose de règles `IA-R5`)* | `T05` (`J0→J1`), `T07` (`J1→J2`), `T10` (`J2→J3`), `T12` *(consolidation finale)* | `orchestrator` | `GATE-J0`–`GATE-J3` |
| `Makefile` | **`T01`** | `T04`, `T05`, `T06` *(verrou séq.)* | `go-core` → `cpu-flint`/`colab-ops`/`cuda-eng` | `make check`, `make check-wsl` |
| `go.mod` | **`T01`** | Aucune (0 dep tierce) | `go-core` | `make check`, `scripts/check.ps1`, `invariants_test.go` |
| `.golangci.yml` | **`T01`** | Aucune (jamais relâché) | `go-core` | `make check`, `scripts/check.ps1` |
| `.gitignore` | **`T01`** | Aucune | `go-core` | `make check`, `git status` |
| `.gitattributes` | **`T01`** | — | `go-core` | `make check`, `scripts/check.ps1`, `invariants_test.go` |
| `.agents/skills/fibaccel-verify/SKILL.md` | **`T01`** *(skill persistant `IA-R2`, sans `skills.json`)* | `T02`–`T11` *(verrou séq., aligné `feature_map.md`)* | `go-core` → `colab-ops`/`cpu-flint`/`cuda-eng` | `invariants_test.go`, `fibaccel-verify`, `GATE-J0`–`GATE-J3` |
| `.agents/skills/colab-operator/SKILL.md` | **`T03`** | — | `colab-ops` | `GATE-J0` (LF sans BOM via `invariants_test.go`, `doctor`) |
| `cmd/fibaccel/main.go` | **`T01`** *(gelé après `T01`)* | — | `go-core` | `make check`, `scripts/check.ps1` |
| `internal/arch_test.go` | **`T01`** (garde directe) | `T05` (bijection stricte 9×9) *(verrou séq.)* | `go-core` (`T01`) → `colab-ops` (`T05`) | `make check`, `scripts/check.ps1` |
| `internal/invariants_test.go` | **`T01`** *(paquet `internal`, 0 nouvelle arête, `IA-R5`)* | `T02`–`T12` *(verrou séq., boucle Correction→Check)* | `go-core` → `colab-ops`/`cpu-flint`/`cuda-eng` | `make check`, `scripts/check.ps1` |
| `internal/cli/{doc,exitcodes,parse,render,cli}.go` + `{parse,render,cli}_test.go` | **`T01`** | `T06` (`parse.go` `auto → cuda-cufft`), `T09` (`parse.go` `auto → cuda-ntt`) | `go-core` | `make check`, `scripts/check.ps1` |
| `internal/cli/cmd_verify.go` + `cmd_verify_test.go` *(test en `T02`)* | **`T01`** (stub) | `T02` (câblage complet + test) | `go-core` | `make check`, `scripts/check.ps1` |
| `internal/cli/cmd_colab.go` + `cmd_colab_test.go` *(test en `T03`)* | **`T01`** (stub) | `T03` (câblage complet + test) *(verrou séq.)* | `go-core` (`T01`) → `colab-ops` (`T03`) | `make check`, `scripts/check.ps1` |
| `internal/cli/cmd_bench.go` + `cmd_bench_test.go` *(test en `T05`)* | **`T01`** (stub) | `T05` (câblage complet + test) *(verrou séq.)* | `go-core` (`T01`) → `colab-ops` (`T05`) | `make check`, `make check-colab-smoke` |
| `internal/cli/cmd_run.go` + `cmd_run_test.go` *(test en `T04`)* | **`T01`** (stub) | `T04`, `T05`, `T06`, `T07`, `T09`, `T11` *(verrou séq.)* | `go-core` / `cpu-flint` / `colab-ops` | `make check`, `make check-wsl` |
| `internal/fibc/` | **`T02`** | — | `go-core` | `make check`, `scripts/check.ps1` |
| `internal/oracle/` | **`T02`** | — | `go-core` | `make check`, `scripts/check.ps1` |
| `internal/protocol/` | **`T02`** | — | `go-core` | `make check`, `scripts/check.ps1` |
| `internal/colab/{doc,runner,parse,guard,doctor,errors}.go` + `{colab,guard,doctor}_test.go` | **`T03`** | — | `colab-ops` | `make check`, `scripts/check.ps1` |
| `internal/colab/deploy.go` + `deploy_test.go` | **`T05`** | `T07` (`--remote-build`) | `colab-ops` | `make check`, `make check-colab-smoke` |
| `internal/colab/export.go` + `export_test.go` | **`T11`** | — | `colab-ops` | `make check`, `make check-wsl` |
| `internal/bench/` | **`T05`** | — | `colab-ops` | `make check`, `make check-colab-smoke` |
| `contracts/cli_contract_test.go` | **`T01`** | `T02` (contrat `verify`) | `go-core` | `make check`, `scripts/check.ps1` |
| `contracts/feature_map.md` | **`T01`** *(carte orientée utilisateur `IA-R2`)* | `T02`–`T12` *(verrou séq.)* | `go-core` → `colab-ops`/`cpu-flint`/`cuda-eng`/`orchestrator` | `fibaccel-verify`, `GATE-J0`–`GATE-J3` |
| `contracts/fib_{0,1,2,10,93,94}.fibc`, `vectors.json`, `fibc_vectors_test.go` | **`T02`** | — | `go-core` | `make check`, `scripts/check.ps1` |
| `engines/cpu-flint/{Makefile,src/*,tests/*}` | **`T04`** | `T11` (`test_mpn_64bit.c`, garde RAM) | `cpu-flint` | `make check-wsl` |
| `engines/cuda/{Makefile,include/{fibc,protocol}.hpp,include/carry_cub.cuh,src/{main,takahashi,cufft_fp64}.cu,tests/*}` | **`T06`** | `T08`, `T09`, `T11` | `cuda-eng` | `make build-cuda`, `make check-wsl` |
| `engines/cuda/{include/primes_ntt.cuh,src/ntt_2p64.cu}` | **`T08`** | `T11` (`3 · 2^30`) | `cuda-eng` | `make build-cuda`, `make check-wsl` |
| `engines/cuda/src/crt_carry.cu` | **`T09`** | `T11` (*in-place*) | `cuda-eng` | `make build-cuda`, `make check-wsl` |
| `scripts/tools.env` | **`T01`** | `T04` (versions + SHA-256 natives) *(verrou séq.)* | `go-core` → `cpu-flint` | `make check`, `scripts/check.ps1`, `make check-wsl` |
| `scripts/check.sh`, `scripts/check.ps1` | **`T01`** | `T02` (boucle `contracts/fib_*.fibc`) | `go-core` | `make check`, `scripts/check.ps1`, `invariants_test.go` |
| `scripts/build-flint-wsl.sh` | **`T04`** | — | `cpu-flint` | `make build-flint`, `make check-wsl` |
| `scripts/check-wsl.sh` | **`T04`** | `T05` (`doctor` HARD), `T06` (`cuda`) *(verrou séq.)* | `cpu-flint` → `colab-ops` → `cuda-eng` | `make check-wsl` |
| `scripts/check-colab-smoke.sh` | **`T05`** | — | `colab-ops` | `make check-colab-smoke` |
| `scripts/build-cuda-wsl.sh` | **`T06`** | `T08`, `T09` | `cuda-eng` | `make build-cuda`, `make check-wsl` |
| `tpu-exp/` | *(Aucun — hors `J0`–`J3`, régime exploratoire `IA-R4`)* | — | — | Exclu des portes `check*` |
| `docs/colab-antigravity-setup.md` | **`T03`** | — | `colab-ops` | `GATE-J0`, `GATE-J3` |
| `docs/adr/0001-architecture.md` | **`T01`** (*Proposed*) | `T05` (verdicts `EXT`) → `GATE-J0` (*Accepted*, *one-way* `IA-R4`) | `orchestrator` | `GATE-J0` |
| `docs/adr/0002-h100-specialization.md` | **`T10`** | — | `cuda-eng` *(co-revue vierge `orchestrator`)* | `GATE-J2` (*one-way* `IA-R4`) |
| `docs/adr/0003-integration-fibgo.md` | **`T12`** | — | `orchestrator` *(revue vierge `qa-bench`)* | `GATE-J3` (*one-way* `IA-R4`) |
| `docs/audits/j0-cpu-flint.md` | **`T05`** | — | `qa-bench` *(revue factuelle vierge `orchestrator`)* | `GATE-J0` |
| `docs/audits/j1-cuda-cufft.md` | **`T07`** | — | `qa-bench` *(revue factuelle vierge `orchestrator`)* | `GATE-J1` |
| `docs/audits/j2-cuda-ntt-compare.md` | **`T10`** | — | `qa-bench` *(revue factuelle vierge `orchestrator`)* | `GATE-J2` |
| `docs/audits/j3-scale-record.md` | **`T12`** | — | `qa-bench` *(revue factuelle vierge `orchestrator`)* | `GATE-J3` |
| `docs/audits/prd-audit-2026-12-05.md`, `prd-check/` | *(Archivés en `83fd139`, retirés en `1011a05`, renvois retirés en PRD v1.2)* | — | — | Hors gates (remplacés par `EXT-01`–`06` et tests natifs) |

---

## 4. Spécification opérationnelle des 12 tickets (`T01`–`T12`) et 4 gates (`GATE-J0`–`GATE-J3`)

### Jalon J0 — Socle Go/WSL, intégration Colab/Antigravity, étalon `cpu-flint` et vérificateur (`T01`–`T05`, `GATE-J0`)

> **Objectifs / Critères couverts** : `O1`, `O2`, `O4`, `O5` · `A1`, `A2`, `A3` (CPU), `A4`, `A7`.
> **Plafond CU du jalon** : **`0,50 CU`** (`T01`–`T04` = `0,00 CU` ; `T05` = `0,05–0,15 CU` ; `GATE-J0` = `~0,005 CU`).

#### `T01` — Socle `FibAccel/`, portes qualité, gardes IA et contrat CLI noyau

- **Rôle** : `go-core` (code Go, CLI, portes, harnais, `invariants_test.go`, `feature_map.md`, `fibaccel-verify`) + `orchestrator` (`CONTEXT.md`, `ADR-0001`) · **Grader (`IA-R3`)** : `qa-bench` (contexte vierge).
- **Prérequis / bloqueurs** : Aucun (`PRD.md` v1.3).
- **Paquet de contexte minimal** : `PRD.md` v1.3 § 5 (`§ 5.1`–`§ 5.6`), § 6 (`§ 6.1`–`§ 6.3`), § 7.4, § 8 (`§ 8.1`–`§ 8.3`) ; `PLAN.md` v1.2 § 1.4, § 2.1 (`D1`–`D4`, `D11`–`D13`), `T01` et § 5.1–§ 5.2 ; références lecture seule `../FibGo/{.golangci.yml,internal/arch_test.go,scripts/{tools.env,check.sh,check.ps1}}`.
- **Budget CU** : **`0,00 CU`** (*two-way door* locale, hors isolation `FibGo/`).
- **Fichiers exacts** :
  - `[NEW]` `FibAccel/go.mod`, `.golangci.yml`, `.gitignore`, `.gitattributes`, `Makefile`
  - `[NEW]` `FibAccel/scripts/tools.env`, `scripts/check.sh`, `scripts/check.ps1`
  - `[NEW]` `FibAccel/CONTEXT.md`, `docs/adr/0001-architecture.md` *(note : `README.md` est créé uniquement en `T12`)*
  - `[NEW]` `FibAccel/cmd/fibaccel/main.go` *(gelé après `T01`)*
  - `[NEW]` `FibAccel/internal/arch_test.go`, `internal/invariants_test.go` *(paquet `internal`, 0 nouvelle arête)*
  - `[NEW]` `FibAccel/internal/cli/{doc,exitcodes,parse,render,cli,cmd_run,cmd_verify,cmd_bench,cmd_colab}.go`
  - `[NEW]` `FibAccel/internal/cli/{parse,render,cli}_test.go`
  - `[NEW]` `FibAccel/contracts/cli_contract_test.go`, `contracts/feature_map.md`
  - `[NEW]` `FibAccel/.agents/skills/fibaccel-verify/SKILL.md` *(UTF-8 sans BOM + LF, sans créer `Fibonacci/.agents/skills.json`)*
- **Reconfirmations externes** : Aucune.
- **Actions numérotées** :
  1. Initialiser `go.mod` (`module github.com/agbruneau/Fibonacci/FibAccel`, `go 1.26`, 0 dep tierce, sans `toolchain` ni `tool`), `.gitattributes` (`* text=auto eol=lf` + explicites LF et `*.fibc`/`*.zst` `binary`), `.gitignore` (`build/`, `/coverage.*`, `*.exe`, `*.test`, `*.tmp`, `*.prof`, `*.out`) et `.golangci.yml` (schéma v2 calqué sur `FibGo/.golangci.yml`, 0 alerte, sans exclusions spécifiques à `FibGo`).
  2. Créer `scripts/tools.env` avec `GOLANGCI_LINT=github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.15.0` et `GOVULNCHECK=golang.org/x/vuln/cmd/govulncheck@v1.7.0` (bloc natif réservé pour `T04`).
  3. Écrire `scripts/check.sh`, `scripts/check.ps1` (ASCII 7 bits pur, sans BOM, LF, PS 5.1 strict : `[Console]::OutputEncoding`/`$OutputEncoding` UTF-8, `InvariantCulture`, étape 1b compilant `build/fibaccel(.exe)` + `FIBACCEL_BIN` **avant** `go test ./...`, contrôle `$LASTEXITCODE -ne 0` avant de compter les lignes de `go list -m all` et égalité exacte `github.com/agbruneau/Fibonacci/FibAccel`, `-coverprofile coverage.out` séparé, `-race` auto, plancher `>= 90,0 %`, `golangci-lint` et `govulncheck` durs) et `Makefile` (`BUILD_FLAGS` jamais nommé `GOFLAGS`, cibles `build`, `build-win`, `check`, `test`, `lint`, `vulncheck`, `clean`).
  4. Rédiger `CONTEXT.md` comme **index minimal de contexte et glossaire de vague** (`"FIBC"` v1, *commit-then-challenge*, non-tautologie, modèle de menace `PRD.md` § 4.2, `SessionGuard`, `maxROE`, `CU`, `flint_mpn_*`, pointeurs de sections par rôle — **zéro section de règles en prose / *applied learnings***, `IA-R5`) et `docs/adr/0001-architecture.md` en statut *Proposed* (`D1`–`D13`).
  5. Créer `internal/arch_test.go` avec la table complète des 9 paquets / 9 arêtes (§ 1.4) et la garde directe active immédiatement, **et** créer `internal/invariants_test.go` (paquet `internal`, 0 nouvelle arête, `IA-R5`) vérifiant en Go stdlib multiplateforme : UTF-8 sans BOM + `CRLF == 0` sur tous les fichiers texte versionnés de `FibAccel/`, ASCII 7 bits pur sur `scripts/check.ps1`, absence de `Set-Content -Encoding UTF8` et `&&`/`||` dans les `.ps1`, `go.mod` sans dépendance tierce ni `toolchain`/`tool`, absence de `go run` dans `contracts/`, absence de `//nolint` ou `#nosec` non justifié, et absence de `Fibonacci/.agents/skills.json`. Valider chaque contrôle clé de `internal/invariants_test.go` par casse volontaire **rouge → vert**.
  6. Implémenter `cmd/fibaccel/main.go` (`signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`, `os.Exit(cli.Run(...))`) et `internal/cli/` :
     - `--help`/`-h` prioritaire au 1er argument ou après une sous-commande valide avant `--` → `stdout`, code `0` (`fibaccel colab badaction --help` → `0`, mais `fibaccel --bogus --help` et `fibaccel <invalide> --help` → code `2`) ; `--version`/`-V` racine avec arité exacte 1 (tout argument supplémentaire → code `2` ; `fibaccel <version> (<commit>)\n`, code `0`) ; texte d'usage racine identique à l'octet près à `PRD.md` § 5.1 ;
     - sous-commandes exactes `run`, `verify`, `bench`, `colab` ; options `--opt VAL` / `--opt=VAL`, répétitions toutes validées (dernière gagne), `--`, arité positionnelle exacte ;
     - validation stricte octet par octet `^[0-9]+$` de `N` avant conversion `uint64` (`007 → 7`, rejet code `2` sur `""`, `+5`, `-1`, `1_000`, `1,000`, `0x10`, `1e8`, `" 5 "`, `٣`, `\n`, `> math.MaxUint64`) ;
     - résolution centralisée de `--engine auto` dans `internal/cli/parse.go` (`J0` : GPU → refus pré-vol code `4` à 0 CU) et toutes les validations statiques sur le **moteur effectif** (`D2`) : `--target local` interdit `--accelerator`, `--high-mem`, `--session`, `--keep`, `--remote-build`, `--colab-config` ; `--accelerator` sensible à la casse ; `--high-mem` sur `L4` émet un avertissement sur `stderr` puis est ignoré ; `--engine cuda-*` interdit avec `--accelerator cpu` ; `--remote-build` interdit si moteur effectif `cpu-flint` ; `--engine cuda-cufft` sur `T4|L4|G4` sans `--allow-slow-fp64` → code `2` ; `--threads >= 0` réservé à `cpu-flint` ; `--allow-slow-fp64` réservé à `cuda-cufft` ; `--fibgo-bin` interdit avec `--no-fibgo` (code `2`) ; `--timeout > 0` (sous `bench`, couvre aussi `colab new` + `deploy`), `--warmup >= 0`, `--runs >= 1` ; `--zstd` exige `--export-bin` ; `--export-dec` réservé à `cpu-flint` et chemin normalisé (`filepath.Clean`/`Abs`) distinct de `--export-bin` ; `bench` refuse `--export-bin`/`--zstd`/`--export-dec` ; `verify` fichier absent/répertoire/inaccessible → code `2` (erreur E/S lecture → `4`), `verify --parity` combiné à `--no-fibgo` → code `2` ; `colab stop-all` sans `--yes` hors TTY → code `2` (refus TTY `n`/EOF → code `0`, `stopped: []`) ; `-q`/`--quiet` accepté sur les 4 sous-commandes ; `--target local --engine cuda-{cufft,ntt}` accepté par le parseur (refus code `4` si `build/fib_cuda` absent) ;
     - rendu LF pur (`\n`), ASCII sans ANSI ni BOM, point décimal `.`, schémas `--json` (`schema_version: 1`, valeurs locales/nulles `accelerator: "local"`, `cu_delta: 0`, `cu_before`/`cu_after`: `null`, `fibgo_cross_check`/`parity_ok`: `true|null`), `stderr` (`[fibaccel] ...` coupé par `-q`, unique ligne fatale `fibaccel: <msg>\n`, `stdout` strictement vide sur `code != 0` **à l'exception explicite sur code `4` de `colab doctor` (`checks`) et `colab stop-all` (`remaining` non vide)**, code `2` laissant toujours `stdout` vide ; comportement inchangé sous `stderr` fermé `2>&-`) ;
     - stubs `cmd_run.go`, `cmd_verify.go`, `cmd_bench.go`, `cmd_colab.go` (retournant `ExitInfra` « not yet implemented »).
  7. Créer `contracts/feature_map.md` (aligné sur `PRD.md` § 5.6 : parcours CLI noyau `--help`, `--version`, rejets `2`, refus pré-vol GPU `4`, `2>&-`) et `.agents/skills/fibaccel-verify/SKILL.md` (aligné sur `PRD.md` § 7.4 : procédure rejouable exécutant `build/fibaccel(.exe)` sur la *feature map* + `make check`/`scripts/check.ps1`, en UTF-8 sans BOM + LF).
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : sorties littérales de `scripts/check.ps1`, `make check`, `TestRepoInvariants` et du parcours compilé `--help`/`--version`/code `2`/`2>&-` ; `git status --short ../FibGo ../FibPolyglotte` vide.
  - `IA-R2` (*Usage réel*) : exécuter la procédure `.agents/skills/fibaccel-verify/SKILL.md` sur `build/fibaccel(.exe)` pour tous les scénarios `T01` de `contracts/feature_map.md`.
  - `IA-R3` (*Grader vierge*) : `qa-bench` audite en session vierge l'absence de tests CLI tautologiques (vérification sur binaire compilé réel et comparaison exacte du texte d'usage à `PRD.md` § 5.1), rejoue `fibaccel-verify`, vérifie l'absence de commentaires d'excuse et que `CONTEXT.md` ne contient aucune règle molle.
  - `IA-R4` (*One-Way*) : isolation `FibGo/`/`FibPolyglotte/` et 0 dep `go.mod` verrouillées ; pas de CU.
  - `IA-R5` (*Check déterministe*) : `internal/invariants_test.go` prouvé **rouge → vert** (ex. injection temporaire d'un BOM ou d'un `go run` dans `contracts/` puis retrait).
- **Seams TDD et tests exacts** : `internal/cli/parse_test.go` (table exhaustive des règles ci-dessus, y compris `--colab-config` avec `--target local` → `2`, `--fibgo-bin --no-fibgo` → `2`, `--version extra` → `2`, `fibaccel colab badaction --help` → `0`, `fibaccel --bogus --help` → `2`, `fibaccel bad --help` → `2`, `L4 --high-mem`, `--remote-build` sur `auto`+`cpu`, chemins normalisés identiques, `verify --parity --no-fibgo` → `2`), `render_test.go` (LF pur, 0 ANSI/BOM, `stderr` fermé, valeurs nulles/locales `--json`), `internal/arch_test.go`, `internal/invariants_test.go`, et `contracts/cli_contract_test.go` (utilise `$FIBACCEL_BIN` compilé par la porte, repli `t.TempDir()` hors porte, **jamais `go run`**).
- **Commandes de validation** :
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1; if ($LASTEXITCODE -ne 0) { throw "check.ps1 failed" }
  ```
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel && make check
  ```
- **Critères d'acceptation** : `scripts/check.ps1` et `make check` retournent `0` ; `go list -m all` = 1 ligne (`github.com/agbruneau/Fibonacci/FibAccel`) ; couverture `>= 90,0 %` ; `golangci-lint` 0 alerte ; `govulncheck` 0 CVE ; `arch_test.go` et `invariants_test.go` verts ; `feature_map.md` + `fibaccel-verify/SKILL.md` rejoués et validés par `qa-bench` (contexte vierge) ; `FibGo/` et `FibPolyglotte/` intacts.
- **Message de commit suggéré** : `chore(fibaccel): scaffold module, quality gates, invariants, feature map, ADR-0001 and CLI parser (T01)`

---

#### `T02` — Format `"FIBC"` v1, oracle modulaire 64 bits et protocole JSONL

- **Rôle** : `go-core` · **Grader (`IA-R3`)** : `qa-bench` (contexte vierge ; **passe inter-modèles recommandée** sur arithmétique modulaire, Binet et anti-tautologie protocole).
- **Prérequis / bloqueurs** : `T01` (parallélisable avec `T03`).
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 4 (`§ 4.1`–`§ 4.4`), § 5.2 (`verify`), § 5.4 (`MapWorkerExit`), § 5.6, § 8.2 ; `PLAN.md` v1.2 § 2.1 (`D1`, `D4`–`D7`), `T02`.
- **Budget CU** : **`0,00 CU`** (*two-way* locale ; format `"FIBC"` v1 et schéma JSONL sont *one-way* une fois figés).
- **Fichiers exacts** :
  - `[NEW]` `FibAccel/internal/fibc/{doc,format,hash,zstd}.go`, `fibc_test.go`
  - `[NEW]` `FibAccel/internal/oracle/{doc,mod,primes,binet,fibgo}.go`, `{oracle,binet,fibgo}_test.go`
  - `[NEW]` `FibAccel/internal/protocol/{doc,messages,session}.go`, `protocol_test.go`
  - `[NEW]` `FibAccel/contracts/fib_{0,1,2,10,93,94}.fibc`, `contracts/vectors.json`, `contracts/fibc_vectors_test.go`
  - `[MODIFY]` `FibAccel/contracts/cli_contract_test.go` (contrat binaire `verify`)
  - `[MODIFY]` `FibAccel/internal/cli/cmd_verify.go`, `[NEW]` `internal/cli/cmd_verify_test.go`
  - `[MODIFY]` `FibAccel/scripts/check.sh`, `scripts/check.ps1` (ajout boucle de vérification sur `contracts/fib_*.fibc`)
  - `[MODIFY]` `FibAccel/internal/invariants_test.go`, `contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` *(verrou séq. en sortie de `V1`)*
- **Reconfirmations externes** : Aucune (oracle local + lecture seule `../FibGo/`).
- **Actions numérotées** :
  1. Implémenter `internal/fibc` : encodeur/décodeur en streaming `"FIBC"` v1 (en-tête 24 o, limbs `uint64_le`, calcul sans débordement `uint64` `L = 0` si `bitlen == 0` sinon `(bitlen - 1)/64 + 1` avec garde `24 + 8*L`, **3 règles d'unicité** → `fibc.ErrInvalidFormat` = code `3`), SHA-256 + réduction en une passe vers `mod10e18`, bits de poids fort (128/256/512 b) et 8 résidus mod `p_i`, `SHA256FromBigInt`, détection RFC 8878 (`28 B5 2F FD`) + seam `ZstdDecompressor` (`D7` : `zstd -dc`, repli `build/fib_flint --decompress-zstd` `stdin` → `stdout` **uniquement sur `exec.ErrNotFound`**, sinon code `4` ; toute corruption/xxHash64 invalide → code `3` sans repli).
  2. Implémenter `internal/oracle` : `FastDoublingModUint64` & `FastDoublingModPairUint64` (**0 allocation**, `n = 0 ⇒ (0, 1)`), 36 `FORBIDDEN_PRIMES` exacts + `DrawChallengePrimes` par **échantillonnage par rejet** uniforme dans `[2^62, 2^63)` (`crypto/rand` + `big.Int.ProbablyPrime(0)`), `Top18Digits` & `ExpectedBitLen` (exact `n < 100`, Binet `big.Float` `bigFloatLn`/`bigFloatExp` avec intervalles dirigés `320 → 4 096` bits, `ErrPrecisionExhausted` → code `4`), `FibGoAdapter` (`D4` : résolution `<FibAccelRoot>/../FibGo/fibcalc(.exe)`, drapeaux nommés seuls, `ErrFibGoNotFound` → code `4`).
  3. Implémenter `internal/protocol` :
     - `protocol.Config` **sans aucun type `oracle.*`** dans son API exportée (`D1`) ;
     - borne dure **2 048 o/ligne** (`\n` compris), rejet d'octets hors JSON sur `stdout`, `DisallowUnknownFields()` **ET validation explicite de présence de tous les champs requis** (ex. distinction `"max_roe"` omis vs `"max_roe": null`, rejet champ manquant ou `type` inattendu → code `3`) ;
     - machine à états : lecture `COMMIT` → pré-validation `bitlen`/`top18_digits`/`mod10e18` (+ `FibGo` sauf `--no-fibgo`) **avant** d'émettre `CHALLENGE` → envoi 8 premiers → lecture `PROOF` → validation souveraine des 16 résidus + `cassini_ok` + `doubling_ok` ;
     - `MapWorkerExit` appliquant strictement `PRD.md` § 5.4 (`0 + PROOF → 0`, `2 → 3`, `3 → 3`, `4 → 4`, JSONL invalide → `3`, tout autre code ex. `1`/`127`/signal → `4`, timeout/annulation → `5`).
  4. Générer et commiter les 6 vecteurs dorés `contracts/fib_{0,1,2,10,93,94}.fibc` + `contracts/vectors.json` vérifiés à l'octet près contre `PRD.md` § 4.1.
  5. Câbler `internal/cli/cmd_verify.go` (fichier absent/répertoire/inaccessible → code `2`, erreur E/S lecture → code `4`, `--parity` avec `--no-fibgo` ou `n > 10^8` → code `2`, `fibgo_cross_check`/`parity_ok` `true|null`, corruption/discordance → code `3`, `FibGo` ou outil `zstd` absent → code `4`), étendre `contracts/cli_contract_test.go` pour `verify` et activer la boucle `contracts/fib_*.fibc` dans `scripts/check.sh` et `scripts/check.ps1`.
  6. Mettre à jour en sortie séquentielle de `V1` : `contracts/feature_map.md` et `.agents/skills/fibaccel-verify/SKILL.md` (parcours `verify` nominaux + `--json` + bit retourné → code `3` + fichier absent → code `2`), et `internal/invariants_test.go` (garde que les 6 `contracts/fib_*.fibc` existent et que `contracts/vectors.json` reste aligné).
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : 6 SHA-256 `contracts/fib_*.fibc` identiques à `PRD.md` § 4.1, `testing.AllocsPerRun == 0`, 26 cas `fibonacci_golden.json` verts, sorties littérales `fibaccel verify` sur valide et sur fichier muté (code `3`).
  - `IA-R2` (*Usage réel*) : exécuter `build/fibaccel(.exe) verify` (humain et `--json`) sur les 6 vecteurs et sur une copie corrompue via `.agents/skills/fibaccel-verify/SKILL.md`.
  - `IA-R3` (*Grader vierge*) : `qa-bench` (avec passe inter-modèles recommandée) vérifie que les tests `oracle_test.go`, `binet_test.go` et `protocol_test.go` ne sont pas tautologiques (valeurs issues de `fibonacci_golden.json`, `FibGo`, identités Pisano/Cassini, non de la fonction testée), et contrôle que `protocol.Config` n'expose aucun type `oracle.*`.
  - `IA-R4` (*One-Way*) : le format binaire `"FIBC"` v1 et le schéma JSONL `< 2 Ko` sont des *one-way doors* de contrat (toute déviation exige révision explicite du PRD).
  - `IA-R5` (*Check déterministe*) : prouver **rouge → vert** sur une injection de faute JSONL (champ requis omis / ligne `2 049` o → code `3`) et sur la présence des 6 vecteurs dans `internal/invariants_test.go`.
- **Seams TDD et tests exacts** :
  - `fibc_test.go` : 6 vecteurs dorés exacts, 3 règles de rejet + débordement `bitlen ∈ [2^64 - 63, 2^64 - 1]` + troncature + octet résiduel → code `3`, détection RFC 8878 + seam `ZstdDecompressor` (`exec.ErrNotFound` → repli ou code `4`, corruption → code `3` sans repli).
  - `oracle_test.go` & `binet_test.go` : `testing.AllocsPerRun == 0` sur `FastDoublingModPairUint64` ; 26 cas `../FibGo/internal/fibonacci/testdata/fibonacci_golden.json` (clé `"result"`), Cassini (`n = 0..1000`), Pisano `π(10^K) = 15·10^(K-1)`, `F(m) | F(km)` ; `Top18Digits` exact `n = 0..190` (frontières `87/88`, `186/187`) + table `10^6..10^12` ; `ExpectedBitLen` `10^6..10^12` ; 36 `FORBIDDEN_PRIMES` et tirage par rejet.
  - `fibgo_test.go` : faux binaire déterministe + exécution optionnelle sur `$TMP_DIR/fibcalc` compilé depuis `../FibGo` (`000000000000000000`, `000000000000000055`, `037656499560546875`).
  - `protocol_test.go` : flux nominal `< 2 Ko` + injections : ligne `2 049` o, octet parasite, champ inconnu, **champ requis manquant** (`sha256`, `max_roe`), `type` inattendu, `COMMIT` faux bloquant `CHALLENGE`, résidu `PROOF` altéré, `cassini_ok=false`, `doubling_ok=false`, `max_roe >= 0.40`, code worker `2 → 3`, `4 → 4`, **`1`/`127` → `4`**, sortie `0` sans `PROOF → 3`.
  - `contracts/fibc_vectors_test.go` & `cmd_verify_test.go` : `verify` sur les 6 `contracts/fib_*.fibc`, bit retourné → code `3`, fichier absent → code `2`, `--parity` sur `n > 10^8` → code `2`.
- **Commandes de validation** :
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1; if ($LASTEXITCODE -ne 0) { throw "check.ps1 failed" }
  ```
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel && make check
  ```
- **Critères d'acceptation** : 6 SHA-256 `contracts/fib_*.fibc` identiques à `PRD.md` § 4.1 ; 0 alloc sur `FastDoublingModPairUint64` ; toute faute injectée → code `3` ; aucun code `1` hors contrat ; `scripts/check.ps1`, `make check`, `fibaccel-verify` et revue *Grader* vierge verts (`>= 90,0 %`).
- **Message de commit suggéré** : `feat(oracle): add FIBC v1 codec, modular oracle, JSONL protocol and verify command (T02)`

---

#### `T03` — Adaptateur WSL `google-colab-cli`, `SessionGuard`, `fibaccel colab` et intégration Antigravity

- **Rôle** : `colab-ops` · **Grader (`IA-R3`)** : `qa-bench` (contexte vierge).
- **Prérequis / bloqueurs** : `T01` (parallélisable avec `T02`).
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 5.2 (`colab`), § 5.3, § 5.5, § 5.6, § 7 (`§ 7.1`–`§ 7.3`), § 8.1 ; `PLAN.md` v1.2 § 2.1 (`D8`, `D11`), § 3.3 (`EXT-02`, `EXT-03`), `T03`.
- **Budget CU** : **`0,00 CU`** (lecture seule uniquement, aucune VM créée ; configuration ADC/`mcp_config.json` = *one-way door* humaine `IA-R4`).
- **Fichiers exacts** :
  - `[NEW]` `FibAccel/internal/colab/{doc,runner,parse,guard,doctor,errors}.go`
  - `[NEW]` `FibAccel/internal/colab/{colab,guard,doctor}_test.go`
  - `[MODIFY]` `FibAccel/internal/cli/cmd_colab.go`, `[NEW]` `internal/cli/cmd_colab_test.go`
  - `[NEW]` `FibAccel/docs/colab-antigravity-setup.md`
  - `[NEW]` `FibAccel/.agents/skills/colab-operator/SKILL.md`
  - `[MODIFY]` `FibAccel/internal/invariants_test.go`, `contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` *(verrou séq. en sortie de `V1`)*
- **Reconfirmations externes obligatoires (`EXT-02`, `EXT-03`)** :
  1. **`EXT-02` (`google-colab-cli` en WSL Ubuntu 24.04)** : installer/vérifier `uv tool install google-colab-cli`, confirmer sous-commandes (`skill`, `whoami`, `sessions`, `status`, `usage`, `test-public-api`, `new`, `ssh`, `exec`/`run`, `stop --all`, `stop -s`), `--auth=adc` avant sous-commande, existence/portée exacte de `--config PATH` (drapeau global vs variable d'env), `--timeout 0` (ou entier positif) sur `exec`/`run` uniquement + `COLAB_CLI_REQUEST_TIMEOUT` (jamais `--timeout 0` sur `colab ssh`), code de sortie de `colab --auth=adc status` à 0 session active, comportement exact de `--high-mem` sur `L4`/`G4`/`H100`, format exact de `whoami`/`sessions` (`[?]`) et `usage` (confirmer le sens du solde CU pour `cu_delta >= 0`), inspecter `src/colab_cli/*` (`X-Colab-Ssh-Pubkey`, rejet `ssh-rsa` HTTP 400, `KEYRING_TIMEOUT_SECONDS`, 4 scopes ADC, expiration proxy ~1 h), et **vérifier le comportement non-PTY / flux brut de `colab --auth=adc ssh -s <name> -- <cmd>` quand `stdin` est un tube Go (`StdinPipe`)**. Capturer des sorties réelles anonymisées comme fixtures dans `colab_test.go`.
  2. **`EXT-03` (`colab-mcp` + Antigravity)** : confirmer côté Windows natif `uvx git+https://github.com/googlecolab/colab-mcp` (Python `>= 3.13`, `open_colab_browser_connection`, `UI_CONNECTION_TIMEOUT = 60.0`, WebSocket `1013`), puis tester sur l'instance locale d'Antigravity (`agy --help`, `/skills reload`, `notifications/tools/list_changed` ; `timeoutSeconds` `300`/`180` s, `/skills reload` et `agy mcp add` étant déjà confirmés sur `antigravity.google/docs/{mcp,skills,cli/reference}.md`).
- **Actions numérotées** :
  1. Exécuter `EXT-02` et `EXT-03` (0 CU) ; configurer WSL (`google-cloud-cli`, `uv`, `google-colab-cli`, `~/.ssh/id_ed25519`, ADC 4 scopes — action humaine pour l'authentification `gcloud auth`, `IA-R4`) et valider `whoami`, `sessions`, `usage`, `test-public-api` (0 CU).
  2. Implémenter `internal/colab` derrière `CommandRunner` (`Run` + `StartStream` exposant `io.Reader`/`io.WriteCloser`, zéro import vers `protocol`) :
     - constructeur garantissant `wsl -e bash -lc` sous Windows (et appel direct `colab` sous Linux/WSL), `--auth=adc` **avant** sous-commande, propagation de `--colab-config PATH` vers `--config <PATH>`, pilotage de `colab ssh` par `--timeout` Go + `COLAB_CLI_REQUEST_TIMEOUT` (**sans `--timeout 0` sur `colab ssh`** ; `--timeout 0`/entier positif réservé à `exec`/`run`), `</dev/null` sur commandes `ssh` sans `stdin` utile ;
     - `parse.go` (`whoami` 4 scopes, `sessions` + `[?]`, `status`, `usage` calculant `cu_delta >= 0`) et `errors.go` (HTTP `400`/`401`/`403`/`404`/`412`/`429`/`502` et SSH `255` → `colab.ErrInfra`) ;
     - `guard.go` (`SessionGuard` `D8` : **armé avec `<name>` avant d'appeler `colab --auth=adc new -s <name>`**, `sync.Once`, tolère proprement « session inexistante » si la VM n'a pas été allouée, `context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)`, ne détruit jamais `--session` réutilisée ni `--keep`, message de rattrapage `fibaccel colab stop-all --yes` si `stop` échoue) ;
     - `doctor.go` (`D11`) : 6 contrôles WSL (`wsl`, `colab_cli`, `ssh_key`, `adc_scopes`, `sessions_usage`, `wsl_build_tools`) + 7e contrôle `--check-mcp` côté Windows (`uvx` + seule clé `mcpServers.colab-mcp` dans `%USERPROFILE%\.gemini\config\mcp_config.json`, résolu via `os.UserHomeDir()`, zéro lecture/affichage d'autres clés ou secrets ; si `runtime.GOOS != "windows"`, résoudre le profil Windows via `cmd.exe`/`wslpath` + `uvx.exe` ou retourner un contrôle explicite invitant à lancer `build/fibaccel.exe colab doctor --check-mcp` sous Windows).
  3. Câbler `internal/cli/cmd_colab.go` (`status`, `usage`, `stop-all` exigeant `--yes` hors TTY → code `2`, refus TTY `n`/EOF → code `0` `stopped: []`, purge des `[?]`, `doctor`, propagation `--colab-config PATH`, schémas humain + `--json` du PRD § 5.3, support `-q`, et exception explicite à `stdout` vide sur code `4` pour `doctor` (`checks`) et `stop-all` (`remaining` non vide) avec ligne finale `fibaccel: <msg>\n` sur `stderr`).
  4. Exporter `colab skill` depuis WSL de façon atomique (`wsl --cd ... -e bash -lc 'colab skill > SKILL.md.tmp && mv SKILL.md.tmp SKILL.md || { rm -f SKILL.md.tmp; exit 1; }'`, UTF-8 sans BOM + LF) vers `FibAccel/.agents/skills/colab-operator/SKILL.md`, ajouter la section normative `## Windows 11 + WSL Execution Rules` (5 règles `PRD.md` § 7.1), copier ce fichier en portée globale `%USERPROFILE%\.gemini\config\skills\colab-operator\SKILL.md` (ex. `C:\Users\agbru\.gemini\config\skills\colab-operator\SKILL.md`) et fusionner `mcpServers.colab-mcp` (`command` + `args`, sans `timeout`/`timeoutSeconds`) dans `%USERPROFILE%\.gemini\config\mcp_config.json` **sans créer `Fibonacci/.agents/skills.json`**.
  5. Rédiger `docs/colab-antigravity-setup.md` incluant `gpg --batch --yes --dearmor`, la détection `~/.bash_profile` vs `~/.profile`, les **deux options d'export `SKILL.md`** (`PRD.md` § 7.1 : Option 1 atomique `wsl --cd` et Option 2 PowerShell 5.1 avec `[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)` + `[System.IO.File]::WriteAllText`), la config `colab-mcp` Windows natif (`%USERPROFILE%`) et le tableau des verdicts `EXT-02`/`EXT-03`.
  6. Mettre à jour en sortie séquentielle de `V1` : `contracts/feature_map.md` et `.agents/skills/fibaccel-verify/SKILL.md` (parcours 0 CU `colab status`, `colab usage`, `colab doctor --check-mcp`, `colab stop-all` sans `--yes` hors TTY → code `2`), et `internal/invariants_test.go` (contrôle UTF-8 sans BOM + LF sur `.agents/skills/*/SKILL.md` et absence de `Fibonacci/.agents/skills.json`).
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : sorties littérales 0 CU de `fibaccel.exe colab doctor --check-mcp` (humain + `--json`), `fibaccel colab doctor` (WSL), `guard_test.go -race`, `doctor_test.go` (`SUPER_SECRET_DO_NOT_LEAK` absent) et verdicts `EXT-02`/`EXT-03`.
  - `IA-R2` (*Usage réel*) : exécuter les sous-commandes `colab` 0 CU sur le vrai binaire `build/fibaccel(.exe)` via `.agents/skills/fibaccel-verify/SKILL.md`.
  - `IA-R3` (*Grader vierge*) : `qa-bench` vérifie en session vierge l'absence de fuite de secret dans `doctor.go`/sorties, l'armement de `SessionGuard` **avant** `colab new`, le refus hors TTY de `stop-all` sans `--yes` (0 appel `CommandRunner`) et la concordance exacte des fixtures `EXT-02`.
  - `IA-R4` (*One-Way*) : authentification `gcloud auth`/ADC et fusion dans `%USERPROFILE%\.gemini\config\mcp_config.json` sont des *one-way doors* sous contrôle humain ; 0 VM provisionnée (0 CU).
  - `IA-R5` (*Check déterministe*) : toute divergence `EXT-02`/`EXT-03` est encodée en fixture `colab_test.go` validée **rouge → vert** ; `invariants_test.go` rejette tout BOM sur `SKILL.md` ou création de `Fibonacci/.agents/skills.json`.
- **Seams TDD et tests exacts** : `colab_test.go` (fixtures réelles anonymisées, 4 scopes, `[?]`, erreurs HTTP/SSH, ordre `--auth=adc`, propagation `--colab-config`, absence `--timeout 0` sur `colab ssh`), `guard_test.go` (annulation `ctx` **pendant `colab new`** et après création → `colab --auth=adc stop -s <name>` exécuté sous `WithoutCancel`, tolérance « session inexistante », idempotence 3 appels concurrents `-race`, non-destruction session réutilisée/`--keep`), `doctor_test.go` (6 contrôles + test fuite secret `"API_KEY":"SUPER_SECRET_DO_NOT_LEAK"` jamais présent en sortie humaine ou `--json`, cas `runtime.GOOS != "windows"`), `cmd_colab_test.go` (`stop-all` sans `--yes` hors TTY → code `2` et `stdout` vide + 0 appel `CommandRunner`, refus TTY `n` → code `0` `stopped: []`, échec `doctor`/`stop-all` code `4` émettant `checks`/`remaining` sur `stdout` + `fibaccel:` sur `stderr`).
- **Commandes de validation** :
  ```powershell
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1; if ($LASTEXITCODE -ne 0) { throw "check.ps1 failed" }
  .\build\fibaccel.exe colab doctor --check-mcp; if ($LASTEXITCODE -ne 0) { throw "doctor failed" }
  .\build\fibaccel.exe colab doctor --check-mcp --json; if ($LASTEXITCODE -ne 0) { throw "doctor json failed" }
  ```
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel && make check && ./build/fibaccel colab doctor
  ```
- **Critères d'acceptation** : `scripts/check.ps1` et `make check` verts 100 % hors-ligne (`>= 90,0 %`) ; `fibaccel.exe colab doctor --check-mcp` code `0` (0 CU, 0 secret) ; `SKILL.md` sans BOM + LF (`invariants_test.go`) ; aucun `Fibonacci/.agents/skills.json` créé ; `EXT-02`/`EXT-03` documentés ; passe *Grader* vierge `PASS`.
- **Message de commit suggéré** : `feat(colab): add WSL google-colab-cli adapter, SessionGuard, doctor and Antigravity skill (T03)`

---

#### `T04` — Moteur CPU étalon `cpu-flint` (FLINT 3.6.0 statique AVX2)

- **Rôle** : `cpu-flint` · **Grader (`IA-R3`)** : `qa-bench` (contexte vierge ; **passe inter-modèles recommandée** sur C17 `flint_mpn_*`, Takahashi et non-tautologie `protocol.c`).
- **Prérequis / bloqueurs** : `T02` (et `T03` en Mode A ; recouvrement possible avec la fin de `T03` en Mode B).
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 3.1, § 3.2, § 4 (`§ 4.1`–`§ 4.4`), § 5.2 (`run`), § 5.6, § 6.2, § 8.2 ; `PLAN.md` v1.2 § 2.1 (`D3`, `D4`, `D6`, `D7`, `D9`, `D10`), § 3.3 (`EXT-01`), `T04`.
- **Budget CU** : **`0,00 CU`** (*two-way* locale WSL).
- **Fichiers exacts** :
  - `[MODIFY]` `FibAccel/scripts/tools.env` (`GMP_VERSION=6.3.0`, `GMP_SHA256`, `MPFR_VERSION`, `MPFR_SHA256`, `FLINT_VERSION=3.6.0`, `FLINT_SHA256`)
  - `[NEW]` `FibAccel/scripts/build-flint-wsl.sh`, `scripts/check-wsl.sh`
  - `[MODIFY]` `FibAccel/Makefile` (ajout cibles `build-flint`, `check-wsl`)
  - `[NEW]` `FibAccel/engines/cpu-flint/Makefile`, `src/{fib_flint,fibc_io,protocol}.c`, `tests/test_fib_flint.c`
  - `[MODIFY]` `FibAccel/internal/cli/cmd_run.go`, `[NEW]` `internal/cli/cmd_run_test.go`
  - `[MODIFY]` `FibAccel/internal/invariants_test.go`, `contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` *(verrou séq.)*
- **Reconfirmations externes obligatoires (`EXT-01`, sur sources extraites de FLINT 3.6.0 avant codage C)** :
  1. `flint-3.6.0/src/fft_small/mpn_mul.c` (~L1933) : `mpn_ctx_best_profile`, `thread_limit = 8`, filtre `np % P->nthreads != 0`, bornes exactes `bn_bound` (`np = 4..8`), et concordance exacte des **33 premiers `< 2^50`** avec `FORBIDDEN_PRIMES`.
  2. `flint-3.6.0/src/fmpz/fib_ui.c` : délégation mono-thread `fmpz_fib_ui` → `flint_mpz_fib_ui` dès `n >= 184`.
  3. `<flint/mpn_extras.h>` et `<flint/radix.h>` : signatures exactes (`flint_mpn_sqr`, `flint_mpn_mul`, `flint_set_num_threads`, `flint_cleanup_master`, `radix_init`, `radix_set_mpn_need_alloc`, `radix_set_mpn`, `radix_get_str_decimal`, `radix_clear`) et compilation `--enable-avx2` sans AVX-512.
  4. **Calibration locale du facteur RAM `10,5`** : mesurer `VmHWM` / `/usr/bin/time -v` en WSL à `n ∈ {10^6, 10^7, 10^8}` (et `10^9` si RAM WSL suffisante) et consigner `RSS_peak / S`.
- **Actions numérotées** :
  1. Écrire `scripts/build-flint-wsl.sh` et compléter `scripts/tools.env` :
     - vérifier prérequis WSL (`gcc`, `m4`, `make`, `xz-utils`, `libzstd-dev`) ; télécharger et vérifier les SHA-256 dans `$HOME/.cache/fibaccel-deps` ;
     - **portabilité CPUID & PIE (`D9`)** : compiler GMP 6.3.0 avec `--enable-fat --enable-static --disable-shared --with-pic` (évite tout `SIGILL` entre l'hôte Arrow Lake et les Xeon Colab), puis MPFR (`--enable-static --disable-shared --with-pic`) et FLINT 3.6.0 (`--enable-avx2 --enable-static --disable-shared --with-pic --disable-assert`) avec `CFLAGS="-O3 -march=haswell -mavx2 -mfma -fPIC"` (évite aussi l'échec PIE `R_X86_64_PC32` sous `gcc-13` Ubuntu 24.04), et refuser toute liaison vers `/usr/lib/.../libflint.so` système (3.0.1).
  2. Implémenter `engines/cpu-flint/src/fib_flint.c` (C17, `-O3 -march=haswell -mavx2 -mfma -Wall -Wextra -Werror`) :
     - `SMALL_FIB[94]` (`F(-1) = 1`), préfixe scalaire `uint64` (`nextIdx <= 92`), Takahashi 2 carrés sur `mp_ptr` indexés par `mp_size_t` 64 bits via `flint_mpn_sqr` + `mpn_*` (**zéro `fmpz_fib_ui`, zéro `mpz_t`/`fmpz_t`**), capture `a mod p_int` / `c mod p_int` avant libération au pas `i = 0` ;
     - `--threads 0` auto (`{1, 2, 4, 8}`, bascule `T = 7` sur `bn ∈ (144 789 875, 613 493 872]` sous contrainte RAM), garde `/proc/meminfo` (`V_ram <= 0,90 * MemAvailable`, surcharge `FIBACCEL_TEST_MEM_AVAIL_BYTES` en test) → code `4` ;
     - `top18_digits` en *O*(1) depuis les limbs produits (`uint128` pour `bitlen <= 128`, MPFR intervalles à précision adaptative augmentant avec la largeur extraite `>= 320` puis `>= 576` bits avec `floor(m_lo) == ceil(m_hi) - 1`, repli division exacte journalisé sur `stderr`), `mod10e18` Horner `uint128` (`R64 = 446744073709551616ULL`), `--export-dec` via `<flint/radix.h>` (`radix_init(rad, 10, 19)`).
  3. Implémenter `fibc_io.c` (`"FIBC"` v1, SHA-256 streaming sur les mêmes limbs, `libzstd` avec `ZSTD_c_checksumFlag = 1`, et sous-mode autonome `build/fib_flint --decompress-zstd` : `stdin` → `stdout`, mutuellement exclusif avec `--n`, vérifie xxHash64 et quitte en code `3` sur cadre tronqué ou corrompu pour `D7`) et `protocol.c` (JSONL `<= 2 048` o/ligne, Miller–Rabin 7 bases Sinclair 2011 + 36 `FORBIDDEN_PRIMES` → code `2` si invalide, non-tautologie, `cassini_ok`, `doubling_ok`, séquence d'export `PROOF + fflush → écriture <tmp> → exit 0`).
  4. Vérifier `ldd build/fib_flint` (zéro `libflint`/`libgmp`/`libmpfr` dynamique ; uniquement `libc`, `libm`, `libpthread`, `libzstd`).
  5. Câbler `internal/cli/cmd_run.go` pour `--target local --engine cpu-flint` (dialogue `protocol`, recoupement local `FibGo` `mod10e18`, atomicité post-`PROOF` de `--export-bin`/`--export-dec` : valider `PROOF` d'abord, tuer et supprimer `<tmp>` sur échec, attendre `exit 0` puis `os.Rename` atomique).
  6. Créer `scripts/check-wsl.sh` et mettre à jour `Makefile` (`build-flint`, `check-wsl`) : (1) `bash scripts/check.sh` (`-race` garanti + `arch_test.go` + `invariants_test.go`), (2) build + tests C `cpu-flint` + parité SHA-256 `../FibGo/fibcalc` (repli lecture seule `go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc` + `--fibgo-bin "$TMP_DIR/fibcalc"` si `../FibGo/fibcalc` est absent) sur `{0, 1, 2, 93, 94, 1000, 10^6, 10^7}` + 26 cas `fibonacci_golden.json`, (3) `SKIP` explicite `cuda` (jusqu'à `T06`), (4) `build/fibaccel colab doctor` si `T03` fusionné sinon `SKIP` transitoire (interdit dès `T05`/`GATE-J0`), (5) contrôle mécanique d'isolation monorepo (`git status --short ../FibGo ../FibPolyglotte` vide, `IA-R4`).
  7. Mettre à jour `internal/invariants_test.go` (garde statique Go interdisant `fmpz_fib_ui`, `mpz_t` et `fmpz_t` dans `engines/cpu-flint/src/`), `contracts/feature_map.md` et `.agents/skills/fibaccel-verify/SKILL.md` (parcours `run --target local --engine cpu-flint`, `--export-bin` + `--zstd` + `--export-dec` + `verify --parity`).
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : sortie `ldd build/fib_flint`, sortie `make check-wsl`, SHA-256 identique à `../FibGo/fibcalc` à `n = 10^8` (`verify --parity`), ratio `RSS_peak / S` mesuré et verdicts `EXT-01`.
  - `IA-R2` (*Usage réel*) : exécuter `build/fibaccel run --target local --engine cpu-flint` (`10^6`, `10^8`, `--export-bin`, `--zstd`, `--export-dec`, puis `verify --parity`) via `.agents/skills/fibaccel-verify/SKILL.md`.
  - `IA-R3` (*Grader vierge*) : `qa-bench` (passe inter-modèles recommandée) audite `fib_flint.c`/`protocol.c` contre la tautologie (preuve que `PROOF` réduit les mêmes limbs `mp_ptr` que `sha256`/`mod10e18`, jamais une récurrence modulaire séparée), vérifie l'atomicité post-`PROOF` et la parité sur `../FibGo/fibcalc`.
  - `IA-R4` (*One-Way*) : aucune écriture dans `FibGo/` (repli `$TMP_DIR/fibcalc` uniquement), 0 CU.
  - `IA-R5` (*Check déterministe*) : règle statique `invariants_test.go` interdisant `fmpz_fib_ui`/`mpz_t`/`fmpz_t` dans `engines/cpu-flint/src/` + contrôle `nm` validés **rouge → vert**.
- **Seams TDD et tests exacts** : `test_fib_flint.c` (`SMALL_FIB`, `92/93/94`, `186/187`, Miller–Rabin 7 bases sur Carmichael `561`/`1729` et 36 `FORBIDDEN_PRIMES`, `top18_digits` `0..190`, `mod10e18`, 6 vecteurs dorés, refus RAM code `4`, `--export-dec`, `--decompress-zstd` valide vs corrompu → code `3`, contrôle statique zéro `fmpz_fib_ui`/`mpz_t`/`fmpz_t`), `cmd_run_test.go` (run local, non-création fichier export sur échec `PROOF`, parité SHA-256 `n = 10^8`).
- **Commandes de validation** :
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel
  make build-flint && ldd build/fib_flint && make check-wsl
  TMP_DIR="$(mktemp -d)"; trap 'rm -rf "$TMP_DIR"' EXIT
  FIBGO_BIN="../FibGo/fibcalc"
  [ -x "$FIBGO_BIN" ] || { go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc; FIBGO_BIN="$TMP_DIR/fibcalc"; }
  ./build/fibaccel run --target local --engine cpu-flint --fibgo-bin "$FIBGO_BIN" --export-bin "$TMP_DIR/fib1e8.fibc" 100000000
  ./build/fibaccel verify --parity --fibgo-bin "$FIBGO_BIN" "$TMP_DIR/fib1e8.fibc"
  ```
- **Critères d'acceptation** : `make check-wsl` code `0` (`0 CU`, `-race`, `>= 90,0 %`) ; liaison statique FLINT 3.6.0 + GMP `--enable-fat` vérifiée par `ldd` ; zéro `fmpz_fib_ui`/`mpz_t`/`fmpz_t` (`invariants_test.go` + `nm`) ; parité SHA-256 complète jusqu'à `n = 10^8` + 26 cas dorés ; verdicts `EXT-01` et ratio RSS consignés ; `fibaccel-verify` et *Grader* vierge `PASS`.
- **Message de commit suggéré** : `feat(cpu-flint): add static AVX2 FLINT 3.6.0 engine, local run wiring and check-wsl gate (T04)`

---

#### `T05` — Orchestration Colab CPU High-RAM, `fibaccel bench` et audit J0

- **Rôle** : `colab-ops` (`internal/colab/deploy.go`, `internal/bench`, câblage `cmd_bench.go`/`cmd_run.go`, `check-colab-smoke.sh`, bijection `arch_test.go`), `qa-bench` (passe *Grader* vierge sur le code `colab-ops`, puis campagne réelle Colab CPU High-RAM en série et `docs/audits/j0-cpu-flint.md`), et `orchestrator` (**revue factuelle à contexte vierge** de `docs/audits/j0-cpu-flint.md` + mise à jour `docs/adr/0001-architecture.md` et `CONTEXT.md` `J0→J1`).
- **Prérequis / bloqueurs** : `T03`, `T04`.
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 3.5, § 5.2–§ 5.6, § 6.3, § 7.3, § 8.1 (`one-way doors`) ; `PLAN.md` v1.2 § 1.4, § 2.1 (`D4`, `D8`, `D10`), § 3.3 (`EXT-01`, `EXT-02`, `EXT-04`, `EXT-06`), `T05`, § 5.2–§ 5.3.
- **Budget CU** : **`0,05–0,15 CU`** (*one-way door* financière `IA-R4` : tests locaux `0 CU` ; smoke `~0,002–0,005 CU` ; campagne 1 session chaude CPU High-RAM `10^8..10^10` `~0,05–0,14 CU` ; plafond J0 = `0,50 CU`).
- **Fichiers exacts** :
  - `[NEW]` `FibAccel/internal/colab/deploy.go`, `internal/colab/deploy_test.go`
  - `[NEW]` `FibAccel/internal/bench/{doc,stats,runner}.go`, `internal/bench/bench_test.go`
  - `[MODIFY]` `FibAccel/internal/cli/cmd_bench.go`, `[NEW]` `internal/cli/cmd_bench_test.go`
  - `[MODIFY]` `FibAccel/internal/cli/cmd_run.go`, `internal/cli/cmd_run_test.go` (branche `--target colab` ; `--target colab --export-*` renvoie `ExitInfra` « non livré avant T11 »)
  - `[MODIFY]` `FibAccel/internal/arch_test.go` (activation bijection stricte 9 paquets / 9 arêtes)
  - `[NEW]` `FibAccel/scripts/check-colab-smoke.sh`
  - `[MODIFY]` `FibAccel/scripts/check-wsl.sh` (étape 4 `fibaccel colab doctor` rendue **HARD**), `Makefile` (cible `check-colab-smoke`)
  - `[NEW]` `FibAccel/docs/audits/j0-cpu-flint.md`
  - `[MODIFY]` `FibAccel/docs/adr/0001-architecture.md` (verdicts `EXT-01`–`EXT-04` + calibration RSS), `FibAccel/CONTEXT.md` (index minimal `J0→J1`, zéro prose de règles)
  - `[MODIFY]` `FibAccel/contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` *(verrou séq. : ajout parcours `bench` local 0 CU et smoke opt-in)*
- **Reconfirmations externes obligatoires (`EXT-01` RSS, `EXT-02` pipe non-PTY, `EXT-04` CPU High-RAM, `EXT-06` `cpu-flint`)** :
  - Sur la VM Colab CPU High-RAM réelle : confirmer le transport non-PTY brut de `colab --auth=adc ssh -s <name> -- ...` pour le déploiement binaire et le dialogue JSONL (`EXT-02`) ; consigner `/etc/os-release`, `ldd --version` (`libc6` 2.39), présence `libzstd1`/`libgmp10`/`openssh-server`/`rsync` (absence `libflint-dev`/`zstd` CLI), `lscpu` (`avx2`/`fma`, vCPUs), `free -h`, pic RSS réel `VmHWM` à `10^8..10^10`, taux CU/h réel via `colab --auth=adc usage` avant/après, et médianes/p95 mesurées (`compute_ms` pur, `wall_ms` chaud et froid) remplaçant les estimations § 3.5.
- **Actions numérotées** :
  1. Implémenter `internal/colab/deploy.go` : déploiement binaire atomique sans PTY ni Base64 vers `/tmp/fibaccel/fib_flint` via `colab --auth=adc ssh -s <name> -- 'mkdir -p /tmp/fibaccel && cat > /tmp/fibaccel/fib_flint.tmp && chmod +x /tmp/fibaccel/fib_flint.tmp && mv -f /tmp/fibaccel/fib_flint.tmp /tmp/fibaccel/fib_flint' < build/fib_flint`, avec contrôle d'empreinte **SHA-256** (`sha256sum`) pour réutilisation sûre sur session chaude (jamais la taille seule).
  2. Implémenter `internal/bench` : statistiques `min`, `median` (`sorted[R/2]` si `R` impair, moyenne des deux centraux si `R` pair), `p95` (*nearest-rank* `sorted[ceil(0.95*R)-1]`, indexé à 0), `max`, exécution **en série sur 1 seule session chaude**, `--warmup W` (défaut `1`), `--runs R` (défaut `5`), `--timeout` couvrant aussi `colab new` + `deploy` ainsi que chaque exécution, `colab --auth=adc usage` avant/après (`cu_delta >= 0`, `cu_before`/`cu_after`: `null` et `cu_delta: 0` en local, `D8`), export `--out PATH` au format texte d'audit structuré (ou JSON avec `--json`).
  3. Câbler `internal/cli/cmd_bench.go` et étendre `internal/cli/cmd_run.go` pour `--target colab` (avec propagation `--colab-config PATH`) : pré-vol 0 CU, `SessionGuard` armé avant `colab new`, exécution distante du protocole JSONL via `colab --auth=adc ssh -s <name> -- /tmp/fibaccel/fib_flint ...` raccordé par tubes Go (`StdinPipe`/`StdoutPipe`, sans PTY), recoupement local `../FibGo/fibcalc` `mod10e18` (jamais sur la VM). Retourner `ExitInfra` explicite sur `--target colab --export-bin`/`--export-dec` jusqu'à `T11`.
  4. Activer la **bijection stricte 9 paquets / 9 arêtes** dans `internal/arch_test.go`, passer l'étape 4 de `scripts/check-wsl.sh` en **HARD**, créer `scripts/check-colab-smoke.sh` (avec repli lecture seule `$TMP_DIR/fibcalc` + `--fibgo-bin` si `../FibGo/fibcalc` est absent), ajouter `check-colab-smoke` au `Makefile` et enrichir `contracts/feature_map.md` + `.agents/skills/fibaccel-verify/SKILL.md`.
  5. Faire passer la revue *Grader* vierge (`qa-bench`) sur le code Go avant toute dépense CU, puis exécuter (`qa-bench`, en série) `make check-colab-smoke` et la campagne CPU High-RAM (`10^8`, `10^9`, `10^10`) sur 1 seule session chaude ; archiver `docs/audits/j0-cpu-flint.md`. `orchestrator` conduit en contexte vierge la revue factuelle de `j0-cpu-flint.md` contre la capture brute et met à jour `docs/adr/0001-architecture.md` ainsi que `CONTEXT.md` (index minimal `J0→J1`, zéro règle en prose).
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : sortie `make check-colab-smoke`, capture brute `--out`, certificats `< 2 Ko` `10^8..10^10`, relevés `lscpu`/`free -h`/`VmHWM`, `colab status` vide et delta CU réel `<= 0,15 CU`.
  - `IA-R2` (*Usage réel*) : exécuter `fibaccel bench --target local` (0 CU) + `make check-colab-smoke` (opt-in) sur le binaire compilé via `.agents/skills/fibaccel-verify/SKILL.md`.
  - `IA-R3` (*Grader vierge*) : double séparation — `qa-bench` audite le code de `colab-ops` **avant** l'ouverture de la VM Colab ; `orchestrator` audite en contexte vierge la fidélité factuelle de `docs/audits/j0-cpu-flint.md` rédigé par `qa-bench`.
  - `IA-R4` (*One-Way*) : première dépense CU Colab — pré-vol 0 CU obligatoire, `SessionGuard` armé avant `colab new`, arrêt vérifié (`0` orphelin), plafond `J0 <= 0,50 CU`.
  - `IA-R5` (*Check déterministe*) : bijection stricte 9×9 activée dans `arch_test.go`, étape 4 `colab doctor` passée HARD dans `check-wsl.sh`, et tout écart `EXT-01`/`EXT-02`/`EXT-04` converti en test rouge → vert.
- **Seams TDD et tests exacts** : `deploy_test.go` (faux `CommandRunner`, présence `--auth=adc` avant `ssh`), `bench_test.go` (1 seule session chaude pour `N = [100, 1000]`, `warmup` puis `runs`, `min`/`median`/`p95`/`max`, **`cu_delta >= 0`**, `--out`, `SessionGuard` sur erreur/`SIGINT`), `cmd_bench_test.go` & `cmd_run_test.go` (schémas `--json`/humain, `fibcalc` uniquement local, `--target colab --export-bin` → code `4`), `arch_test.go` bijection stricte verte.
- **Commandes de validation** :
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel
  make check-wsl && make check-colab-smoke
  TMP_DIR="$(mktemp -d)"; trap 'rm -rf "$TMP_DIR"' EXIT
  FIBGO_BIN="../FibGo/fibcalc"
  [ -x "$FIBGO_BIN" ] || { go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc; FIBGO_BIN="$TMP_DIR/fibcalc"; }
  ./build/fibaccel bench --target colab --accelerator cpu --high-mem --engine cpu-flint \
    --fibgo-bin "$FIBGO_BIN" --warmup 1 --runs 5 --out "$TMP_DIR/j0-cpu-flint-raw.txt" \
    100000000 1000000000 10000000000
  ./build/fibaccel colab status
  ```
- **Critères d'acceptation** : `scripts/check.ps1`, `make check-wsl` et `make check-colab-smoke` verts ; bijection 9 arêtes verte ; `docs/audits/j0-cpu-flint.md` archivé et recoupé en contexte vierge (`orchestrator`) avec certificats `10^8..10^10`, `lscpu`, `free -h`, `ldd`, `VmHWM`, taux CU/h réel ; **0 session orpheline** ; `T05 <= 0,15 CU`.
- **Message de commit suggéré** : `feat(bench): add Colab binary deploy, warm-session bench runner, smoke gate and J0 audit (T05)`

---

#### `GATE-J0` — Barrière de clôture du Jalon J0 (Séquentielle au repos)

- **Rôle** : `qa-bench` (seul, en série) + `orchestrator` (revue factuelle vierge `j0`, passage *one-way* `ADR-0001` en *Accepted*, contrôle index `CONTEXT.md`).
- **Budget CU** : **`~0,005 CU`** (étape 4 opt-in uniquement ; inclus dans plafond J0 `0,50 CU`).
- **Séquence d'exécution (arrêt dur au premier échec)** :
  1. **Windows PS 5.1 (0 CU)** : `powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1; if ($LASTEXITCODE -ne 0) { throw "check.ps1 failed" }` (couverture `>= 90,0 %`, `golangci-lint` 0, `govulncheck` 0, bijection `arch_test.go` 9 arêtes, `invariants_test.go` vert, contrat CLI binaire compilé + 6 `contracts/fib_*.fibc`).
  2. **MCP Windows (0 CU)** : `.\build\fibaccel.exe colab doctor --check-mcp; if ($LASTEXITCODE -ne 0) { throw "doctor failed" }` (6 contrôles WSL + `colab-mcp` verts, 0 secret affiché).
  3. **WSL Ubuntu 24.04 (0 CU)** : `cd /mnt/c/Github/Fibonacci/FibAccel && make check-wsl` (`-race`, FLINT 3.6.0 statique AVX2 + GMP `--enable-fat`, parité SHA-256 `../FibGo/fibcalc` `0..10^7` + 26 dorés, `colab doctor` HARD).
  4. **Parcours compilé `IA-R2` & Smoke Colab opt-in (`~0,005 CU`)** : rejeu intégral de `.agents/skills/fibaccel-verify/SKILL.md` sur `contracts/feature_map.md` (jalon `J0`), puis `cd /mnt/c/Github/Fibonacci/FibAccel && make check-colab-smoke` (`F(10^6)` certifié + `FibGo` OK + **0 session orpheline**).
  5. **Isolement, encodage & dossiers de preuve (`IA-R1`, `IA-R3`, `IA-R4`, `IA-R5`, 0 CU)** : `git status --short ../FibGo ../FibPolyglotte` vide ; `internal/invariants_test.go` vert (UTF-8 sans BOM + LF, ASCII pur sur `check.ps1`, 0 `fmpz_fib_ui`/`mpz_t`/`fmpz_t` dans `engines/cpu-flint/src/`, 0 `skills.json`) ; vérification des 5 dossiers de preuve `T01`–`T05`, des passes *Grader* vierges et de la mise à jour de l'index `CONTEXT.md` (`J0→J1`, livré en `T05`, zéro règle en prose).
  6. **Clôture J0 (*One-Way Door* `IA-R4`)** : après approbation humaine, commiter `docs/adr/0001-architecture.md` en statut *Accepted* (garder `git status` vide) et mettre à jour le tableau § 7 (`T01`–`T05`, `GATE-J0`) avec hashes et delta CU réel (`<= 0,50 CU`).

---

### Jalon J1 — Prototype GPU `cuda-cufft` FP64 R2C (`T06`–`T07`, `GATE-J1`)

> **Objectifs / Critères couverts** : `O3`, `O4` · `A3`, `A5`, `A7` *(en soutien `A7*` sur tickets, clôturé au gate)*.
> **Prérequis d'entrée** : `GATE-J0` vert. *(En Mode B, le développement/build local 0 CU de `engines/cuda/` pour `T06` peut démarrer en worktree isolé dès `T02`+`T04`, mais la fusion et toute exécution GPU Colab — *one-way doors* `IA-R4` — restent strictement bloquées derrière `GATE-J0` et la passe *Grader* vierge `IA-R3`.)*
> **Plafond CU du jalon** : **`5,00 CU`** (cumul `J0+J1 <= 5,50 CU`).

#### `T06` — Moteur GPU `cuda-cufft` FP64 R2C, `SignedCarryOp` et garde `maxROE`

- **Rôle** : `cuda-eng` (noyau CUDA + build) + `go-core` (`internal/cli/parse.go`, `cmd_run.go`) · **Grader (`IA-R3`)** : `qa-bench` (contexte vierge ; **passe inter-modèles recommandée** sur `SignedCarryOp`, découpage signé `w_i > 2^(b-1)` et automate `maxROE`).
- **Prérequis / bloqueurs** : `T02`, `T04` (fusion derrière `GATE-J0`).
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 3.1, § 3.3, § 4 (`§ 4.1`–`§ 4.4`), § 5.2, § 5.6, § 6.2, § 8.2 ; `PLAN.md` v1.2 § 2.1 (`D2`, `D6`, `D10`), § 3.3 (`EXT-05`), `T06`.
- **Budget CU** : **`0,00–0,10 CU`** (*two-way* WSL 0 CU ; `<= 0,10 CU` *one-way* uniquement si `nvcc` 13.0 absent en WSL et sonde `--remote-build` requise).
- **Fichiers exacts** :
  - `[NEW]` `FibAccel/engines/cuda/Makefile`, `include/{fibc,protocol}.hpp`, `include/carry_cub.cuh`, `src/{main,takahashi,cufft_fp64}.cu`, `tests/{test_cufft_host.cpp,test_cufft_gpu.cu}`
  - `[NEW]` `FibAccel/scripts/build-cuda-wsl.sh`
  - `[MODIFY]` `FibAccel/Makefile` (cible `build-cuda`), `scripts/check-wsl.sh` (activation étape 3 : build + tests hôte/unitaires `engines/cuda` si `nvcc` présent, sinon `SKIP` explicite)
  - `[MODIFY]` `FibAccel/internal/cli/parse.go`, `internal/cli/parse_test.go` (bascule J1 `--engine auto → cuda-cufft` sur accélérateur GPU)
  - `[MODIFY]` `FibAccel/internal/cli/cmd_run.go`, `internal/cli/cmd_run_test.go` (câblage `--engine cuda-cufft` local et distant, `--allow-slow-fp64`, mapping codes worker)
  - `[MODIFY]` `FibAccel/contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` *(verrou séq. : parcours pré-vol `cuda-cufft` / `auto → cuda-cufft` / refus code `2` sur `T4|L4|G4`)*
- **Reconfirmations externes obligatoires (`EXT-05`)** :
  1. En-têtes CUDA 13.0 : confirmer retrait de `cudaDeviceProp::singleToDoublePrecisionPerfRatio` et signature exacte de `cudaDeviceGetAttribute(&perfRatio, cudaDevAttrSingleToDoublePrecisionPerfRatio, dev)`.
  2. `nvcc --version` : confirmer `-std=c++20` et `-gencode arch=compute_120,code=sm_120` (sinon consigner l'écart WSL et recourir à `--remote-build` `-arch=native` sur Colab CUDA 13.0.88).
  3. `<cufft.h>` : confirmer `cufftGetSizeMany64`/`cufftMakePlanMany64` (`long long int n[1]`, `CUFFT_D2Z`/`CUFFT_Z2D`, `cufftSetAutoAllocation(plan, 0)`, `cufftSetWorkArea`), borne `N_fft <= 2^31` (et `workSize` effectif), et liens dynamiques `libcufft`/`libzstd`.
- **Actions numérotées** :
  1. Implémenter `include/fibc.hpp` (`"FIBC"` v1, SHA-256, `libzstd` avec `ZSTD_c_checksumFlag = 1`, `top18_digits` *O*(1) depuis les limbs produits via `uint128` puis table statique `10^(2^j)` à précision adaptée à la largeur extraite `>= 320` puis `>= 576` bits — ou repli exact direct après 256 bits, `mod10e18` Horner `uint128`) et `include/protocol.hpp` (JSONL `<= 2 048` o/ligne, Miller–Rabin 7 bases + 36 `FORBIDDEN_PRIMES` → code `2`, non-tautologie, `cassini_ok`, `doubling_ok`, séquence d'export `PROOF + fflush → écriture <tmp> → exit 0`).
  2. Implémenter `src/main.cu` (`build/fib_cuda --mode cufft --n <N> [--allow-slow-fp64] [--export-bin <PATH>] [--zstd]` ; `--mode ntt` refusé code `4` jusqu'à `T09`) et `src/takahashi.cu` (`SMALL_FIB[94]`, préfixe `uint64` `nextIdx <= 92`, amorce hôte `bitlen < 10^5` suivie d'un unique H2D, 2 carrés/bit jusqu'à `i = 0` inclus avec capture `a mod p_int`/`c mod p_int` avant libération).
  3. Implémenter `src/cufft_fp64.cu` :
     - garde FP64 avant tout `cudaMalloc` : `perfRatio > 8` sans `--allow-slow-fp64` → diagnostic `stderr` + **code `4`** ;
     - budget VRAM pré-vol sans double comptage de `V_guard = 1 GiB` : `V_alloc,cufft = 2*(8*N_fft + 16) + max(workSize_fwd, workSize_inv) + align256(ceil(1.5*S)) + W_carry <= min(0.92*free_bytes, free_bytes - V_guard)` avec `W_carry = 10*N_ext + temp_storage_CUB(N_ext)` et `N_ext = N_fft + 6` → **code `4`** si dépassé *(sur 80 GiB sous `W_carry` non tuilé : `N_fft = 2^29` `10^10` consomme `14,21 GiB` hors `workSize` et `N_fft = 2^30` `~2,17 × 10^10` consomme `28,62 GiB` ; atteindre `N_fft = 2^31` `~4,0 × 10^10` exige `workSize < 15,8 GiB` mesuré en `EXT-05`, ou tuilage `B_tile = 256` / in-place)* ;
     - table `b(N_fft)` (`18..13`), découpage signé équilibré dans `[-2^(b-1)+1, 2^(b-1)]` via la règle stricte **`w_i = x_i + c_i > 2^(b-1)`** (`c_L == 0` prouvé) résolue via CUB (`E[d^2]` / 4), plans 64 bits `CUFFT_D2Z`/`CUFFT_Z2D` partageant 1 workspace, carré ponctuel fusionné avec `1 / N_fft`, libération des anciens plans ;
     - garde `maxROE` stricte avec `maxAbsVal = max_i fabs(val_i) < (double)(1ULL << 52)` (ferme l'angle mort IEEE 754 `ULP >= 1` et garantit `|r_i| < 2^53`) : **tester `!isfinite(maxROE) || !isfinite(maxAbsVal)` EN PREMIER → avortement immédiat code `3`** (zéro `COMMIT`, zéro reprise) ; sinon si `maxROE >= 0.40 || maxAbsVal >= (double)(1ULL << 52)`, reprise `b ← b - 1` depuis `(a, c)` intacts si `b > 10` et `< 3` reprises (avec revérification VRAM → code `4`), sinon avortement **code `3`**.
  4. Implémenter `SignedCarryOp` dans `include/carry_cub.cuh` (`N_ext = N_fft + 6`, 6 tranches de `b` bits par décalage plancher, `s_i` → `lo_i`/`hi_i` → `e_i`, encodage 6 bits `uint8_t`, `INIT_SIGNED = 0x24`, opérateur associatif **non commutatif** dans `cub::DeviceScan::ExclusiveScan`, assertion des 6 mots de garde et retenue finale strictement nuls → sinon code `3`).
  5. Écrire `engines/cuda/Makefile` et `scripts/build-cuda-wsl.sh` : fatbinary `-std=c++20 -O3 -gencode arch=compute_75,code=sm_75 -gencode arch=compute_80,code=sm_80 -gencode arch=compute_89,code=sm_89 -gencode arch=compute_90,code=sm_90 -gencode arch=compute_120,code=sm_120 -gencode arch=compute_90,code=compute_90 --cudart static -lcufft -lzstd` + cible `remote-build` (`-std=c++20 -O3 -arch=native --cudart static -lcufft -lzstd`).
  6. Mettre à jour `scripts/check-wsl.sh`, `Makefile`, `internal/cli/parse.go` (bascule J1 `--engine auto → cuda-cufft` sur GPU), `internal/cli/cmd_run.go` (support `--target local --engine cuda-cufft` → `build/fib_cuda` local ou code `4` si absent), `contracts/feature_map.md` et `.agents/skills/fibaccel-verify/SKILL.md`.
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : log de build `nvcc` 0 avertissement, sortie `test_cufft_host` (19 683 triplets `SignedCarryOp`, `F(1674)` à `b=14`, automate `maxROE`/`NaN`/`2^52`), sortie `make check-wsl` et verdicts `EXT-05`.
  - `IA-R2` (*Usage réel*) : exécuter via `fibaccel-verify` les parcours compilés `auto → cuda-cufft`, refus pré-vol code `2` sur `T4|L4|G4` (0 CU) et `--target local --engine cuda-cufft` (code `4` propre si absent).
  - `IA-R3` (*Grader vierge*) : `qa-bench` (passe inter-modèles recommandée) audite `SignedCarryOp` (ordre non commutatif `left`/`right`), le test `!isfinite(...)` avant toute reprise, l'absence de double comptage de `V_guard` et l'absence de tout relâchement `--allow-slow-fp64` implicite.
  - `IA-R4` (*One-Way*) : aucune exécution Colab sans nécessité `EXT-05` (`<= 0,10 CU` plafonné) ; fusion bloquée derrière `GATE-J0`.
  - `IA-R5` (*Check déterministe*) : prouver **rouge → vert** l'échec de `test_cufft_host` sur inversion d'arguments `SignedCarryOp` ou injection `NaN`/`maxAbsVal >= 2^52` ; zéro commentaire d'excuse sur la tolérance FP64.
- **Seams TDD et tests exacts** : `test_cufft_host.cpp` (0 CU : table `b(N_fft)`, découpage signé incluant les cas de bord **`2^(2b-1) - 1`** et **`F(1674)` à `b = 14`** vérifiant `c_L == 0`, associativité exhaustive de `SignedCarryOp` sur les `27^3 = 19 683` triplets + non-commutativité + `0x24` + 6 mots de garde, automate `maxROE` vérifiant `0.39` OK / `0.40` reprise / `maxAbsVal >= 2^52` reprise puis code `3` / `NaN`/`+Inf` code `3` immédiat sans reprise / 3 échecs code `3`, `perfRatio ∈ {2, 8, 32, 64}`, `V_alloc,cufft`/`W_carry`, JSONL & Miller–Rabin 7 bases), `parse_test.go` (`auto → cuda-cufft` J1), `test_cufft_gpu.cu` (parité SHA-256 `0..10^8` + 26 dorés, exécuté si GPU local sinon en `T07`).
- **Commandes de validation** :
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel
  make build-cuda && make -C engines/cuda test-host && make check-wsl
  ```
- **Critères d'acceptation** : `EXT-05` reconfirmé ; `build/fib_cuda` compilé (ou `--remote-build` validé) sans avertissement ; 100 % tests hôte verts ; `make check`, `make check-wsl`, `fibaccel-verify` et *Grader* vierge verts.
- **Message de commit suggéré** : `feat(cuda): implement cuda-cufft FP64 R2C engine with SignedCarryOp and maxROE guard (T06)`

---

#### `T07` — Validation et banc `cuda-cufft` sur `A100` 80 Go / `H100`

- **Rôle** : `colab-ops` (`deploy.go` `--remote-build`) + `go-core` (`cmd_run.go` câblage `--remote-build` & tests pré-vol) + `qa-bench` (*Grader* vierge du code Go avant GPU, puis banc session chaude GPU et `docs/audits/j1-cuda-cufft.md`) + `orchestrator` (**revue factuelle à contexte vierge** de `docs/audits/j1-cuda-cufft.md` + mise à jour `CONTEXT.md` `J1→J2`).
- **Prérequis / bloqueurs** : `T05`, `T06`.
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 3.3, § 3.5, § 5.2, § 5.5, § 5.6, § 8.1 ; `PLAN.md` v1.2 § 2.1 (`D2`, `D8`), § 3.3 (`EXT-04`–`EXT-06`), `T07`, § 5.3.
- **Budget CU** : **`1,50–3,50 CU`** (*one-way door* GPU `IA-R4` : `1,50–2,00 CU` `A100` 80 Go 12–16 min + `+1,50 CU` passe optionnelle `H100` 5 min ; plafond J1 = `5,00 CU`).
- **Fichiers exacts** :
  - `[MODIFY]` `FibAccel/internal/cli/cmd_run.go`, `internal/cli/cmd_run_test.go` (câblage Colab `--remote-build` et tests de non-régression pré-vol code `2` à 0 CU sur `T4|L4|G4` avec `--engine auto` ou `cuda-cufft` sans `--allow-slow-fp64`)
  - `[MODIFY]` `FibAccel/internal/colab/deploy.go`, `internal/colab/deploy_test.go` (déploiement fatbinary `build/fib_cuda` + chaîne `--remote-build` `colab --auth=adc ssh -s <name> -- tar ...` + `make -C engines/cuda remote-build`, erreur `nvcc` → `SessionGuard.Close()` + code `4`)
  - `[NEW]` `FibAccel/docs/audits/j1-cuda-cufft.md`
  - `[MODIFY]` `FibAccel/CONTEXT.md` (index minimal `J1→J2`, zéro prose de règles)
  - `[MODIFY]` `FibAccel/contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` *(verrou séq. : parcours pré-vol `--remote-build`)*
- **Reconfirmations externes obligatoires (`EXT-04`, `EXT-05`, `EXT-06`)** :
  - Sur VM GPU Colab réelle : `nvidia-smi`, `nvcc --version`, `ldd --version` (`libc6` 2.39), `dpkg -l | grep -E 'cufft|zstd|cuda-cccl'`, `lscpu`, `free -h`, `perfRatio = 2` réel sur `A100` (et `H100` si exécutée), taux CU/h réel `colab --auth=adc usage`, médianes/p95 (`compute_ms` pur, `wall_ms` chaud/froid) et `maxROE` observé à `10^8..10^10`.
- **Actions numérotées** :
  1. Implémenter et tester côté Go (0 CU, `CommandRunner` simulé) : câblage `--remote-build` dans `deploy.go` et `cmd_run.go` (avec `--auth=adc` avant `ssh`), non-régression du refus pré-vol code `2` sur `T4|L4|G4` (0 appel `colab new`, avec `--engine auto` basculé en `T06` ou `cuda-cufft`), et mise à jour de `contracts/feature_map.md` + `.agents/skills/fibaccel-verify/SKILL.md`. Passer la revue *Grader* vierge (`qa-bench`) avant d'ouvrir la VM GPU.
  2. Ouvrir **une seule session chaude** `A100` 80 Go (`--high-mem --session fibaccel-j1 --keep`) et exécuter en série : relevés système + `test_cufft_gpu` + parité SHA-256 `../FibGo/fibcalc` (`0..10^8` + 26 dorés) + contrôle négatif code `3` + campagne `bench` `10^8, 10^9, 10^10` (`--warmup 1 --runs 5`) + un run `--remote-build` à `n = 10^8` sur la même session chaude.
  3. **Fermer explicitement la session réutilisée** (`colab --auth=adc stop -s fibaccel-j1` — `fibaccel` ne détruit jamais une session `--session` préexistante même sans `--keep`), contrôler `fibaccel colab status` vide (`0` orphelin) et relever `colab --auth=adc usage`.
  4. Rédiger `docs/audits/j1-cuda-cufft.md` : tableau comparatif mesuré `FibGo` v5.1.0 vs `cpu-flint` (J0) vs `cuda-cufft` `A100` 80 Go, `maxROE`, taux CU/h réel et preuve du croisement dès `n >= 10^9` ; soumettre à la revue factuelle en contexte vierge d'`orchestrator`, qui met à jour `CONTEXT.md` (index minimal `J1→J2`, zéro règle en prose).
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : parité SHA-256 GPU `0..10^8`, certificats `10^9`/`10^10` avec `maxROE < 0,40`, sortie du contrôle négatif code `3`, capture brute `--out`, `colab status` vide et `cu_delta <= 3,50 CU`.
  - `IA-R2` (*Usage réel*) : exécuter sur le vrai binaire le refus pré-vol `T4` code `2` (0 CU) et la campagne `A100` réelle + `--remote-build`.
  - `IA-R3` (*Grader vierge*) : `qa-bench` audite le code Go avant provisionnement ; `orchestrator` audite en contexte vierge chaque chiffre de `docs/audits/j1-cuda-cufft.md` contre la capture brute et vérifie la non-substituabilité des estimations § 3.5.
  - `IA-R4` (*One-Way*) : session `A100` (`~7,52 CU/h`) verrouillée par pré-vol 0 CU, `trap` de fermeture obligatoire sur `fibaccel-j1` et plafond `J1 <= 5,00 CU` (recalibrage obligatoire si taux CU/h réel > `+25 %`).
  - `IA-R5` (*Check déterministe*) : test Go permanent bloquant tout appel `colab new` sur `T4|L4|G4` + `cuda-cufft` sans `--allow-slow-fp64` ; tout écart `EXT-04`/`EXT-05` converti en check rouge → vert.
- **Seams TDD et tests exacts** : tests Go 0 CU (`cmd_run_test.go`, `deploy_test.go` : pré-vol code `2` sur `T4`/`L4`/`G4`, échec `nvcc` → code `4` + `guard.Close()`) + validation GPU réelle (`10^8` SHA-256, `10^9`/`10^10` certificats `< 2 Ko` + `FibGo` `mod10e18`).
- **Commandes de validation** :
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel
  make check && make check-wsl
  ./build/fibaccel run --target colab --accelerator T4 --engine cuda-cufft 1000000; echo "exit=$?" # attendu: 2 (0 CU)
  TMP_DIR="$(mktemp -d)"; trap 'colab --auth=adc stop -s fibaccel-j1 2>/dev/null || true; rm -rf "$TMP_DIR"' EXIT
  FIBGO_BIN="../FibGo/fibcalc"
  [ -x "$FIBGO_BIN" ] || { go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc; FIBGO_BIN="$TMP_DIR/fibcalc"; }
  ./build/fibaccel bench --target colab --accelerator A100 --high-mem --engine cuda-cufft \
    --session fibaccel-j1 --keep --fibgo-bin "$FIBGO_BIN" --warmup 1 --runs 5 \
    --out "$TMP_DIR/j1-cuda-cufft-raw.txt" 100000000 1000000000 10000000000
  ./build/fibaccel run --target colab --accelerator A100 --high-mem --engine cuda-cufft \
    --session fibaccel-j1 --remote-build --fibgo-bin "$FIBGO_BIN" 100000000
  colab --auth=adc stop -s fibaccel-j1 # obligatoire: fibaccel ne detruit jamais une --session reutilisee
  ./build/fibaccel colab status # attendu: 0 session active, 0 orphelin
  ```
- **Critères d'acceptation** : parité SHA-256 `0..10^8` + 26 dorés ; certificats `10^9`/`10^10` avec `maxROE < 0,40` ; croisement net mesuré consigné dans `docs/audits/j1-cuda-cufft.md` et recoupé en contexte vierge (`orchestrator`) ; pré-vol code `2` et `--remote-build` prouvés ; **0 orphelin**.
- **Message de commit suggéré** : `feat(colab): wire cuda-cufft remote-build/preflight and record J1 A100 audit (T07)`

---

#### `GATE-J1` — Barrière de clôture du Jalon J1 (Séquentielle au repos)

- **Rôle** : `qa-bench` + `orchestrator` (revue factuelle vierge `j1` + contrôle index `CONTEXT.md`).
- **Budget CU** : **`0,00 CU`** (cumul `J0+J1 <= 5,50 CU`).
- **Vérifications bloquantes avant `T08`** :
  1. `scripts/check.ps1` (Windows PS 5.1) et `make check-wsl` (WSL) 100 % verts (couverture `>= 90,0 %`, 0 alerte lint, 0 CVE, bijection `arch_test.go` 9 arêtes, `invariants_test.go` vert).
  2. Rejeu compilé `.agents/skills/fibaccel-verify/SKILL.md` sur `contracts/feature_map.md` (scénarios `J0`–`J1`, `IA-R2`).
  3. `docs/audits/j1-cuda-cufft.md` complet et approuvé en revue factuelle vierge (`IA-R3` : `EXT-04`/`EXT-05`/`EXT-06` fermés pour `cufft`, `maxROE < 0,40`, SHA-256 `10^8`, croisement `>= 10^9`).
  4. `fibaccel colab status` : **0 session active, 0 orphelin `[?]`** ; `git status --short ../FibGo ../FibPolyglotte` vide ; contrôle que `CONTEXT.md` (index minimal `J1→J2` mis à jour en `T07`, zéro prose de règles) et le tableau § 7 sont à jour.

---

### Jalon J2 — Moteur phare déterministe `cuda-ntt` 2×64 bits + CRT + CUB (`T08`–`T10`, `GATE-J2`)

> **Objectifs / Critères couverts** : `O3`, `O4` *(plus `O5*` en soutien)* · `A3`, `A5`, `A7` *(en soutien `A7*` sur tickets, clôturé au gate)*.
> **Prérequis d'entrée** : `GATE-J1` vert. *(En Mode B, le codage local 0 CU de `T08` sur `primes_ntt.cuh`/`ntt_2p64.cu` peut démarrer en worktree isolé après `T06`, mais fusion et exécution GPU restent bloquées derrière `GATE-J1` et la passe *Grader* vierge `IA-R3`.)*
> **Plafond CU du jalon** : **`12,00 CU`** (cumul `J0+J1+J2 <= 17,50 CU`).

#### `T08` — Noyaux CUDA NTT 2 premiers 64 bits (`p1`, `p2`)

- **Rôle** : `cuda-eng` · **Grader (`IA-R3`)** : `qa-bench` (contexte vierge ; **passe inter-modèles recommandée** sur réduction modulaire PTX `p1`/`p2`, 3 passes `p2` et racines primitives).
- **Prérequis / bloqueurs** : `T06` (fusion et GPU derrière `GATE-J1`).
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 3.4, § 6.2, § 8.2 ; `PLAN.md` v1.2 `T08`.
- **Budget CU** : **`0,00–0,25 CU`** (*two-way* WSL 0 CU ; `0,15–0,25 CU` *one-way* uniquement si validation `test-ntt-gpu` sur 1 session courte `T4`/`L4` de 8–10 min).
- **Fichiers exacts** :
  - `[NEW]` `FibAccel/engines/cuda/include/primes_ntt.cuh`, `src/ntt_2p64.cu`, `tests/test_ntt_2p64.cu`
  - `[MODIFY]` `FibAccel/engines/cuda/Makefile`, `scripts/build-cuda-wsl.sh` (inclusion `ntt_2p64.cu` et cible `test-ntt`)
- **Reconfirmations externes** : Aucune nouvelle famille (réutilise le fatbinary `nvcc` 13.0 multi-architectures déjà reconfirmé en `T06`/`EXT-05`).
- **Actions numérotées** :
  1. Définir dans `include/primes_ntt.cuh` les constantes exactes vérifiées (`PRD.md` § 3.4) :
     - `P1 = 0xffffffff00000001ULL` (`2^64 - 2^32 + 1`, `G1 = 7`, `OMEGA1_2_31 = 0x400a7f755588e659ULL`, `OMEGA1_2_32 = 0x185629dcda58878cULL`, `v2(p1 - 1) = 32`, `3 * 2^32 | (p1 - 1)`) ;
     - `P2 = 0xfffffffc00000001ULL` (`2^64 - 2^34 + 1`, `G2 = 10`, `OMEGA2_2_31 = 0x109a4b1be22afbb7ULL`, `OMEGA2_2_32 = 0x805ff23193e9a2a6ULL`, `OMEGA2_2_34 = 0x7d8837688c46c287ULL`, `v2(p2 - 1) = 34`, `9 * 2^34 | (p2 - 1)`) ;
     - inverses CRT `P2_INV_MOD_P1 = 0x0000000055555555ULL` (31 bits exact) et `P1_INV_MOD_P2 = 0xfffffffbaaaaaaadULL` ;
     - arithmétique `addmod`/`submod`/`mulmod` pour `p1` (réduction `2^64 ≡ 2^32 - 1`, `2^96 ≡ -1` via PTX `mul.hi.u64`/`addc.cc.u64`, miroir `__uint128_t` hôte) et `p2` (**3 passes** de repliement exact `ε2 = 2^34 - 1` : `128 → 98 → 69 → 64` bits + retenue `∈ {0, 1}`, suivies du repli final `+ hi3 * ε2` et d'une soustraction conditionnelle de `p2`), sortie canonique dans `[0, P_j - 1]`.
  2. Implémenter dans `src/ntt_2p64.cu` le dépaquetage `64 → 48` bits (3 limbs ↔ 4 mots 48 b, alignement 192 b), zéro-padding acyclique `L <= N / 2`, `N = 2^k <= 2^31` (capacité `103,08 Gbits`, **`n <= 1,4847 × 10^11`**, `L * (2^48 - 1)^2 < 2^126 ≈ 0,2500000003 * P < p1 * p2`).
  3. Implémenter NTT / INTT 4-step / 6-step **sur place** (`N = N1 * N2`, `W_twiddles(N) <= 32 * ceil(sqrt(N))` o `< 2 MiB` à `N = 2^31`) avec **carré ponctuel fusionné à `N^-1 mod p_j`**, dans un tampon `8*N` o par premier, conçu de façon modulaire pour le facteur radix-3 (`3 · 2^k`) de `T11`.
  4. Compiler le fatbinary `sm_75;sm_80;sm_89;sm_90;sm_120` + `compute_90` sans avertissement (`--ptxas-options=-v` inspecté).
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : log `nvcc --ptxas-options=-v` 0 avertissement, résultats `test_ntt_2p64` (100 000 paires vs `__uint128_t`, ordres `ω`, `INTT(NTT(a)) == a`, convolution saturée `2^48 - 1`).
  - `IA-R2` (*Usage réel*) : exécution directe des binaires de test compilés (`test-ntt-host` et `test-ntt-gpu` si GPU/session courte disponible) sans aucun mock des noyaux arithmétiques.
  - `IA-R3` (*Grader vierge*) : `qa-bench` (passe inter-modèles recommandée) vérifie en session vierge que l'oracle de test utilise exclusivement `(__uint128_t)a * b % P` et la convolution naïve `O(L^2)` (non-tautologie), et vérifie la complétude des 3 passes de réduction mod `p2` sur les pires cas `P2 - 1`.
  - `IA-R4` (*One-Way*) : session courte `T4`/`L4` plafonnée à `<= 0,25 CU` si déclenchée ; fusion bloquée derrière `GATE-J1`.
  - `IA-R5` (*Check déterministe*) : `static_assert` sur les constantes `p1`/`p2`/bornes `< P1 * P2` et `W_twiddles(N)` prouvés **rouge → vert** sur perturbation d'un bit de racine ou d'une passe `p2`.
- **Seams TDD et tests exacts (`test_ntt_2p64.cu`)** : `mulmod`/`addmod`/`submod` vs `(__uint128_t)a*b % P` sur frontières (`0`, `1`, `2^32-1`, `2^32`, `2^34`, `2^63`, `P-2`, `P-1`) + 100 000 paires déterministes ; ordres des racines `ω^{2^30} == P-1`, `ω^{2^31} == 1` ; `INTT(NTT(a)) == a` pour `N ∈ {2^4, 2^10, 2^16, 2^20, 2^22}` ; convolution acyclique exacte vs `O(L^2)` sur `a[i] = 2^48 - 1` ; `static_assert` borne `< P1 * P2` et `W_twiddles(N) <= 32 * ceil(sqrt(N))`.
- **Commandes de validation** :
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel
  make build-cuda && make -C engines/cuda test-ntt-host && make check-wsl
  ```
- **Critères d'acceptation** : fatbinary `sm_75..sm_120` sans avertissement ; 100 % tests arithmétiques, racines, inversion et convolution saturée verts ; `W_twiddles` borné ; passe *Grader* vierge `PASS`.
- **Message de commit suggéré** : `feat(cuda): implement 2-prime 64-bit 4-step NTT kernels (p1, p2) and unit tests (T08)`

---

#### `T09` — Reconstruction CRT `uint128`, `CarryOp` CUB et VRAM 2 tampons

- **Rôle** : `cuda-eng` (CRT + CUB + `--mode ntt`) + `go-core` (`parse.go` bascule `--engine auto → cuda-ntt`, `cmd_run.go`) · **Grader (`IA-R3`)** : `qa-bench` (contexte vierge ; **passe inter-modèles recommandée** sur CRT, `CarryOp` non commutatif, Takahashi `±2` et ordonnancement VRAM 2 tampons).
- **Prérequis / bloqueurs** : `T07`, `T08`.
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 3.4, § 4.2, § 5.2, § 5.6, § 8.2 ; `PLAN.md` v1.2 § 2.1 (`D2`, `D6`), `T09`, § 5.3.
- **Budget CU** : **`0,30–0,60 CU`** (*one-way door* GPU économique `IA-R4` : 1 session chaude `L4` 24 Go ou `T4` 16 Go de 12–20 min à `~1,07–1,71 CU/h`).
- **Fichiers exacts** :
  - `[MODIFY]` `FibAccel/engines/cuda/include/carry_cub.cuh` (`CarryOp` `uint8_t`, `INIT = 0x01`, `B_tile = 256`, Takahashi `±2`)
  - `[NEW]` `FibAccel/engines/cuda/src/crt_carry.cu`, `tests/test_crt_carry.cu`
  - `[MODIFY]` `FibAccel/engines/cuda/src/takahashi.cu`, `src/main.cu`, `engines/cuda/Makefile`, `scripts/build-cuda-wsl.sh`
  - `[MODIFY]` `FibAccel/internal/cli/parse.go`, `internal/cli/parse_test.go` (bascule normative `--engine auto → cuda-ntt` sur accélérateur GPU)
  - `[MODIFY]` `FibAccel/internal/cli/cmd_run.go`, `internal/cli/cmd_run_test.go` (câblage `--engine cuda-ntt` Colab et `--target local --engine cuda-ntt`)
  - `[MODIFY]` `FibAccel/contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` *(verrou séq. : parcours `auto → cuda-ntt`, refus OOM code `4` à `10^11` sur `L4`/`T4`)*
- **Reconfirmations externes** : Aucune nouvelle famille (validation fonctionnelle sur `L4`/`T4`).
- **Actions numérotées** :
  1. Implémenter dans `src/crt_carry.cu` la reconstruction CRT `uint128` fusionnée après INTT(`p2`), forme optimisée sans pré-réduction (`diff = (r1 >= r2) ? (r1 - r2) : (r1 + P1 - r2)`, `k = mulmod_p1(diff, 0x0000000055555555ULL)`, `x = (__uint128_t)r2 + (__uint128_t)k * P2`), découpage 3 tranches 48 bits, `s_i`, `low_i`, `hi_i`, `d_i ∈ [0, 2^48 + 1]`, bits mutuellement exclusifs `G_i` et `P_i`.
  2. Implémenter `CarryOp` (`uint8_t`, `bit 0 = P`, `bit 1 = G`, `INIT = 0x01`, associatif **non commutatif** : `g = rg | (rp & lg)`, `p = rp & lp`), scan tuilé `B_tile = 256` (`T = ceil(N / 256)`) via `cub::DeviceScan::ExclusiveScan` (`W_cub(N) <= 160 MiB` à `N = 2^31`, `<= 240 MiB` à `N = 3 · 2^30`, incluant `W_halo(N) = 16 * ceil(N / 256)` o pour les halos inter-tuiles de `c^2`), retenue finale `c_out = (CarryOp(scan_out[T - 1], tile_summary[T - 1]) >> 1) & 1u`, assertion `c_out == 0` sur `a^2` (sinon code `3`), repaquetage `48 → 64` bits.
  3. Implémenter les combinaisons linéaires de Takahashi sur `M = ceil(bitlen(4*S_a + 2)/64)` limbs `uint64_t` (`F(2k - 1) = S_a + S_c` ; `F(2k + 1) = 4*S_a - S_c + 2*(-1)^k` avec `k` pair `sa4[0] |= 2ULL` + `INIT = 0b10` et `k` impair `inv_sc[0] -= 1ULL` + `INIT = 0b01`, assertion `c_out == 1` ; `F(2k) = F(2k + 1) - F(2k - 1)`, `c_out == 1`).
  4. Implémenter l'ordonnancement VRAM à **2 tampons *in-place*** (`d_ntt1`, `d_ntt2` = `16*N` o) : `a^2` → **libérer `a` après dépaquetage dans `d_ntt2` (et capture obligatoire de `a mod p_int` au pas `i = 0`) AVANT l'allocation/écriture de `S_a`** (maintient strictement le pic opérandes à `1,5 * S`) ; `c^2` → capturer `c mod p_int` au pas `i = 0`, **sauvegarder les 2 mots de halo par tuile (`W_halo(N) = 16 * ceil(N / 256)` compté dans `W_cub(N)`) avant l'écriture *in-place* de `S_c` (`<= 6*N < 8*N` o) dans `d_ntt1`** (évite toute course inter-blocs), libérer `c`, utiliser `d_ntt2` pour les combinaisons linéaires. Garde pré-allocation `V_alloc,ntt(N, S) = 16*N + align256(ceil(1.5*S)) + W_twiddles(N) + W_cub(N) <= min(0.92*free_bytes, free_bytes - V_guard)` (hors `V_guard = 1 GiB`) → diagnostic `stderr` + **code `4`**.
  5. Activer `--mode ntt` dans `main.cu` (`max_roe: null`), basculer `--engine auto → cuda-ntt` sur GPU dans `internal/cli/parse.go` + `cmd_run.go` (en maintenant code `2` sur `--engine cuda-cufft` explicite avec `T4|L4|G4` sans `--allow-slow-fp64`, et en activant `--target local --engine cuda-ntt`), et mettre à jour `contracts/feature_map.md` + `.agents/skills/fibaccel-verify/SKILL.md`.
  6. Passer la revue *Grader* vierge (`qa-bench`) sur le code C++/CUDA et Go avant d'ouvrir la VM, puis valider en 1 session chaude `L4` (ou repli `T4`) : `test_crt_carry`, parité SHA-256 `../FibGo/fibcalc` `0..10^8` + 26 dorés, certificats `10^9` et `10^10` (`max_roe: null`, `cassini_ok: true`, `doubling_ok: true`), refus pré-allocation code `4` à `n = 10^11`, fermeture immédiate et 0 orphelin.
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : résultats `test_crt_carry`, SHA-256 `0..10^8` concordant avec `../FibGo/fibcalc`, certificats `< 2 Ko` `10^9`/`10^10` (`max_roe: null`), sortie code `4` à `10^11` sur `L4`/`T4` et `colab status` vide.
  - `IA-R2` (*Usage réel*) : exécuter `build/fibaccel run --engine cuda-ntt` (`10^8`, `10^10`, refus `10^11` → code `4`) et `fibaccel-verify` sur `contracts/feature_map.md`.
  - `IA-R3` (*Grader vierge*) : `qa-bench` (passe inter-modèles recommandée) audite l'ordre de libération `a` avant `S_a`, la sauvegarde `W_halo` avant écriture *in-place* `S_c`, l'unicité `CarryOp` non commutatif, le cas limite `~S_c[0] = 6` et l'injection de faute `S_a`/`S_c` → `doubling_ok = false` → code `3`.
  - `IA-R4` (*One-Way*) : validation sur GPU économique (`L4`/`T4`, `<= 0,60 CU`) avant tout déblocage `A100`/`G4`/`H100` ; `trap` de fermeture obligatoire sur `fibaccel-j2-val`.
  - `IA-R5` (*Check déterministe*) : prouver **rouge → vert** la détection d'une faute injectée dans `S_a`/`S_c` (code `3`) et la garde pré-allocation `V_alloc,ntt` (code `4`).
- **Seams TDD et tests exacts (`test_crt_carry.cu`)** : CRT forme optimisée vs canonique (`r1 >= P2`, `0xfffffffbaaaaaaad`) sur `{0, 1, P2-1, P2, P1-1, P1, P-1}` + 10 000 valeurs ; `CarryOp` 27 triplets + non-commutativité + propagation `> 3 * B_tile` ; Takahashi `±2` `k` pair/impair incluant **`c = 0, 1` ET un carré à `S_c[0]` proche de `UINT64_MAX` (ex. `S_c[0] = 0xFFFFFFFFFFFFFFF9`, `~S_c[0] = 6`)** pour exercer le minimum exact atteignable `~S_c[0] = 6` (borne suffisante `>= 2` prouvée mod 4 en `PRD.md` § 3.4) ; faute injectée dans `S_a`/`S_c` → `doubling_ok = false` → code `3` ; `V_alloc,ntt` exact sur les 6 lignes du tableau VRAM (`PRD.md` § 3.4) ; `parse_test.go` (`auto → cuda-ntt` J2).
- **Commandes de validation** :
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel
  make build-cuda && make -C engines/cuda test-crt-host && make check && make check-wsl
  TMP_DIR="$(mktemp -d)"; trap 'colab --auth=adc stop -s fibaccel-j2-val 2>/dev/null || true; rm -rf "$TMP_DIR"' EXIT
  FIBGO_BIN="../FibGo/fibcalc"
  [ -x "$FIBGO_BIN" ] || { go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc; FIBGO_BIN="$TMP_DIR/fibcalc"; }
  ./build/fibaccel run --target colab --accelerator L4 --engine cuda-ntt --session fibaccel-j2-val --keep --fibgo-bin "$FIBGO_BIN" 100000000
  ./build/fibaccel run --target colab --accelerator L4 --engine cuda-ntt --session fibaccel-j2-val --keep --fibgo-bin "$FIBGO_BIN" 10000000000
  ./build/fibaccel run --target colab --accelerator L4 --engine cuda-ntt --session fibaccel-j2-val --fibgo-bin "$FIBGO_BIN" 100000000000; echo "exit=$?" # attendu: 4
  colab --auth=adc stop -s fibaccel-j2-val
  ./build/fibaccel colab status # attendu: 0 session
  ```
- **Critères d'acceptation** : parité SHA-256 `0..10^8` + 26 dorés ; certificats `10^9`/`10^10` validés sur `L4`/`T4` ; refus VRAM code `4` à `10^11` ; `--engine auto` → `cuda-ntt` ; `make check`, `make check-wsl`, `fibaccel-verify` et *Grader* vierge verts ; **0 orphelin**.
- **Message de commit suggéré** : `feat(cuda): add uint128 CRT, CUB CarryOp, 2-buffer VRAM scheduler and enable cuda-ntt default (T09)`

---

#### `T10` — Banc comparatif multi-GPU (`A100` / `G4` / `H100`) et ADR `H100`

- **Rôle** : `qa-bench` (bancs séquentiels en session chaude + `j2-cuda-ntt-compare.md`) + `cuda-eng` (`ADR-0002`) + `orchestrator` (**revue factuelle à contexte vierge** de `j2-cuda-ntt-compare.md`, co-revue `ADR-0002` et mise à jour `CONTEXT.md` `J2→J3`).
- **Prérequis / bloqueurs** : `T07`, `T09`.
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 3.5, § 8.1, § 10 ; `PLAN.md` v1.2 § 2.2 (`ADR-0002`), § 3.3 (`EXT-04`, `EXT-06`), `T10`, § 5.3.
- **Budget CU** : **`5,00–8,00 CU`** (*one-way door* GPU premium + ADR `IA-R4` : `A100` ~10 min `1,25 CU` + `G4` ~10 min `1,48 CU` + `H100` ~8–12 min `2,41–3,61 CU` + marge `--remote-build` ; plafond J2 = `12,00 CU`).
- **Fichiers exacts** :
  - `[NEW]` `FibAccel/docs/audits/j2-cuda-ntt-compare.md`
  - `[NEW]` `FibAccel/docs/adr/0002-h100-specialization.md`
  - `[MODIFY]` `FibAccel/CONTEXT.md` (index minimal `J2→J3`, zéro prose de règles)
- **Reconfirmations externes obligatoires (`EXT-04`, `EXT-06`)** :
  - Matériel réel `A100` 80 Go (`--high-mem`), `G4` 96 Go (`RTX PRO 6000 Blackwell`, `sm_120`, `perfRatio = 64`), `H100` 80 Go (`sm_90`, `perfRatio = 2`) : `nvidia-smi`, `lscpu`, `free -h`, `nvcc --version`, exécution fatbinary vs `--remote-build`.
  - Taux CU/h réels par GPU (`colab --auth=adc usage` avant/après chaque session) et latences mesurées (`compute_ms`, `wall_ms` chaud/froid) à `10^8, 10^9, 10^10`, incluant `R_H100(10^9)` et `R_H100(10^10)`.
- **Actions numérotées** :
  1. Exécuter **strictement en série** (1 GPU actif à la fois, arrêt immédiat + `fibaccel colab status` entre chaque accélérateur) :
     - `A100` 80 Go (`--high-mem`, `cuda-ntt`, `10^8 10^9 10^10`, `--warmup 1 --runs 5`) ;
     - `G4` 96 Go (`cuda-ntt`, `10^8 10^9 10^10`, `--warmup 1 --runs 5`) ;
     - `H100` 80 Go : **1 seule session chaude partagée** (`--session fibaccel-j2-h100 --keep`) exécutant `cuda-ntt` puis `cuda-cufft` sur `10^8 10^9 10^10`, puis arrêt explicite immédiat (`colab --auth=adc stop -s fibaccel-j2-h100`).
     *(En cas d'indisponibilité `HTTP 412`/`429` après 2 essais espacés, appliquer le plan de repli § 5.3.)*
  2. Vérifier la concordance **à l'octet près** des `sha256` `"FIBC"` v1 entre `cpu-flint` (J0), `cuda-cufft` (J1) et `cuda-ntt` (`A100`/`G4`/`H100`) sur `10^8`, `10^9` et `10^10`.
  3. Rédiger `docs/audits/j2-cuda-ntt-compare.md` (médianes/p95, débits effectifs, taux CU/h mesurés, `Cost_CU(GPU, 10^10)`, matrice de concordance `sha256`, matériel) et trancher `docs/adr/0002-h100-specialization.md` selon la partition logique fermée du § 2.2 ; soumettre les deux documents à la revue factuelle en contexte vierge d'`orchestrator`, qui met à jour `CONTEXT.md` (index minimal `J2→J3`, zéro règle en prose).
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : captures `--out` des 3 GPUs, matrice de concordance `sha256` 100 % identique entre moteurs `10^8..10^10`, calcul explicite `R_H100`/`Cost_CU`, `colab status` vide après chaque session.
  - `IA-R2` (*Usage réel*) : exécution réelle `fibaccel bench` sur les 3 accélérateurs cibles et vérification inter-moteurs sur les mêmes `N`.
  - `IA-R3` (*Grader vierge*) : `orchestrator` vérifie en contexte vierge que chaque chiffre de `j2-cuda-ntt-compare.md` correspond à la capture brute et que le verdict `ADR-0002` suit exactement la priorité 1 → 2 → 3 → 4 du § 2.2 (aucune rationalisation hors partition).
  - `IA-R4` (*One-Way*) : double porte à sens unique — dépense CU premium (`5,00–8,00 CU`, arrêt dur cumulé `30,00 CU`, alerte `25,00 CU`) et arbitrage `ADR-0002` (approbation humaine requise avant *Accepted*).
  - `IA-R5` (*Check déterministe*) : toute divergence matérielle/ABI `G4`/`H100` (`EXT-04`) est convertie en test ou garde de build avant `T11`.
- **Seams TDD et tests** : concordance déterministe inter-moteurs `sha256` et 8 défis sur `10^8..10^10`, 0 session orpheline après chacune des 3 sessions.
- **Commandes de validation** :
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel
  TMP_DIR="$(mktemp -d)"; trap 'colab --auth=adc stop -s fibaccel-j2-h100 2>/dev/null || true; rm -rf "$TMP_DIR"' EXIT
  FIBGO_BIN="../FibGo/fibcalc"
  [ -x "$FIBGO_BIN" ] || { go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc; FIBGO_BIN="$TMP_DIR/fibcalc"; }
  ./build/fibaccel bench --target colab --accelerator A100 --high-mem --engine cuda-ntt --fibgo-bin "$FIBGO_BIN" --warmup 1 --runs 5 --out "$TMP_DIR/j2-a100.txt" 100000000 1000000000 10000000000
  ./build/fibaccel colab status
  ./build/fibaccel bench --target colab --accelerator G4 --engine cuda-ntt --fibgo-bin "$FIBGO_BIN" --warmup 1 --runs 5 --out "$TMP_DIR/j2-g4.txt" 100000000 1000000000 10000000000
  ./build/fibaccel colab status
  ./build/fibaccel bench --target colab --accelerator H100 --engine cuda-ntt --session fibaccel-j2-h100 --keep --fibgo-bin "$FIBGO_BIN" --warmup 1 --runs 5 --out "$TMP_DIR/j2-h100-ntt.txt" 100000000 1000000000 10000000000
  ./build/fibaccel bench --target colab --accelerator H100 --engine cuda-cufft --session fibaccel-j2-h100 --fibgo-bin "$FIBGO_BIN" --warmup 1 --runs 5 --out "$TMP_DIR/j2-h100-cufft.txt" 100000000 1000000000 10000000000
  colab --auth=adc stop -s fibaccel-j2-h100 # session nommee reutilisee: fermeture explicite obligatoire
  ./build/fibaccel colab status # attendu: 0 session active, 0 orphelin
  ```
- **Critères d'acceptation** : `j2-cuda-ntt-compare.md` complet avec concordance `sha256` 100 % et validé en revue factuelle vierge ; `ADR-0002` tranché sans ambiguïté (§ 2.2) ; **0 orphelin**.
- **Message de commit suggéré** : `docs(audit): publish J2 multi-GPU cuda-ntt comparison and ADR-0002 H100 decision (T10)`

---

#### `GATE-J2` — Barrière de clôture du Jalon J2 (Séquentielle au repos)

- **Rôle** : `qa-bench` + `orchestrator` (revue factuelle vierge `j2`/`ADR-0002`, validation humaine *one-way* `ADR-0002`, contrôle index `CONTEXT.md`).
- **Budget CU** : **`0,00 CU`** (cumul `J0+J1+J2 <= 17,50 CU`).
- **Vérifications bloquantes avant `T11`** :
  1. `scripts/check.ps1`, `make check` et `make check-wsl` 100 % verts (`invariants_test.go` + bijection `arch_test.go` 9×9 inclus).
  2. Rejeu compilé `.agents/skills/fibaccel-verify/SKILL.md` sur `contracts/feature_map.md` (scénarios `J0`–`J2`, `IA-R2`).
  3. Concordance `sha256` `"FIBC"` v1 bit à bit confirmée entre `cpu-flint`, `cuda-cufft` et `cuda-ntt` jusqu'à `10^10` (et `../FibGo/fibcalc` jusqu'à `10^8`).
  4. `docs/audits/j2-cuda-ntt-compare.md` et `docs/adr/0002-h100-specialization.md` approuvés en revue factuelle vierge (`IA-R3`) et validés humainement (*one-way*, `IA-R4`) ; `fibaccel colab status` : **0 session, 0 orphelin** ; `FibGo/`/`FibPolyglotte/` intacts ; contrôle que `CONTEXT.md` (index minimal `J2→J3` mis à jour en `T10`) et § 7 sont à jour.

---

### Jalon J3 — Poussée d'échelle `n >= 10^11` et décision d'intégration (`T11`–`T12`, `GATE-J3`)

> **Objectifs / Critères couverts** : `O2`, `O3`, `O5` *(plus `O1*`, `O4*` en soutien)* · `A1`, `A6`, `A7`.
> **Prérequis d'entrée** : `GATE-J2` vert. *(En Mode B, les développements locaux 0 CU de `T11` peuvent démarrer en worktrees isolés sur fichiers disjoints dès que leurs bloqueurs techniques sont intégrés : `engines/cpu-flint/` après `T04`, `internal/colab/export.go` après `T05`+`T07`, `engines/cuda/` après `T09` ; fusion et exécution GPU restent strictement bloquées derrière `GATE-J2` et la passe *Grader* vierge `IA-R3`.)*
> **Plafond CU du jalon** : **`7,50 CU`** (somme des plafonds `J0`–`J3` = `25,00 CU` ; cumul total projet alerte `25,00 CU`, arrêt dur `30,00 CU`).

#### `T11` — Optimisation VRAM *in-place* (`n = 10^11+`), `flint_mpn_* > mpz_t` et export streamé

- **Rôle** : `cuda-eng` (`3 · 2^30` + serrage VRAM) + `cpu-flint` (`test_mpn_64bit.c` + garde RAM) + `colab-ops` (`export.go` + câblage `cmd_run.go`) + `qa-bench` (*Grader* vierge des 3 volets avant GPU — **passe inter-modèles recommandée** — puis validation GPU `10^11+` et export `10^8`).
- **Prérequis / bloqueurs** : `T07`, `T09` (fusion et GPU derrière `GATE-J2` ; en Mode B, `export.go` requiert `T05`+`T07`).
- **Paquet de contexte minimal** : `CONTEXT.md` ; `PRD.md` v1.3 § 3.2, § 3.4, § 4.1–§ 4.2, § 5.2, § 5.6, § 8.1 ; `PLAN.md` v1.2 § 2.1 (`D7`, `D9`, `D10`), § 3.3 (`EXT-01`, `EXT-04`, `EXT-06`), `T11`, § 5.3.
- **Budget CU** : **`2,50–5,50 CU`** (*one-way door* GPU `IA-R4` : 1 session chaude `G4` 96 Go 15–20 min `2,23–2,97 CU`, + 1 session optionnelle `A100` 80 Go 10 min `1,25 CU` ; plafond J3 = `7,50 CU`).
- **Fichiers exacts** :
  - `[MODIFY]` `FibAccel/engines/cuda/include/primes_ntt.cuh` (racines cubiques `ω_{1,3}`, `ω_{2,3}`), `src/{ntt_2p64,takahashi,crt_carry}.cu`, `[NEW]` `engines/cuda/tests/test_vram_scale.cu`
  - `[MODIFY]` `FibAccel/engines/cpu-flint/{src/fib_flint.c,src/fibc_io.c,Makefile}`, `[NEW]` `engines/cpu-flint/tests/test_mpn_64bit.c`
  - `[NEW]` `FibAccel/internal/colab/export.go`, `internal/colab/export_test.go`
  - `[MODIFY]` `FibAccel/internal/cli/cmd_run.go`, `internal/cli/cmd_run_test.go` (activation `--target colab --export-bin`/`--zstd`/`--export-dec` atomiques post-`PROOF`)
  - `[MODIFY]` `FibAccel/contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` *(verrou séq. : parcours `10^11+`, refus RAM `2×10^11` code `4`, export streamé + `verify --parity`)*
- **Reconfirmations externes obligatoires (`EXT-01` `mp_size_t`, `EXT-04` VRAM libre `G4`/80 Go, `EXT-06` `10^11+`)** : vérifier `free_bytes` effectif et mesurer `compute_ms`/`wall_ms` à `n = 10^11` (`V_alloc = 47,53 Go`), `1,48 × 10^11` (`53,78 Go`) et jusqu'à `2,227 × 10^11` (`80,76 Go`, `75,21 GiB` sur `G4` 96 Go).
- **Actions numérotées** :
  1. **Extension mixte `N = 3 · 2^k <= 3 · 2^30` et serrage VRAM *in-place* (`engines/cuda/`)** : ajouter `ω_{1,3}`/`ω_{2,3}` (`ω_3^3 ≡ 1`, `ω_3 != 1`) et le papillon radix-3 en tête/queue 4-step (`L = 3 · 2^29`, `L*(2^48-1)^2 < 3·2^125 ≈ 0,375*P < P`, `154,62 Gbits`, borne CRT **`n <= 2,227 × 10^11`**) ; auditer les allocations du pas `i = 0` au hachage SHA-256 (tampon hôte fixe `<= 64 MiB`, jamais de copie complète de `F(n)`).
  2. **Chemin 64 bits `flint_mpn_* > 1,98 × 10^11` (`engines/cpu-flint/`)** : garde statique `nm`/grep + `internal/invariants_test.go` d'absence absolue de `fmpz_fib_ui`/`mpz_t`/`fmpz_t`, `test_mpn_64bit.c` (`static_assert(sizeof(mp_size_t) == 8)`, offsets `"FIBC"` v1 et indices `num_limbs > INT32_MAX` pour `n ∈ {1,98e11, 2,0e11, 2,227e11}`), refus pré-allocation code `4` à `n = 2 × 10^11` sur hôte `< 200 Go` RAM (démo réelle `>= 200 Go` documentée comme optionnelle, non bloquante pour `A6`).
  3. **Export binaire streamé sans PTY (`internal/colab/export.go`, `cmd_run.go`)** : sur `--target colab`, le worker suit la séquence `compute → COMMIT → CHALLENGE → PROOF + fflush → écriture <tmp> → exit 0` ; **uniquement après validation de `PROOF` + `FibGo` et `exit 0`**, streaming brut via `colab --auth=adc ssh -s <name> -- cat <tmp> </dev/null` vers un fichier temporaire local renommé atomiquement vers `PATH`, suivi d'un `defer rm -f <tmp> </dev/null` distant exécuté sous **`context.WithoutCancel`** (garantit le nettoyage sur `--keep`/session réutilisée et si `PROOF` échoue ; jamais `colab download` Base64). Mettre à jour `contracts/feature_map.md` et `.agents/skills/fibaccel-verify/SKILL.md`.
  4. **Passe *Grader* vierge (`qa-bench`, avant ouverture GPU)** sur les 3 volets (`3 · 2^30`, `test_mpn_64bit`, `export.go`), puis **validation réelle GPU (1 session chaude `G4` 96 Go, repli `A100` 80 Go)** :
     - Certifier **`n = 100000000000` (`10^11`)** (`bitlen = 69424191362`, `num_limbs = 1084752991`, `top18_digits = "445029063904865895"`, `mod10e18 = "037656499560546875"`, 8 défis + `FibGo`, `< 2 Ko`) ;
     - Sur `G4` 96 Go : monter en `3 · 2^30` à `1,5 × 10^11`, `2,0 × 10^11` et jusqu'à `2,227 × 10^11` selon `free_bytes` (sur repli `A100` 80 Go : certifier `1,48 × 10^11` et mesurer la limite `free_bytes` de `3 · 2^30` → refus code `4` au-delà) ;
     - Valider l'export streamé réel à `n = 10^8` en brut (`--export-bin`) puis `--export-bin --zstd`, et contrôler les deux fichiers localement (0 CU) via `fibaccel verify --parity` ;
     - **Fermer explicitement `fibaccel-j3`** (`colab --auth=adc stop -s fibaccel-j3` ou `fibaccel colab stop-all --yes` — omettre `--keep` sur une session réutilisée ne la ferme pas) et vérifier `0` orphelin.
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : certificat `< 2 Ko` complet à `n = 10^11` (et records `3 · 2^30`), sortie `verify --parity` sur `f1e8.fibc` et `f1e8.fibc.zst` streamés depuis Colab, sortie `test_mpn_64bit` + refus code `4` à `2 × 10^11`, et `colab status` vide.
  - `IA-R2` (*Usage réel*) : exécuter de bout en bout le flux `run --target colab --export-bin [--zstd]` → `verify --parity` sur le binaire compilé réel et consigner dans `contracts/feature_map.md` / `fibaccel-verify`.
  - `IA-R3` (*Grader vierge*) : `qa-bench` (passe inter-modèles recommandée) audite avant GPU que le papillon radix-3 est comparé au carré `2^(k+2)`, que le tampon hôte SHA-256 reste `<= 64 MiB`, et que `export.go` purge `<tmp>` distant sous `WithoutCancel` sur échec `PROOF`/SSH.
  - `IA-R4` (*One-Way*) : session `G4`/`A100` verrouillée (`trap` de fermeture `fibaccel-j3`, `<= 5,50 CU`, contrôle seuil projet `25,00 CU` avant lancement).
  - `IA-R5` (*Check déterministe*) : `export_test.go` (octets bruts `0x00, 0x0A, 0x0D, 0x1A, 0xFF` + rupture SSH/échec `PROOF`) et `test_mpn_64bit.c` validés **rouge → vert**.
- **Seams TDD et tests exacts** : `test_vram_scale.cu` (`INTT(NTT(a)) == a` pour `N = 3 · 2^k`, carré `3 · 2^k` == `2^(k+2)`, `V_alloc,ntt` jusqu'à `2,227e11`), `test_mpn_64bit.c` (indexation `> 2^31 - 1`, refus code `4`), `export_test.go` (0 CU : flux brut contenant `0x00, 0x0A, 0x0D, 0x1A, 0xFF` intact, aucun fichier local créé + tmp distant purgé sous `WithoutCancel` si `PROOF` échoue code `3` ou rupture SSH code `4`).
- **Commandes de validation** :
  ```bash
  cd /mnt/c/Github/Fibonacci/FibAccel
  make build-flint && make build-cuda && make -C engines/cpu-flint test-mpn64 && make -C engines/cuda test-scale-host && make check-wsl
  ./build/fib_flint --n 200000000000; echo "exit=$?" # attendu: 4 sur hote < 200 Go RAM
  TMP_DIR="$(mktemp -d)"; trap 'colab --auth=adc stop -s fibaccel-j3 2>/dev/null || true; rm -rf "$TMP_DIR"' EXIT
  FIBGO_BIN="../FibGo/fibcalc"
  [ -x "$FIBGO_BIN" ] || { go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc; FIBGO_BIN="$TMP_DIR/fibcalc"; }
  ./build/fibaccel run --target colab --accelerator G4 --engine cuda-ntt --session fibaccel-j3 --keep --fibgo-bin "$FIBGO_BIN" 100000000000 --json
  ./build/fibaccel run --target colab --accelerator G4 --engine cuda-ntt --session fibaccel-j3 --keep --fibgo-bin "$FIBGO_BIN" 200000000000 --json
  ./build/fibaccel run --target colab --accelerator G4 --engine cuda-ntt --session fibaccel-j3 --keep --fibgo-bin "$FIBGO_BIN" 222700000000 --json
  ./build/fibaccel run --target colab --accelerator G4 --engine cuda-ntt --session fibaccel-j3 --keep --fibgo-bin "$FIBGO_BIN" --export-bin "$TMP_DIR/f1e8.fibc" 100000000
  ./build/fibaccel run --target colab --accelerator G4 --engine cuda-ntt --session fibaccel-j3 --keep --fibgo-bin "$FIBGO_BIN" --export-bin "$TMP_DIR/f1e8.fibc.zst" --zstd 100000000
  colab --auth=adc stop -s fibaccel-j3 # obligatoire: fibaccel ne detruit jamais une --session reutilisee
  ./build/fibaccel verify --parity --fibgo-bin "$FIBGO_BIN" "$TMP_DIR/f1e8.fibc"
  ./build/fibaccel verify --parity --fibgo-bin "$FIBGO_BIN" "$TMP_DIR/f1e8.fibc.zst"
  ./build/fibaccel colab status # attendu: 0 session
  ```
- **Critères d'acceptation** : certificat `< 2 Ko` validé à `n = 10^11` ; `3 · 2^30` validé (et certifié jusqu'à `2,227 × 10^11` si `G4` disponible) ; `test_mpn_64bit` + refus code `4` verts ; exports brut et `.zst` à `10^8` validés par `verify --parity` ; `make check-wsl`, `fibaccel-verify` et *Grader* vierge verts ; **0 orphelin**.
- **Message de commit suggéré** : `feat(scale): add 3*2^30 mixed-radix NTT, 64-bit mpn bounds tests and non-PTY streamed export (T11)`

---

#### `T12` — Audit final de record, documentation consolidée et ADR `FibGo`

- **Rôle** : `orchestrator` (`README.md`, `CONTEXT.md`, `ADR-0003`, revue factuelle vierge de `j3-scale-record.md`) + `qa-bench` (`docs/audits/j3-scale-record.md`, non-régression `FibAccel/` + `../FibGo/`, **revue factuelle à contexte vierge** de `README.md` et `ADR-0003`).
- **Prérequis / bloqueurs** : `T10`, `T11`.
- **Paquet de contexte minimal** : `CONTEXT.md` ; `docs/audits/j0..j3-*.md` ; `PRD.md` v1.3 § 2, § 3.5, § 8.3, § 10 ; `PLAN.md` v1.2 § 2.3 (`ADR-0003`), § 3.3 (`EXT-06`), `T12`.
- **Budget CU** : **`0,00 CU`** (*one-way doors* `ADR-0003` et isolation `FibGo/`, `IA-R4`).
- **Fichiers exacts** :
  - `[NEW]` `FibAccel/docs/audits/j3-scale-record.md`
  - `[NEW]` `FibAccel/docs/adr/0003-integration-fibgo.md`
  - `[NEW]` `FibAccel/README.md` *(création unique, chiffres exclusivement mesurés)*
  - `[MODIFY]` `FibAccel/CONTEXT.md` (consolidation finale de l'index minimal de contexte)
  - `[MODIFY]` `FibAccel/internal/invariants_test.go`, `contracts/feature_map.md` *(verrou séq. : contrôle documentaire 0 estimation non sourcée dans `README.md` + clôture de la feature map)*
- **Reconfirmations externes (`EXT-06` et clôture `EXT-01`–`EXT-06`)** : contrôler que 100 % des estimations analytiques du § 3.5 du PRD sont remplacées par des mesures sourcées (`docs/audits/j0..j3-*.md`, 0 estimation dans `README.md`) et que toutes les familles `EXT-01`–`EXT-06` sont archivées.
- **Actions numérotées** :
  1. Archiver `docs/audits/j3-scale-record.md` (certificat complet `n = 10^11`, records `3 · 2^30` ou `2^31`, `test_mpn_64bit` + refus code `4`, validation `verify --parity` sur export `10^8` brut + `.zst`, bilan CU réel `J0`–`J3`).
  2. Créer `FibAccel/README.md` en français canadien : architecture des 3 moteurs, démarrage Windows 11 + WSL + Antigravity, contrat CLI et **tableaux de performances exclusivement mesurées**, sourcés ligne par ligne vers `docs/audits/j0..j3-*.md` (zéro estimation analytique du § 3.5 du PRD). Consolider `CONTEXT.md` en index minimal propre (zéro règle en prose, `IA-R5`) et clôturer `contracts/feature_map.md`.
  3. Rédiger `docs/adr/0003-integration-fibgo.md` selon la partition logique fermée du § 2.3 (sans modifier aucun fichier de `FibGo/`).
  4. Ajouter dans `internal/invariants_test.go` un contrôle déterministe vérifiant que `README.md` référence explicitement `docs/audits/j0`–`j3` et ne contient aucun marqueur d'estimation analytique non sourcée, puis exécuter la non-régression complète : `scripts/check.ps1` et `make check-wsl` dans `FibAccel/`, contrôle `git status --short ../FibGo ../FibPolyglotte` vide, et rejeu intégral de `../FibGo/scripts/check.ps1` / `bash ../FibGo/scripts/check.sh` (47 arêtes `arch_test.go`, couverture `>= 90,0 %` — référence observée `93,3 %` —, 0 alerte lint).
- **Contrat de vérification IA (`IA-R1`–`IA-R5`)** :
  - `IA-R1` (*Preuve*) : sorties littérales des 4 portes (`FibAccel` PS 5.1/WSL + `FibGo` PS 5.1/WSL), `colab status` vide, bilan CU réel `J0`–`J3` et recoupement chiffre par chiffre de `README.md` → `docs/audits/j0..j3-*.md`.
  - `IA-R2` (*Usage réel*) : exécuter les exemples de démarrage de `README.md` (0 CU) sur le vrai binaire compilé + rejeu complet `.agents/skills/fibaccel-verify/SKILL.md`.
  - `IA-R3` (*Grader vierge croisé*) : `qa-bench` audite en contexte vierge `README.md` et `ADR-0003` (rédigés par `orchestrator`) ; `orchestrator` audite en contexte vierge `j3-scale-record.md` (rédigé par `qa-bench`) — aucun auteur n'évalue son propre document.
  - `IA-R4` (*One-Way*) : `ADR-0003` (approbation humaine avant *Accepted*) et isolation `FibGo/` (47 arêtes intactes, zéro fichier modifié).
  - `IA-R5` (*Check déterministe*) : contrôle `invariants_test.go` sur `README.md` validé **rouge → vert** ; zéro règle molle en prose dans `CONTEXT.md`.
- **Seams TDD et tests** : portes 0 CU `FibAccel/` + non-régression complète `../FibGo/` + contrôle documentaire (`invariants_test.go` : zéro lien cassé, zéro chiffre sans source `docs/audits/j*.md`).
- **Commandes de validation** :
  ```powershell
  Set-Location 'c:\Github\Fibonacci\FibAccel'
  powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1; if ($LASTEXITCODE -ne 0) { throw "FibAccel check.ps1 failed" }
  powershell -NoProfile -ExecutionPolicy Bypass -File ..\FibGo\scripts\check.ps1; if ($LASTEXITCODE -ne 0) { throw "FibGo non-regression failed" }
  wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibAccel && make check-wsl'; if ($LASTEXITCODE -ne 0) { throw "WSL gate failed" }
  wsl -e bash -lc 'cd /mnt/c/Github/Fibonacci/FibGo && bash scripts/check.sh'; if ($LASTEXITCODE -ne 0) { throw "FibGo check.sh failed" }
  .\build\fibaccel.exe colab status; if ($LASTEXITCODE -ne 0) { throw "colab status failed" }
  ```
- **Critères d'acceptation** : `j3-scale-record.md`, `README.md`, `CONTEXT.md` et `ADR-0003` complets et validés par revue factuelle vierge croisée ; toutes portes `FibAccel/` et `../FibGo/` vertes ; `FibGo/` et `FibPolyglotte/` strictement intacts ; **0 orphelin**.
- **Message de commit suggéré** : `docs(release): archive J3 scale record, consolidate README/CONTEXT and publish ADR-0003 FibGo decision (T12)`

---

#### `GATE-J3` — Barrière de clôture projet (`J0`–`J3`)

- **Rôle** : `qa-bench` + `orchestrator` (revue diff finale en contexte vierge + validation humaine `ADR-0003`).
- **Budget CU** : **`~0,005 CU`** (smoke final opt-in `make check-colab-smoke` ; cumul projet `<= 30,00 CU`).
- **Vérifications finales de livraison (`A1`–`A7`)** :
  1. `A1` : `FibGo/` et `FibPolyglotte/` strictement intacts et verts (`../FibGo/scripts/check.sh` + `check.ps1`, 47 arêtes) ; `FibAccel/` passe `scripts/check.ps1`, `make check`, `make check-wsl` (`>= 90,0 %`, 0 alerte lint, 0 CVE, bijection `arch_test.go` 9 paquets / 9 arêtes, `invariants_test.go` vert).
  2. `A2` : `build/fibaccel.exe colab doctor --check-mcp` vert, `make check-colab-smoke` vert, **0 session orpheline** sur tout `J0`–`J3`.
  3. `A3` : parité SHA-256 `"FIBC"` v1 complète des 3 moteurs contre `../FibGo/fibcalc` `0..10^8` + 26 cas dorés + certificats `10^9..10^10` + code `3` sur fautes injectées.
  4. `A4`–`A5` : `j0-cpu-flint.md`, `j1-cuda-cufft.md`, `j2-cuda-ntt-compare.md`, `ADR-0001` et `ADR-0002` archivés et cohérents.
  5. `A6` : `j3-scale-record.md` (certificat `10^11`, tests `mp_size_t` + refus code `4`, export streamé `10^8` validé par `verify --parity`), `README.md` (0 estimation), `ADR-0003` approuvé humainement (*one-way*).
  6. `A7` : rejeu complet de `.agents/skills/fibaccel-verify/SKILL.md` sur `contracts/feature_map.md` (tous parcours `J0`–`J3`, `IA-R2`), `internal/invariants_test.go` vert (`IA-R5`), tous les dossiers de preuve `T01`–`T12` complets (`IA-R1`), revue diff finale à contexte vierge (`IA-R3`, 0 commentaire d'excuse, 0 test tautologique), toutes les *one-way doors* respectées (`IA-R4`), et tableau § 7 clôturé.

---

## 5. Portes qualité, gouvernance Compute Units (CU) et gabarits opérationnels

### 5.1 Socle commun hérité de `FibGo/` et mécanisation `IA-R5`

| Pratique éprouvée (`FibGo/` + `IA-R1`–`IA-R5`) | Application normative dans `FibAccel/` |
|---|---|
| **Épinglage unique `scripts/tools.env`** | `KEY=value` sans espaces, LF, sans BOM, consommé par `Makefile`, `check.sh` et `check.ps1`. Outils Go via `go run <pkg>@<ver>` (`GOLANGCI_LINT`, `GOVULNCHECK`) → `go.mod` à 0 dépendance tierce. |
| **`.golangci.yml` v2 strict** | `version: "2"`, `linters.default: none`, linters `govet` (`enable-all`, seul `fieldalignment` désactivé), `errcheck`, `staticcheck`, `unused`, `ineffassign`, `revive`, `gocyclo` (15), `gocognit` (30), `funlen` (100/50), `whitespace`, `misspell` (`locale: US`), `bodyclose`, `noctx`, `prealloc`, `gocritic`, `unparam`, `unconvert`, `nakedret`, `copyloopvar`, `gosec`, `nolintlint` ; `formatters.enable: [gofmt]` ; `max-issues-per-linter: 0` ; relaxations `_test\.go` : `gocyclo`, `gocognit`, `funlen`, `gosec`, `unparam`, `noctx`. Zéro exclusion spécifique à `FibGo`. |
| **Fins de ligne LF (`.gitattributes`)** | `* text=auto eol=lf` ; sources et scripts en `text eol=lf` ; `*.fibc`, `*.zst` en `binary` ; contrôlé mécaniquement par `internal/invariants_test.go`. |
| **Variable `BUILD_FLAGS` (`Makefile`)** | Ne jamais nommer une variable Make `GOFLAGS` ; `Makefile` POSIX/WSL uniquement. |
| **Contrat CLI sur binaire compilé (`IA-R2`)** | Compiler `build/fibaccel(.exe)` **avant** `go test ./...` et exporter `FIBACCEL_BIN` ; interdiction absolue de `go run` dans les tests de contrat (gardée par `internal/invariants_test.go`) ; parcours rejoué via `contracts/feature_map.md` et `.agents/skills/fibaccel-verify/SKILL.md`. |
| **Zéro script Python dans les portes (`IA-R5`)** | Les 71 constantes mathématiques sont gardées nativement par les suites Go (`T02`), C (`T04`) et CUDA (`T06`/`T08`/`T09`), et tous les invariants de dépôt par `internal/invariants_test.go` (paquet `internal`, 0 nouvelle arête). |

### 5.2 Spécification exacte des 4 portes qualité et table *Prose → Check* (`IA-R5`)

#### Porte 1 — `make check` (`scripts/check.sh`, POSIX / WSL Ubuntu 24.04, **0 CU**)

En-tête : `#!/usr/bin/env bash`, `set -euo pipefail`, `cd` vers `FibAccel/`, `. "${SCRIPT_DIR}/tools.env"`, support `--coverage-only`, **arrêt dur au premier échec**.

| # | Étape | Commande exacte | Critère HARD |
|---|---|---|---|
| **1a** | Compilation Go & garde 0 dep | `go build ./...` ; vérifier `go list -m all` = 1 seule ligne égale à `github.com/agbruneau/Fibonacci/FibAccel` | Code `0`, 0 dep tierce. |
| **1b** | Binaire CLI compilé (`FIBACCEL_BIN`) | `go build -trimpath -o build/fibaccel ./cmd/fibaccel` ; `export FIBACCEL_BIN="$(pwd)/build/fibaccel"` | Code `0` ; binaire prêt **avant** `go test ./...`. |
| **2** | Analyse statique standard | `go vet ./...` | Code `0`. |
| **3** | Tests Go complets + `-race` + couverture | `go test -race -shuffle=on -count=1 -coverprofile=coverage.out ./...` *(exécute aussi `./contracts/...` avec `$FIBACCEL_BIN`, `./internal` `arch_test.go` et `invariants_test.go`)* | Code `0`, `-race` obligatoire. |
| **4** | Architecture, invariants `IA-R5`, contrat CLI, `"FIBC"` v1 & `2>&-` | `go test -count=1 ./internal -run '^(TestArchitectureLayering\|TestRepoInvariants)$'` ; *(dès `T02`)* `for f in contracts/fib_*.fibc; do ./build/fibaccel verify --no-fibgo "$f"; done` ; test POSIX `stderr` fermé (`./build/fibaccel --version 2>&-`) | Code `0` ; 9×9 arêtes + invariants dépôt verts ; 6 vecteurs `contracts/fib_*.fibc` conformes ; LF/ASCII pur. |
| **5** | Linter `golangci-lint` v2 épinglé | `go run "${GOLANGCI_LINT}" run ./...` | Code `0` (distinction diagnostic `exit != 1`). |
| **6** | Plancher de couverture (`>= 90,0 %`) | `LC_ALL=C go tool cover -func=coverage.out` + `LC_ALL=C awk` `total >= 90.0` | `>= 90,0 %`. |
| **7** | Scan `govulncheck` épinglé | `go run "${GOVULNCHECK}" ./...` | Code `0`, 0 CVE atteignable. |

#### Porte 2 — `scripts/check.ps1` (Windows PowerShell 5.1 & `pwsh`, **0 CU**)

Invocation : `powershell -NoProfile -ExecutionPolicy Bypass -File scripts/check.ps1`.
**Règles PS 5.1 non négociables** : script encodé en **ASCII 7 bits pur (sans BOM, LF)** (vérifié par `internal/invariants_test.go`) ; `[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)` et `$OutputEncoding = [System.Text.UTF8Encoding]::new($false)` ; zéro `&&` ni `||` ; `$ErrorActionPreference = 'Stop'` + `Set-StrictMode -Version Latest` ; enveloppe `Invoke-HardStep` remettant `$global:LASTEXITCODE = 0` sans `2>&1` ; drapeaux `-coverprofile coverage.out` et `-func coverage.out` séparés ; parsing `[double]::Parse(..., [System.Globalization.CultureInfo]::InvariantCulture)` ; détection auto `-race` si `(go env CGO_ENABLED) -eq '1'` et `gcc`/`clang` sur `PATH`.

| # | Étape | Commande / contrôle PowerShell 5.1 | Critère HARD |
|---|---|---|---|
| **0** | Chargement `scripts/tools.env` | Parse `KEY=value`, exige `GOLANGCI_LINT` et `GOVULNCHECK` | Sinon `exit 1`. |
| **1a** | Compilation Go & garde 0 dep | `go build ./...` ; `$mods = @(go list -m all); if ($LASTEXITCODE -ne 0) { exit 1 }` ; exiger `$mods.Count -eq 1 -and $mods[0].Trim() -eq 'github.com/agbruneau/Fibonacci/FibAccel'` | Code `0` contrôlé **avant** le comptage. |
| **1b** | Binaire CLI compilé (`FIBACCEL_BIN`) | `go build -trimpath -o build\fibaccel.exe ./cmd/fibaccel` ; `$env:FIBACCEL_BIN = (Resolve-Path 'build\fibaccel.exe').Path` | Code `0` **avant** `go test ./...`. |
| **2** | Analyse statique standard | `go vet ./...` | Code `0`. |
| **3** | Tests Go + couverture (+ `-race` auto) | `go test @raceArgs '-shuffle=on' '-count=1' -coverprofile coverage.out ./...` | Code `0` ; produit `coverage.out`. |
| **4** | Architecture, invariants `IA-R5`, contrat CLI & `"FIBC"` v1 | `go test '-count=1' ./internal -run '^(TestArchitectureLayering\|TestRepoInvariants)$'` ; *(dès `T02`)* `$vecs = @(Get-ChildItem contracts\fib_*.fibc); if ($vecs.Count -ne 6) { exit 1 }; $vecs \| ForEach-Object { & $env:FIBACCEL_BIN verify --no-fibgo $_.FullName; if ($LASTEXITCODE -ne 0) { exit 1 } }` | Code `0` ; 9×9 arêtes + invariants dépôt verts ; 6 vecteurs exacts ; LF sans `\r\n` vérifié octet par octet. |
| **5** | Linter `golangci-lint` v2 épinglé | `go run $ToolsEnv['GOLANGCI_LINT'] run ./...` | Code `0` (diagnostic si `$LASTEXITCODE -ne 1`). |
| **6** | Plancher de couverture (`>= 90.0%`) | `go tool cover -func coverage.out` + regex `^total:` + `[double]::Parse(..., InvariantCulture) -ge 90.0` | `>= 90.0%`. |
| **7** | Scan `govulncheck` épinglé | `go run $ToolsEnv['GOVULNCHECK'] ./...` | Code `0`. |

#### Porte 3 — `make check-wsl` (`scripts/check-wsl.sh`, WSL Ubuntu 24.04, **0 CU**)

1. **Porte Go `-race` garanti + invariants `IA-R5` (HARD)** : `bash scripts/check.sh` (vérifie `CGO_ENABLED == 1`, `gcc`, `arch_test.go` et `invariants_test.go`).
2. **Build + tests `cpu-flint` + parité SHA-256 `FibGo` (HARD dès `T04`)** : `scripts/build-flint-wsl.sh` si nécessaire, `make -C engines/cpu-flint all test`, puis parité SHA-256 `"FIBC"` v1 sur `n ∈ {0, 1, 2, 93, 94, 1000, 10^6, 10^7}` + 26 cas `fibonacci_golden.json` avec repli lecture seule `TMP_DIR="$(mktemp -d)"` + `go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc` + `--fibgo-bin "$TMP_DIR/fibcalc"` si `../FibGo/fibcalc` est absent (zéro écriture dans `FibGo/`).
3. **Build + tests hôte/unitaires `engines/cuda`** : si `engines/cuda/Makefile` existe **et** `nvcc` est installé → **HARD** (`scripts/build-cuda-wsl.sh` + tests hôte, plus GPU si `nvidia-smi` réussit) ; sinon **`SKIP` explicite**.
4. **Pré-vol Colab 0 CU** : `build/fibaccel colab doctor` → **HARD** dès `T05`/`GATE-J0` (`SKIP` transitoire permis *uniquement* si `T04` tourne avant fusion de `T03` en Mode B).
5. **Isolation monorepo (*One-Way Door*, `IA-R4`, HARD)** : `git status --short ../FibGo ../FibPolyglotte` strictement vide.

#### Porte 4 — `make check-colab-smoke` (`scripts/check-colab-smoke.sh`, WSL, **Opt-in ~0,002–0,005 CU**)

1. **Pré-vol 0 CU** : `build/fibaccel colab doctor --json` (code `0`), et résolution `FIBGO_BIN` avec repli lecture seule `go build -C ../FibGo -o "$TMP_DIR/fibcalc" ./cmd/fibcalc` si `../FibGo/fibcalc` est absent.
2. **Snapshot avant test** : `sessions_before` (`colab status --json`) et `cu_before` (`colab usage --json`).
3. **Run certifié CPU standard** : `build/fibaccel run --target colab --accelerator cpu --engine cpu-flint --fibgo-bin "$FIBGO_BIN" --json 1000000` → vérifier `verified == true`, `bitlen == 694241`, `num_limbs == 10848`, `top18_digits == "195328212870775773"`, `challenge_primes_count == 8`, `cassini_ok == true`, `doubling_ok == true`, `fibgo_cross_check == true`, `max_roe == null`.
4. **Assertion 0 session orpheline & delta CU** : `sessions_after == sessions_before`, aucun orphelin `[?]`, affichage `cu_delta >= 0` (`~0,002–0,005 CU`). Tout écart échoue en affichant `build/fibaccel colab stop-all --yes`.

#### Table de mécanisation *Prose → Check déterministe* (`IA-R5`)

Chaque règle critique autrefois purement textuelle est convertie en vérification déterministe `PASS/FAIL` validée rouge → vert :

| Ancienne règle en prose (Principes 1–9) | Contrôle déterministe exécutable (`PASS/FAIL`) | Porte d'exécution | Ticket créateur |
|---|---|---|---|
| UTF-8 sans BOM + LF pur sur tous les fichiers texte | `internal/invariants_test.go` (`TestRepoInvariants/EncodingAndLF`) | `make check`, `check.ps1` | `T01` |
| `scripts/check.ps1` ASCII 7 bits pur, zéro `&&`/`\|\|`, zéro `Set-Content -Encoding UTF8` | `internal/invariants_test.go` (`TestRepoInvariants/PowerShell51Rules`) | `make check`, `check.ps1` | `T01` |
| Zéro dépendance tierce ni `toolchain`/`tool` dans `go.mod` | `internal/invariants_test.go` (`TestRepoInvariants/ZeroThirdPartyDeps`) + étape `1a` (`go list -m all`) | `make check`, `check.ps1` | `T01` |
| Zéro `go run` dans les tests de contrat (`contracts/`) | `internal/invariants_test.go` (`TestRepoInvariants/NoGoRunInContracts`) | `make check`, `check.ps1` | `T01` |
| Zéro `//nolint` ou `#nosec` sans justification explicite ; zéro relâchement linter | `internal/invariants_test.go` (`TestRepoInvariants/NoUnjustifiedNolint`) + `nolintlint` | `make check`, `check.ps1` | `T01` |
| Absence de `Fibonacci/.agents/skills.json` et encodage propre `SKILL.md` | `internal/invariants_test.go` (`TestRepoInvariants/SkillsHygiene`) | `make check`, `check.ps1` | `T01` / `T03` |
| Aucun secret exposé par `colab doctor --check-mcp` | `internal/colab/doctor_test.go` (`SUPER_SECRET_DO_NOT_LEAK`) | `make check`, `check.ps1` | `T03` |
| Zéro `fmpz_fib_ui`, `mpz_t`, `fmpz_t` dans `engines/cpu-flint/src/` | `internal/invariants_test.go` (`TestRepoInvariants/NoLegacyFlintTypes`) + `nm` (`test_fib_flint.c`) | `make check`, `check.ps1`, `check-wsl` | `T04` |
| Bijection exacte 9 paquets / 9 arêtes (`arch_test.go`) | `internal/arch_test.go` (`TestArchitectureLayering`, direct `T01`, bijection `T05`) | `make check`, `check.ps1` | `T01` / `T05` |
| Zéro session Colab orpheline `[?]` | `scripts/check-colab-smoke.sh` (`sessions_after == sessions_before`) | `make check-colab-smoke` | `T05` |
| Isolation absolue `FibGo/` (47 arêtes) et `FibPolyglotte/` | `git status --short ../FibGo ../FibPolyglotte` vide + `../FibGo/scripts/check.{sh,ps1}` | `make check-wsl` (étape 5) · chaque ticket / `GATE-J*` / `T12` | `T01` / `T04` / `T12` |
| Zéro estimation analytique non sourcée dans `README.md` | `internal/invariants_test.go` (`TestRepoInvariants/ReadmeMeasuredOnly`) | `make check`, `check.ps1` | `T12` |

#### Synthèse comparative des 4 portes

| Porte | Hôte | Coût CU | `-race` | Binaire compilé | Lint + Vuln + `>= 90,0 %` + `invariants` | C / CUDA | Colab réel |
|---|---|---|---|---|---|---|---|
| `make check` | WSL / Linux | `0 CU` | Obligatoire | `build/fibaccel` (étape 1b) | Oui (HARD) | Non | Non |
| `scripts/check.ps1` | Windows PS 5.1 / `pwsh` | `0 CU` | Auto (CGO+CC) | `build\fibaccel.exe` (étape 1b) | Oui (HARD, `InvariantCulture`) | Non | Non |
| `make check-wsl` | WSL Ubuntu 24.04 | `0 CU` | Obligatoire | `build/fibaccel` | Via `check.sh` | `cpu-flint` HARD ; `cuda` HARD si `nvcc` sinon `SKIP` | `doctor` 0 CU |
| `make check-colab-smoke` | WSL Ubuntu 24.04 | `~0,002–0,005 CU` | Prérequis | `build/fibaccel` | Prérequis | Déploie `fib_flint` | Oui (1 VM CPU) |

---

### 5.3 Gouvernance du budget Compute Units (CU), matrice *One-Way / Two-Way Doors* (`IA-R4`) et plan de repli GPU

> **Recalibrage** : les taux CU/h initiaux (`CPU High-RAM ~0,14`, `T4 ~1,07`, `L4 ~1,71` — fourchette communautaire relevée `1,5–4,8`, `A100 80 Go ~7,52`, `G4 96 Go ~8,90`, `H100 80 Go ~18,05`) proviennent de relevés communautaires non contractuels. Si un taux réel mesuré en `T05` ou `T07` dépasse l'estimation de **`> 25 %`**, les plafonds des jalons suivants sont recalibrés avant toute nouvelle session GPU.

| Jalon | Ticket / Gate | Cible Colab utilisée | Durée estimée | Budget CU estimé | Plafond de garde jalon |
|---|---|---|---|---|---|
| **J0** | `T01`–`T04` | Aucune (100 % local / WSL) | `0 min` | `0,00 CU` | — |
| **J0** | `T05` + `GATE-J0` | CPU standard (smoke) + CPU High-RAM (`~0,14 CU/h`) | `2 + 20–45 min` | `0,05–0,15 CU` *(dont `GATE-J0 ~0,005`)* | **`0,50 CU`** |
| **J1** | `T06` | Aucune (WSL ; `<= 0,10 CU` si sonde `--remote-build`) | `0–5 min` | `0,00–0,10 CU` | — |
| **J1** | `T07` + `GATE-J1` | `A100` 80 Go `--high-mem` [+ `H100` 5 min opt.] ; `GATE-J1` = `0 CU` | `12–21 min` | `1,50–3,50 CU` | **`5,00 CU`** *(cumul `<= 5,50`)* |
| **J2** | `T08` | Aucune (WSL ; `T4`/`L4` 8–10 min opt. si 0 GPU local) | `0–10 min` | `0,00–0,25 CU` | — |
| **J2** | `T09` | `L4` 24 Go ou `T4` 16 Go (`~1,07–1,71 CU/h`) | `12–20 min` | `0,30–0,60 CU` | — |
| **J2** | `T10` + `GATE-J2` | `A100` 80 Go + `G4` 96 Go + `H100` 80 Go en série ; `GATE-J2` = `0 CU` | `28–32 min` | `5,00–8,00 CU` | **`12,00 CU`** *(cumul `<= 17,50`)* |
| **J3** | `T11` | `G4` 96 Go (15–20 min) [+ `A100` 80 Go 10 min opt.] | `15–30 min` | `2,50–5,50 CU` | — |
| **J3** | `T12` + `GATE-J3` | `T12` = `0,00 CU` ; `GATE-J3` = smoke opt-in `~0,005 CU` | `0–2 min` | `0,00–0,01 CU` *(dont `GATE-J3 ~0,005` opt-in)* | **`7,50 CU`** |
| **Total nominal (`J0`–`J3`)** | `T01`–`T12` + Gates | — | `~1,5–2,8 h` | **`9,35–18,11 CU`** | **`25,00 CU`** *(somme plafonds = alerte projet)* |
| **Marge sécurité (+35 %)** | Réessais / `--remote-build` | — | — | **`+3,27–6,34 CU`** | — |
| **Enveloppe provisionnée** | Projet complet | — | — | **`12,62–24,45 CU`** *(arrondi `~12,6–24,5 CU`)* | **Alerte `25,00 CU` · Arrêt dur `30,00 CU`** |

**Matrice opérationnelle *One-Way Doors* vs *Two-Way Doors* (`IA-R4`, alignée sur `PRD.md` § 8.1)** :

| Catégorie | Actions exactes dans `FibAccel` | Barrière / régime appliqué |
|---|---|---|
| ***Two-Way Doors*** *(réversibles, 0 CU — automatisables)* | Éditions/refactorisations dans `FibAccel/`, tests Go/C/CUDA locaux, `make check`, `scripts/check.ps1`, `make check-wsl`, `colab doctor`/`status`/`usage` (0 CU), parcours local `fibaccel-verify`, bac exploratoire isolé `tpu-exp/` (hors portes `check*`, contrôle proportionné aux enjeux) | Exécution autonome par le *Builder* sous contrôles déterministes automatisés (`check*`, `invariants_test.go`), puis revue *Grader* vierge (`IA-R3`) avant commit. |
| ***One-Way Door* 1 — Dépense CU Colab** | Toute création de VM Colab (`check-colab-smoke`, `T05`, `T07`, `T09`–`T11`) | *Hard block* : opt-in explicite + pré-vol `colab doctor` 0 CU + revue *Grader* du code Go/CUDA avant ouverture VM + `SessionGuard` armé avant `colab new` + `trap` sur `--session` réutilisée + plafonds jalons (`0,50 / 5,00 / 12,00 / 7,50`), **validation humaine à `25,00 CU`, arrêt dur `30,00 CU`**. |
| ***One-Way Door* 2 — Isolation `FibGo/` & `FibPolyglotte/`** | Toute création/modification/suppression hors `FibAccel/` | **Interdiction absolue** (blocage dur) ; vérifiée mécaniquement par `git status --short ../FibGo ../FibPolyglotte` à chaque ticket/gate et rejeu `../FibGo/scripts/check.{sh,ps1}` en `T12`. |
| ***One-Way Door* 3 — Secrets, ADC & `mcp_config.json`** | `gcloud auth application-default login`, clé `~/.ssh/id_ed25519`, fusion de `mcpServers.colab-mcp` dans `%USERPROFILE%\.gemini\config\mcp_config.json` | Action humaine pour l'authentification ; clé unique sans lecture d'autres serveurs ; contrôle mécanique anti-fuite (`doctor_test.go` `SUPER_SECRET_DO_NOT_LEAK`). |
| ***One-Way Door* 4 — Contrats `"FIBC"` v1 & JSONL `< 2 Ko`** | Changement d'en-tête 24 o, règles d'unicité, schéma `COMMIT`/`CHALLENGE`/`PROOF`, codes CLI `0/2/3/4/5` | Gelés par `PRD.md` v1.3 + `contracts/fib_*.fibc` + `cli_contract_test.go` ; toute modification exige révision PRD et approbation humaine. |
| ***One-Way Door* 5 — Décisions `ADR-0001`–`0003` & dérogations** | Passage en *Accepted* d'`ADR-0001` (`GATE-J0`), `ADR-0002` (`GATE-J2`), `ADR-0003` (`GATE-J3`), ou dérogation à une porte qualité | Revue factuelle à contexte vierge (`IA-R3`) + **approbation humaine explicite** ; zéro contournement silencieux (`--no-verify`, `//nolint`, `--no-fibgo`). |
| ***One-Way Door* 6 — Actions Git destructives** | `force push`, `hard reset`, réécriture d'historique publié, suppression de branche distante, `rm -rf` hors `$TMP_DIR` | **Approbation humaine préalable obligatoire** ; privilégier l'archivage/branches réversibles plutôt que la suppression. |

**Règles d'exécution en série sur session chaude** :
1. **Zéro parallélisme GPU** : une seule session Colab active à la fois (`fibaccel colab status` vide avant tout `colab new`).
2. **Pyramide de coût (`0 → 0,14 → 1,71 → 7,52 → 8,90 → 18,05 CU/h`)** : débogage 100 % WSL (0 CU), validation fonctionnelle NTT sur `L4`/`T4` (`T09`), ouverture unique de `H100` (`T10`, les deux moteurs sur 1 session chaude).
3. **Clôture atomique** : `colab usage` (avant) → exécution sous `SessionGuard` armé **avant** `colab new` → arrêt explicite (obligatoire pour toute `--session` nommée réutilisée) → `colab status` (**0 orphelin**) → `colab usage` (après) → report `cu_delta >= 0` en § 7.
4. **Jeton proxy (`< 1 h`)** : commandes SSH courtes avec `--auth=adc` avant sous-commande, `COLAB_CLI_REQUEST_TIMEOUT` côté provisioning HTTP et `--timeout 15m` côté Go (jamais `--timeout 0` sur `colab ssh`).

**Plan de repli GPU (`H100` → `A100` 80 Go → `G4` 96 Go → `L4`/`T4` → CPU High-RAM)** :

| Ticket / Usage | Cible nominale | Chaîne de repli autorisée | Limites et impact acceptation |
|---|---|---|---|
| **`T07`** (`cuda-cufft` FP64) | `A100` 80 Go `--high-mem` | `A100` 80 Go ↔ `H100` 80 Go *(jamais `G4`/`L4`/`T4` pour le banc vitesse)* | `T4` + `--allow-slow-fp64` autorisé **uniquement** pour la parité fonctionnelle `n <= 10^8` ; banc vitesse mis en attente si `A100` et `H100` absentes. |
| **`T08`–`T09`** (`cuda-ntt <= 10^10`) | `L4` 24 Go | `L4` 24 Go → `T4` 16 Go → `A100` 80 Go → `G4` 96 Go | `T4` 16 Go couvre `10^10` (`5,62 Go <= 14,7 Go`) et valide le refus OOM code `4` à `10^11`. |
| **`T10`** (multi-GPU + `ADR-0002`) | `A100` + `G4` + `H100` | `H100` → `A100` 80 Go → `G4` 96 Go → `L4`/`T4` | Sans `G4`, relevé `G4` reporté à `T11` ; sans `H100`, `ADR-0002` publié en *Proposed* sans bloquer `J3`. |
| **`T11`** (record `n = 10^11+`) | `G4` 96 Go (`3 · 2^30` jusqu'à `2,227e11`) | `G4` 96 Go → `A100` 80 Go → `H100` 80 Go *(fin de chaîne pour `10^11`)* | `A100`/`H100` 80 Go certifie `10^11` et `1,4847e11` (`A6` satisfait) ; `L4`/`T4` et CPU 51 Go ne peuvent pas remplacer 80–96 Go → pause/report `T11`. |

### 5.4 Gabarits opérationnels (*Builder*, *Grader vierge*, *Correction → Check*), plafond anti-*slop* et grille Go/No-Go

**Brief court — `orchestrator`** : pilote le DAG § 1.3, les 10 verrous séquentiels § 1.1, la séparation *Builder ≠ Grader* (`IA-R3`) et les *one-way doors* (§ 5.3, `IA-R4`) ; interdit toute écriture hors `FibAccel/` (et tout `Fibonacci/.agents/skills.json`) ; exige 1 commit atomique Conventional Commits par ticket après verdict `PASS` du *Grader* vierge ; maintient `CONTEXT.md` en index minimal par jalon (zéro règle en prose, `IA-R5`) ; assure en contexte vierge la revue factuelle des audits rédigés par `qa-bench` (`j0`–`j3`) ; applique le plafond anti-*slop* et s'arrête avant tout dépassement `25,00 CU` ou action irréversible non approuvée ; tient à jour § 7.

**Brief court — *Builder* (`go-core` / `colab-ops` / `cpu-flint` / `cuda-eng`)** :
1. **Contexte minimal** : charge exclusivement le **paquet de contexte minimal** listé dans son ticket § 4 (`CONTEXT.md` + sections exactes `PRD.md` v1.3 + son ticket + clauses `ADR-0001` concernées) — ne pas noyer la fenêtre de contexte avec tout le dépôt.
2. **Exécution *two-way* locale (0 CU)** : n'écrit que ses fichiers `[NEW]`/`[MODIFY]` ; reconfirme d'abord son `EXT-XX` assigné ; travaille en TDD strict (cas limites, injections `2/3/4`, non-tautologie) ; met à jour ses entrées de `contracts/feature_map.md`, `.agents/skills/fibaccel-verify/SKILL.md` et `internal/invariants_test.go` si le verrou lui est attribué ; confine tout temporaire dans `t.TempDir()`/`mktemp -d`.
3. **Interdictions `IA-R5`** : zéro commentaire d'excuse ou de rationalisation ; zéro règle molle ajoutée en prose dans `CONTEXT.md` ; zéro contournement (`//nolint`, `--no-fibgo`, `--allow-slow-fp64`).
4. **Dossier de preuve (`IA-R1`, `IA-R2`) et non-auto-évaluation (`IA-R3`)** : exécute les portes exigées (`make check` / `scripts/check.ps1` / `make check-wsl`) + le parcours compilé `fibaccel-verify`, puis remet son **dossier de preuve exécutable** (commandes exactes, sorties littérales, verdict `EXT-XX`, delta CU) au *Grader* — **le *Builder* ne valide jamais son propre ticket**.

**Brief court — *Grader à contexte vierge* (`qa-bench` sur tickets/gates ; `orchestrator` sur audits rédigés par `qa-bench`)** :
1. **Session vierge (`IA-R3`)** : démarre **sans l'historique de génération du *Builder*** (passe **inter-modèles** recommandée sur les tickets mathématiques/CUDA critiques `T02`, `T04`, `T06`, `T08`, `T09`, `T11`) ; exécution **strictement en série**, seul sur la machine et sur Colab.
2. **Grille d'audit obligatoire** :
   - **Preuve `IA-R1`** : vérifie que chaque critère de la *Definition of Good* est appuyé par une sortie reproductible (jamais « tests verts » seuls).
   - **Anti-tautologie & anti-« faux vert » (`IA-R3`)** : inspecte les tests ajoutés/modifiés pour vérifier qu'ils testent un **oracle indépendant** (`FibGo`, `fibonacci_golden.json`, `__uint128_t`, convolution naïve, identités mathématiques) et ne répètent pas simplement l'implémentation ; vérifie l'absence de relâchement d'assertions, de bascule silencieuse (`--no-fibgo`/`--allow-slow-fp64`) et de commentaires d'excuse. *(Les revues/juges LLM auditent tests, code, diffs et rapports ; ils ne remplacent jamais les oracles mathématiques exacts.)*
   - **Usage réel compilé (`IA-R2`)** : rejoue `.agents/skills/fibaccel-verify/SKILL.md` sur `build/fibaccel(.exe)` selon `contracts/feature_map.md`.
   - **Anti-régression globale & *One-Way Doors* (`IA-R4`, `IA-R5`)** : vérifie `check.ps1`/`make check-wsl`/`internal/invariants_test.go`, `git status --short ../FibGo ../FibPolyglotte` vide, 0 secret (`doctor --check-mcp`), `SessionGuard` et 0 orphelin `[?]`.
   - **Fidélité factuelle des documents** : sur `docs/audits/j*.md`, `ADR-0002`/`0003` et `README.md`, recoupe chaque chiffre ligne par ligne contre les captures brutes sources (zéro estimation non sourcée).
3. **Verdict** : émet `PASS` (preuves chiffrées + delta CU) ou `FAIL` (liste d'écarts bloquants déclenchant la boucle *Correction → Check* `IA-R5`).

**Protocole *Correction → Check déterministe* (`IA-R5`) et plafond anti-boucle de *slop*** :
1. **Session fraîche** : sur tout verdict `FAIL` du *Grader*, échec de porte, bogue réel ou divergence `EXT-01`–`EXT-06`, ouvrir une **session fraîche** (détachée du contexte de génération fautif) avec pour mandat exact de convertir le défaut en **contrôle déterministe `PASS/FAIL` permanent** (`internal/invariants_test.go`, `contracts/`, test unitaire Go/C/CUDA ou script de porte) — jamais en règle de prose dans `CONTEXT.md`.
2. **Preuve rouge → vert obligatoire** : (a) reproduire ou injecter volontairement la panne et vérifier que le nouveau contrôle **échoue au rouge** avec un diagnostic précis ; (b) appliquer le correctif minimal ; (c) confirmer le passage au **vert** et rejouer le *Grader* vierge.
3. **Plafond anti-*slop* (avertissement Lauren Tan)** : au maximum **2 cycles consécutifs de correction** sur un même défaut sans qu'un nouveau contrôle déterministe validé rouge → vert ne rétrécisse objectivement l'écart. Au **3e échec** — ou immédiatement si une tentative contourne un test, un linter ou une garde — **arrêt obligatoire et escalade `Stop / Re-plan`** vers `orchestrator` / humain (empêche d'automatiser une boucle coûteuse de *slop*).

**Grille Go / No-Go** :

| Contrôle | Ticket | Gate | Critère bloquant |
|---|---|---|---|
| Isolation monorepo (`IA-R4`) | Oui | Oui | `git diff --name-only` strictement dans `FibAccel/` (`FibGo/` et `FibPolyglotte/` intacts). |
| 0 dep tierce Go (`IA-R5`) | Oui | Oui | `go list -m all` = 1 ligne (`github.com/agbruneau/Fibonacci/FibAccel`) ; aucun `tool` dans `go.mod` (`invariants_test.go`). |
| Portes qualité & `invariants_test.go` (`IA-R5`) | Oui | Oui | `check.ps1` / `make check` / `make check-wsl` : 0 erreur, 0 alerte lint, 0 CVE, couverture `>= 90,0 %`, `arch_test.go` et `invariants_test.go` verts. |
| Dossier de preuve exécutable (`IA-R1`) | Oui | Oui | Commandes exactes, sorties littérales, oracles et bornes consignés (jamais « tests verts » seuls). |
| Contrat CLI & usage réel compilé (`IA-R2`) | Oui | Oui | Binaire compilé `FIBACCEL_BIN` (jamais `go run`), `contracts/feature_map.md` + `.agents/skills/fibaccel-verify/SKILL.md` rejoués, codes `0/2/3/4/5`, `contracts/fib_*.fibc`, LF/ASCII, `2>&-`. |
| Revue *Grader* contexte vierge (`IA-R3`) | Oui | Oui | Verdict `PASS` d'un évaluateur vierge distinct du *Builder* (anti-tautologie, anti-« faux vert », anti-régression globale, fidélité factuelle des audits/`README.md`). |
| Encodage, PS 5.1 & zéro excuse (`IA-R5`) | Oui | Oui | UTF-8 sans BOM + LF partout ; ASCII pur sur `check.ps1` ; zéro `&&`/`\|\|`, zéro `Set-Content -Encoding UTF8` ; zéro commentaire d'excuse ; correction convertie en check rouge → vert. |
| Hygiène CU & *One-Way Doors* (`IA-R4`) | Si Colab/ADR | Oui | `colab status` vide (0 orphelin `[?]`), `cu_delta >= 0` consigné, plafonds jalons et `25/30 CU` respectés ; approbation humaine sur ADR *Accepted* et actions irréversibles. |
| Non-tautologie & parité (`IA-R3`) | Si moteur/proto | Oui | Faute injectée → code `3` ; SHA-256 `"FIBC"` v1 concordant avec `../FibGo/fibcalc` et `fibonacci_golden.json`. |
| Reconfirmations `EXT` (`IA-R1`, `IA-R5`) | Si assigné | Oui | Chaque `EXT-01..06` du ticket/jalon vérifié contre la source/VM réelle, archivé et encodé en test si écart. |

---

## 6. Matrice des risques opérationnels (`R1`–`R16`) et déclencheurs d'arrêt (`Stop / Re-plan`)

| # | Risque opérationnel | Sévérité | Tickets exposés | Parade intégrée | Déclencheur d'arrêt (`Stop / Re-plan`) |
|---|---|---|---|---|---|
| **R1** | **Fuite de Compute Units** (session oubliée, crash, `SIGINT`/`SIGTERM`, annulation pendant `colab new`, `--session` réutilisée non fermée, orphelin `[?]`, dérive budgétaire) | Critique | `T05`, `T07`–`T11` | Défaut `--target local` (0 CU) ; pré-vol avant `colab new` ; `SessionGuard` armé **avant** `colab new` (`sync.Once` + `WithoutCancel` 30 s, tolère « session inexistante ») ; arrêt explicite des sessions nommées ; `colab status` après chaque bloc ; `colab stop-all --yes` purgeant `[?]`. | **Arrêt immédiat** si : (a) orphelin `[?]` persistant après `stop-all --yes` ; (b) dépassement d'un plafond jalon (`0,50 / 5,00 / 12,00 / 7,50 CU`) ; (c) cumul atteignant **`25,00 CU`** (validation humaine avant arrêt dur **`30,00 CU`**). |
| **R2** | **Erreur d'arrondi FP64 (`maxROE >= 0,40`, `fabs(val_i) >= 2^52` ou `NaN`/`Inf` dans `cuda-cufft`)** | Critique | `T06`, `T07`, `T10` | Table conservatrice `b(N_fft)` (`18..13`), découpage signé strict `w_i > 2^(b-1)` (`E[d^2]` / 4), réduction `maxROE < 0,40` **et** `max_i fabs(val_i) < 2^52`, test `!isfinite(...)` **en premier** → code `3` immédiat, reprise `b - 1` (max 3, `b_min = 10`) uniquement si fini et hors borne, avortement sans `COMMIT` code `3`, 8 défis disjoints. | **Stop / Re-plan** si `maxROE >= 0,40` ou `fabs(val_i) >= 2^52` survient systématiquement dès `n <= 10^10` (recalibrer `b(N_fft)` à `b - 1` avant d'archiver `j1`), ou si un seul défi `PROOF` échoue sous la garde (bogue `SignedCarryOp`). |
| **R3** | **OOM VRAM GPU ou OOM RAM hôte** (crash CUDA, OOM killer, RAM hôte GPU inférieure aux attentes) | Haute | `T04`–`T11` | Gardes pré-allocation avant `cudaMalloc`/`malloc` (`V_alloc <= min(0,92*free_bytes, free_bytes - 1 GiB)` sans double comptage ; `V_ram <= 0,90*MemAvailable` calibré en `T04`/`T05`) → **code `4`** ; 2 tampons *in-place* (libération de `a` avant `S_a`, halos `W_halo` dans `W_cub`). | **Stop / Re-plan** sur tout OOM brutal (`SIGKILL` 137 ou `cudaErrorMemoryAllocation` non prévenu en code `4`), ou si `free_bytes` sur 80–96 Go empêche `n = 10^11` (`47,53 Go`). |
| **R4** | **Échec compilation locale/distante `nvcc`, échec PIE ou `SIGILL` CPU Arrow Lake → Xeon** | Haute | `T04`–`T09`, `T11` | GMP `--enable-fat --with-pic` + `--with-pic` et `-march=haswell -mavx2 -mfma -fPIC` sur MPFR/FLINT (`D9`) ; `nvcc --cudart static` ; repli `--remote-build` (`-std=c++20 -O3 -arch=native` sur Colab CUDA 13.0.88) avec sortie code `4` + `SessionGuard.Close()`. | **Stop / Re-plan** si `SIGILL` (132) survient sur Colab CPU, ou si `build/fib_cuda` échoue à la fois en fatbinary local et sous `--remote-build` : fermer immédiatement la VM et corriger hors-ligne en WSL. |
| **R5** | **Divergence d'un fait externe (`EXT-01`–`EXT-06`) ou dérive taux CU/h `> +25 %`** | Haute | `T03`–`T07`, `T10`–`T11` | Reconfirmations explicites `EXT-01..06` intégrées aux tickets ; conversion `IA-R5` de tout écart en test permanent rouge → vert ; recalibrage facteur RAM (`T04`/`T05`) et taux CU/h (`T05`/`T07`). | **Stop / Re-plan** si une API CUDA 13.0 / FLINT 3.6.0 / `google-colab-cli` invalide une contrainte normative du PRD (ex. `cuFFT` 1D `< 2^30`, retrait `--auth=adc`), ou si un taux CU/h dépasse `+50 %` l'estimation. |
| **R6** | **Indisponibilité GPU premium `H100` / `G4` / `A100`** (`HTTP 412`/`429`) | Moyenne | `T07`, `T10`, `T11` | Fatbinary multi-arch `sm_75..sm_120` ; plan de repli § 5.3 ; max 2 essais espacés avant repli ou pause (zéro boucle de polling). | **Re-plan** selon § 5.3 (`T10` tolère `H100` absent → `ADR-0002` *Proposed* ; `T11` tolère `G4` absent → `A100`/`H100` 80 Go). **Pause** si aucun GPU `>= 80 Go` n'est disponible pour `T07` ou `T11`. |
| **R7** | **Faute d'exactitude silencieuse ou bogue d'algorithme** (`SignedCarryOp`/`CarryOp` non commutatif, signe `±2`, perte `a/c mod p_int` au pas `i = 0`, tautologie) | Critique | `T02`, `T04`, `T06`, `T08`, `T09`, `T11` | Tests exhaustifs hôte (19 683 triplets `SignedCarryOp`, 27 triplets `CarryOp`, CRT optimisé vs canonique, `~S_c[0] = 6` atteint, `INTT(NTT(a)) == a`) ; non-tautologie ; revue *Grader* vierge + inter-modèles (`IA-R3`) ; parité SHA-256 `../FibGo/fibcalc` `0..10^8` + 8 défis. | **Arrêt absolu** au moindre bit divergent (`sha256`, `top18_digits`, `mod10e18`, 1 défi `PROOF`, `cassini_ok`, `doubling_ok` ou mot de garde non nul) jusqu'à correction et test de non-régression rouge → vert. |
| **R8** | **Saturation réseau/disque (8,08 GiB à `n = 10^11`) ou corruption/coupure d'export streamé (`--export-bin` / `--zstd`)** | Moyenne | `T04`, `T11` | Certificat `< 2 Ko` seul par défaut (aucun rapatriement des 8,08 GiB incompressibles sans opt-in `--export-bin`) ; streaming brut `colab --auth=adc ssh -s <name> -- cat <tmp> </dev/null` (sans PTY, jamais `colab download` Base64), séquence post-`PROOF` + `os.Rename` atomique + `defer rm -f <tmp>` sous `WithoutCancel`, xxHash64 `libzstd`, contrôle `verify --parity`. | **Stop / Re-plan** si `verify --parity` rejette en code `3` un fichier streamé depuis Colab ou si un fichier partiel subsiste après échec `PROOF`/SSH. |
| **R9** | **Dérive ou régression dans `FibGo/` ou `FibPolyglotte/`** | Haute | `T01`–`T12` | Isolation absolue dans `FibAccel/` (*one-way door* `IA-R4`) ; lecture seule + repli `$TMP_DIR/fibcalc` ; `git status --short ../FibGo ../FibPolyglotte` à chaque ticket/gate ; rejeu complet `../FibGo/scripts/check.{sh,ps1}` en `T12`. | **Arrêt immédiat** dès qu'un fichier de `FibGo/` ou `FibPolyglotte/` est modifié/non suivi ou que la porte `../FibGo/` échoue. |
| **R10** | **Plafond ALU `INT32` ralentissant `cuda-ntt` 2×64 bits face à `cuda-cufft` FP64 sur `H100`** (`PRD.md` § 11.2) | Moyenne | `T08`–`T10` | Séquencement `J1` (`cuda-cufft` FP64) avant `J2` (`cuda-ntt`) garantissant un étalon rapide dès `J1`, banc comparatif mesuré sur session chaude `H100` en `T10` et arbitrage déterministe dans `ADR-0002` (§ 2.2). | **Re-plan post-`J3`** : si l'Option B d'`ADR-0002` (`R_H100(10^10) > 1,54` et `R_H100(10^9) > 1,35` et `T_fft(H100) <= 0,75 * T_ntt(G4)`) est satisfaite, recommander un chantier `J4` hors périmètre `J0`–`J3` (aucun 4e moteur avant clôture `J3`). |
| **R11** | **Blocage trousseau WSL, clé SSH `ssh-rsa` rejetée (HTTP 400), BOM PowerShell 5.1 ou expiration jeton proxy `< 1 h`** (`PRD.md` § 11.2) | Haute | `T03`, `T05`, `T07`, `T10`, `T11` | Authentification `--auth=adc` (4 scopes) vérifiée par `fibaccel colab doctor`, génération clé `ed25519`, export atomique `SKILL.md` UTF-8 sans BOM + LF vérifié par `internal/invariants_test.go`, et commandes SSH courtes renouvelant automatiquement le jeton proxy `< 1 h` (`State.get_session()`). | **Stop / Re-plan** si `colab doctor` échoue en code `4` (scopes ADC ou clé `ed25519` absents), si un BOM casse le YAML de `SKILL.md`, ou si une session `bench > 45 min` subit une expiration de jeton proxy non renouvelé. |
| **R12** | **Mauvaise configuration `colab-mcp` ou exposition de secrets locaux dans `mcp_config.json`** (`PRD.md` § 11.2) | Haute | `T03` | Fusion documentée de la seule clé `mcpServers.colab-mcp` (`command` + `args`, sans `"timeout"` ni `"timeoutSeconds"`) dans `%USERPROFILE%\.gemini\config\mcp_config.json` côté Windows natif ; `colab doctor --check-mcp` inspecte uniquement cette clé sans lire ni afficher aucun autre serveur ni valeur secrète. | **Arrêt immédiat** si le test `doctor_test.go` (`SUPER_SECRET_DO_NOT_LEAK`) échoue ou si une sortie de `colab doctor --check-mcp` (humaine ou `--json`) expose une autre clé/secret de `mcp_config.json`. |
| **R13** | **Faux vert, tests tautologiques ou biais positif d'auto-évaluation (`IA-R3`, `PRD.md` § 11.2)** | Critique | `T01`–`T12` | Séparation stricte *Builder ≠ Grader* en session vierge ; grille anti-tautologie (oracles indépendants `FibGo`, `fibonacci_golden.json`, `__uint128_t`, 8 défis par rejet) ; passe inter-modèles recommandée sur tickets mathématiques/CUDA ; interdiction des bascules silencieuses (`--no-fibgo`, `--allow-slow-fp64`, `//nolint`). | **Arrêt immédiat** dès qu'un test recopie la logique du moteur testé, qu'un drapeau de garde est relâché pour verdir une porte, ou qu'un *Builder* auto-valide son propre livrable sans passe *Grader* vierge. |
| **R14** | **Échec non capté en usage réel malgré tests unitaires et types verts (`IA-R2`, repère `t=252s`, `PRD.md` § 11.2)** | Haute | `T01`–`T12` | Exécution systématique du binaire compilé `build/fibaccel(.exe)` (jamais `go run`, vérifié par `invariants_test.go`) sur les parcours réels de `contracts/feature_map.md` via le skill persistant `.agents/skills/fibaccel-verify/SKILL.md` à chaque ticket et chaque `GATE-J*`. | **Stop / Re-plan** dès qu'un comportement réel diverge d'un test unitaire vert ; bloquer la clôture, convertir l'écart en scénario permanent de `feature_map.md` + `contracts/` validé rouge → vert (`IA-R5`). |
| **R15** | **Franchissement non contrôlé d'une *one-way door* (`IA-R4`, `PRD.md` § 11.2)** (fuite CU, écriture `FibGo/`, secrets ADC/`mcp_config.json`, rupture `"FIBC"`/JSONL, ADR non approuvé, git destructif) | Critique | `T01`–`T12` | Matrice *One-Way / Two-Way Doors* (§ 5.3, `PRD.md` § 8.1) ; *hard blocks* mécanisés (`invariants_test.go`, `SessionGuard`, `doctor_test.go`, plafonds `25/30 CU`, `git status` sur `FibGo/`) ; approbation humaine explicite obligatoire avant tout franchissement irréversible. | **Arrêt absolu** sur toute tentative ou franchissement sans *hard block* ni feu vert humain ; rétablissement immédiat et ajout d'un contrôle déterministe avant reprise. |
| **R16** | **Spirale de *slop*, empilement de règles en prose ou commentaires d'excuse sans contrôle déterministe (`IA-R5`, `PRD.md` § 11.2)** | Haute | `T01`–`T12` | Conversion obligatoire en session fraîche de chaque correction en contrôle `PASS/FAIL` validé **rouge → vert** (`internal/invariants_test.go` / suites natives) ; `CONTEXT.md` plafonné à l'index minimal ; bannissement des commentaires d'excuse ; **plafond anti-*slop*** de 2 itérations consécutives sans nouveau check déterministe (§ 5.4). | **Stop / Re-plan** au 3e échec récurrent sans nouveau check rouge → vert, ou si un agent ajoute une règle molle en prose dans `CONTEXT.md` ou un commentaire d'excuse dans le code. |

---

## 7. Tableau de suivi d'exécution (`T01`–`T12` + `GATE-J0`–`GATE-J3`)

Légende : `☐` à faire · `⟳` en cours · `☑` validé et commité · `⚠` bloqué / écart externe · `⊘` écarté par ADR. La colonne `Objectifs / Critères / EXT` indique les objectifs primaires (voir § 3.1–§ 3.2 pour les tickets de soutien `O*` et la couverture transverse `A7`). Les chemins en code inline de la dernière colonne désignent les livrables à créer (convertis en liens cliquables lors de leur livraison).

| ID | Jalon / Vague | Objectifs / Critères / `EXT` | Rôle(s) (*Builder* / *Grader*) | Statut | Branche / Commit | Porte de validation | Preuve / *Grader* (`IA-R1`–`IA-R5`) | Budget CU (est. / réel) | Audit / ADR lié |
|---|---|---|---|---|---|---|---|---|---|
| **`T01`** | `J0` / V0 | `O1` · `A1`, `A7` | `go-core` + `orchestrator` / `qa-bench` | `☑` | `main` (`chore(fibaccel): ... (T01)`) | `make check` · `scripts/check.ps1` | `invariants` R→V · `fibaccel-verify` · *Grader* `qa-t01` ☑ | `0,00` / `0,00` | [`docs/adr/0001-architecture.md`](docs/adr/0001-architecture.md) |
| **`T02`** | `J0` / V1 | `O4` · `A1`, `A3`, `A7` | `go-core` / `qa-bench` *(inter-modèles)* | `☑` | `main` (`feat(oracle): ... (T02)`) | `make check` · `scripts/check.ps1` · `verify` | 6 SHA-256 · anti-tautologie · `fibaccel-verify` · *Grader* `qa-t02-v2` ☑ | `0,00` / `0,00` | [`contracts/vectors.json`](contracts/vectors.json) |
| **`T03`** | `J0` / V1 | `O1`, `O5` · `A2`, `A7` · `EXT-02`, `EXT-03` | `colab-ops` / `qa-bench` | `☑` | `main` (`feat(colab): ... (T03)`) | `make check` · `check.ps1` · `doctor --check-mcp` | 0 secret · *one-way* ADC/MCP · `fibaccel-verify` · *Grader* `qa-t03` ☑ | `0,00` / `0,00` | [`docs/colab-antigravity-setup.md`](docs/colab-antigravity-setup.md) |
| **`T04`** | `J0` / V2 | `O2`, `O4` · `A3`, `A4`, `A7`* · `EXT-01` | `cpu-flint` / `qa-bench` *(inter-modèles)* | `☑` | `main` (`feat(cpu-flint): ... (T04)`) | `make check-wsl` + parité `10^8` | `invariants` 0 `fmpz_fib_ui`/`mpz_t`/`fmpz_t` · parité · *Grader* `qa-t04` ☑ | `0,00` / `0,00` | Preuves parité + RSS |
| **`T05`** | `J0` / V3 | `O1`, `O2`, `O5` · `A2`, `A4`, `A7` · `EXT-01`, `02`, `04`, `06` | `colab-ops` + `qa-bench` / `qa-bench` + `orchestrator` | `☐` | — | `make check-wsl` · `make check-colab-smoke` | *One-way* CU · revue factuelle `j0` · 0 orphelin ☐ | `0,05–0,15` / — | `docs/audits/j0-cpu-flint.md` · `docs/adr/0001-architecture.md` |
| **`GATE-J0`** | **`J0` Clôture** | `O1`, `O2`, `O4`, `O5` · `A1`, `A2`, `A3`(CPU), `A4`, `A7` | `qa-bench` + `orchestrator` | `☐` | — | `check.ps1` + `check-wsl` + `doctor --check-mcp` + `smoke` | `fibaccel-verify` · `invariants` · *one-way* `ADR-0001` ☐ | `~0,005` *(inclus J0)* / — | `docs/audits/j0-cpu-flint.md` · `docs/adr/0001-architecture.md` |
| **`T06`** | `J1` / V4 | `O3`, `O4` · `A3`, `A5`, `A7`* · `EXT-05` | `cuda-eng` + `go-core` / `qa-bench` *(inter-modèles)* | `☐` | — | `make build-cuda` · `make check-wsl` | `SignedCarryOp`/`maxROE` R→V · `fibaccel-verify` ☐ | `0,00–0,10` / — | Tests `cuda-cufft` |
| **`T07`** | `J1` / V5 | `O3` · `A3`, `A5`, `A7`* · `EXT-04`, `05`, `06` | `colab-ops` + `go-core` + `qa-bench` / `orchestrator` | `☐` | — | `fibaccel bench` `A100` (`cuda-cufft`) | *One-way* `A100` · revue factuelle `j1` · 0 orphelin ☐ | `1,50–3,50` / — | `docs/audits/j1-cuda-cufft.md` |
| **`GATE-J1`** | **`J1` Clôture** | `O3`, `O4` · `A3`(`cufft`), `A5`(`J1`), `A7` | `qa-bench` + `orchestrator` | `☐` | — | `check.ps1` + `check-wsl` + 0 orphelin | `fibaccel-verify` · `invariants` · contrôle `CONTEXT.md` ☐ | `0,00` / — | `docs/audits/j1-cuda-cufft.md` |
| **`T08`** | `J2` / V6 | `O3` · `A5`, `A7`* | `cuda-eng` / `qa-bench` *(inter-modèles)* | `☐` | — | `make build-cuda` + tests NTT `p1`/`p2` | `static_assert` R→V · anti-tautologie `p1`/`p2` ☐ | `0,00–0,25` / — | Suite tests NTT |
| **`T09`** | `J2` / V7 | `O3`, `O4` · `A3`, `A5`, `A7`* | `cuda-eng` + `go-core` / `qa-bench` *(inter-modèles)* | `☐` | — | `make check-wsl` + parité `10^8` + cert. `10^9`–`10^10` | *One-way* `L4` · `CarryOp` R→V · `fibaccel-verify` ☐ | `0,30–0,60` / — | Parité `cuda-ntt` |
| **`T10`** | `J2` / V8 | `O3` · `A3`, `A5`, `A7`* · `EXT-04`, `06` | `qa-bench` + `cuda-eng` / `orchestrator` | `☐` | — | Banc `A100`/`G4`/`H100` + concordance `sha256` | *One-way* GPU & `ADR-0002` · revue factuelle `j2` ☐ | `5,00–8,00` / — | `docs/audits/j2-cuda-ntt-compare.md` · `docs/adr/0002-h100-specialization.md` |
| **`GATE-J2`** | **`J2` Clôture** | `O3`, `O4` · `A3`, `A5` (complets), `A7` | `qa-bench` + `orchestrator` | `☐` | — | `check.ps1` + `check-wsl` + 0 orphelin | `fibaccel-verify` · validation humaine `ADR-0002` ☐ | `0,00` / — | `docs/audits/j2-cuda-ntt-compare.md` · `docs/adr/0002-h100-specialization.md` |
| **`T11`** | `J3` / V9 | `O2`, `O3`, `O5` · `A6`, `A7`* · `EXT-01`, `04`, `06` | `cuda-eng` + `cpu-flint` + `colab-ops` / `qa-bench` *(inter-modèles)* | `☐` | — | Certificat `10^11` + `3 · 2^30`/`mpn` + `verify --parity` `10^8` | *One-way* `G4` · export R→V · `fibaccel-verify` ☐ | `2,50–5,50` / — | Preuves record `10^11+` |
| **`T12`** | `J3` / V10 | `O5` · `A1`, `A6`, `A7` · `EXT-06` | `orchestrator` + `qa-bench` *(revue croisée)* | `☐` | — | `check.ps1` + `check-wsl` + non-régression `../FibGo/` | `invariants` 0 estimation · *one-way* `ADR-0003` ☐ | `0,00` / — | `docs/audits/j3-scale-record.md` · `docs/adr/0003-integration-fibgo.md` · `README.md` |
| **`GATE-J3`** | **`J3` Clôture** | `O1`–`O5` · `A1`–`A7` (tous) | `qa-bench` + `orchestrator` | `☐` | — | `check.ps1` + `check-wsl` + `smoke` + `../FibGo/scripts/check.sh` | `fibaccel-verify` · `invariants` · revue diff vierge ☐ | `~0,005` / — | `docs/audits/j3-scale-record.md` · `docs/adr/0003-integration-fibgo.md` · diff final |
| **TOTAL** | **`J0`–`J3`** | **`O1`–`O5` · `A1`–`A7` · `EXT-01`–`06`** | **6 rôles (*Builder ≠ Grader*)** | **`3/16`** | — | **4 portes qualité + `invariants` + `fibaccel-verify` + `FibGo/`** | **`3/16` preuves & passes *Grader* vierges** | **Nominal `9,35–18,11` · +35 % `12,62–24,45`** *(alerte `25` / dur `30`)* / **`0,00` réel** | **4 audits + 3 ADR** |
