# Ingénierie de plateforme, DevSecOps et pyramide de preuves — Plateforme `Fib`

> Ancrage méthodologique : *Solutions Architect's Handbook (Fourth Edition)* [[1]](REFERENCES.md#ref-1) — **Chapitre 14** (*DevOps and Solution Architecture Framework* : *Golden Paths*, *Policy as Code*, *DevSecOps*, tests continus) et **Chapitre 17** (*Solution Delivery & Testing*).

---

## 1. Ingénierie de plateforme locale, chaîne de build et *Golden Paths* (`0 CU / 0 USD`)

Suite au retrait volontaire des workflows cloud externes (`e4603dc`), la plateforme `Fib` fonctionne comme une **plateforme développeur interne autonome (*Self-Contained Local IDP*)** dont `100 %` des portes qualité, d'interopérabilité et de preuves formelles s'exécutent localement à **`0 CU / 0 USD`** sur Windows 11 et Linux/WSL2.

La chaîne de build racine ([`Makefile`](../Makefile) : `build`, `check`, `check-{cpu,gpu,colab,cockpit}`, `test-interop`, `test-wasm-verifier`, `verify-formal`, `clean`) compile les modules indépendants (`go 1.26.1`, injection `-ldflags` de `Version`/`Commit`), tandis que les `4` fichiers `*/scripts/tools.env` synchronisés (`CPU/`, `GPU/`, `Colab/`, `Cockpit/`) épinglent l'outillage Go (`golangci-lint@v2.15.0`, `govulncheck@v1.7.0`, plus `gosec@v2.30.0` et `benchstat` dans `CPU/`) :

| *Golden Path* (Racine du dépôt) | Commande POSIX / WSL2 | Commande Windows PowerShell 5.1 | Ce qui est prouvé |
|---|---|---|---|
| **Porte monorepo intégrale (`9` étapes)** | `make check` | `powershell -ExecutionPolicy Bypass -File scripts\check.ps1` | Sync `tools.env` 4 voies, liens Markdown racine, `verify_docs` + `--self-test`, `verify_invariants --module all` + `--self-test`, portes `CPU/`, `GPU/`, `Colab/` (`0 CU`), `Cockpit/` (`0 CU`, auto `--go-only` sous Linux sans Node `>= 22`/`pnpm` natif) et `test-interop` |
| **Hygiène & contrats racine rapide** | `bash scripts/check.sh --root-only` | `powershell -ExecutionPolicy Bypass -File scripts\check.ps1 -RootOnly` | Étapes 1–3 : sync `tools.env`, liens Markdown, `verify_docs` (`7/7`) + `--self-test` et `verify_invariants --module all` + `--self-test` |
| **Interopérabilité inter-moteurs** | `make test-interop` | `powershell -ExecutionPolicy Bypass -File scripts\test-interop.ps1` | Parité bit à bit `CPU` ↔ `GPU` sur `"FIBC"` v1, `"LUCC"` v1, `pair`, `sci` (`P=1,7,15,34`), `TitanCert v1.1/v1.2`, Merkle `16 MiB`, Ed25519, `CompareCerts` + témoins négatifs |
| **Vérificateur WASM hors-ligne** | `make test-wasm-verifier` | `powershell -ExecutionPolicy Bypass -File scripts\test-wasm-verifier.ps1` | `GOOS=js GOARCH=wasm go vet ./cmd/titancert-wasm`, build `titancert.wasm`, `0` `package.json` dans `GPU/`, `tsc --noEmit --checkJs` (`0` erreur) et Playwright E2E `5/5` (`0` requête hors loopback) |
| **Bootstrap outillage formel** | `bash formal/scripts/bootstrap.sh` | `powershell -ExecutionPolicy Bypass -File formal\scripts\bootstrap.ps1` | Installation idempotente hors dépôt avec vérification SHA-256 ([`formal/tools.env`](../formal/tools.env) : `Z3 5.4.1`, `tla2tools.jar 1.8.0`) |
| **Vérification formelle unifiée** | `make verify-formal` | `powershell -ExecutionPolicy Bypass -File formal\scripts\verify-formal.ps1` | Verrou AST `gen_smt.go --check`, `Z3` `QF_BV` (`55/55` `unsat`), `rapid` + fuzzers `testing.F` (`-fuzztime 2s`), `TLA+ TLC` (`3` modèles principaux : `GCController`, `CockpitScheduler`, `ProcessSupervision`, sans `-deadlock`) en `< 60 s` |
| **Qualification par mutations** | — | `powershell -ExecutionPolicy Bypass -File formal\scripts\test-mutations.ps1` | Injection en `%TEMP%` (`0` fichier dépôt modifié) de `14` fautes sur `3` familles : `M-SMT-1..5` (`Z3` + `gen_smt --overlay`), `M-PROP-1..6` (`go test -overlay` `CPU`/`Cockpit`) et `M-TLA-1..3` (`TLC`) — **`14/14` détectées** |
| **Campagne OOC locale opt-in (`Profil A/B`)** | — | `powershell -ExecutionPolicy Bypass -File scripts\campaign-win.ps1 -Profile A -DryRun` | Pilote Windows → WSL2 (`0 CU`, `0 o` écrit en `-DryRun`), garde *fail-closed* `fsutil sparse queryflag` + `SparseFile`, suivi VHDX `t + 5 s` (`reclaim_ratio >= 0,90`), plafond `--max-tbw-gib 2500` et télémétrie NVMe `smartctl -j -A` optionnelle |

---

## 2. Pyramide de vérification déterministe à cinq étages

```mermaid
flowchart TB
    L5["Étage 5 — Preuves formelles mathématiques & Mutations (formal/ : Z3 QF_BV 55/55 unsat, TLA+ TLC 3 modèles, 14/14 mutations)"]
    L4["Étage 4 — Interopérabilité croisée & E2E hors-ligne (test-interop CPU x GPU, Playwright Cockpit 10/10 & WASM 5/5)"]
    L3["Étage 3 — Tests property-based, Fuzzing & Sanitizers natifs (rapid, 22 fuzzers Go, ASan/UBSan 50/50, TSan 9/9, compute-sanitizer)"]
    L2["Étage 2 — Suites unitaires sous -race & Planchers de couverture bloquants (>= 90 % CPU/Web, > 90 % strict Go/natif, >= 95 % 8 paquets critiques)"]
    L1["Étage 1 — Policy-as-Code AST & Gardes binaires (4 arch_test.go, verify_invariants.go, verify_docs.go 7/7, 0 zmm, 0 spill PTX, readelf -d)"]

    L1 --> L2 --> L3 --> L4 --> L5
```

### 2.1 *Policy-as-Code* et discipline de témoins négatifs (`PROTO-04`)

Toute règle architecturale critique est encodée sous forme de vérificateur AST Go stdlib sans dépendance (`0-dep`) accompagné de son propre **auto-test négatif en mémoire (`--self-test`)** prouvant que la garde échoue réellement lorsqu'une violation est introduite :
- **[`scripts/verify_docs.go`](../scripts/verify_docs.go) (`7/7` règles + `--self-test` `7/7`)** :
  1. en-tête `FIBC` (`24 o` × 4 emplacements : `CPU`, `GPU`, `Cockpit` Go & TS) ;
  2. barèmes Colab CU/h (`L4 = 3.09`, `A100 = 13.10`, `2026-12-23`, `45 s`) entre `Colab/internal/budget/budget.go`, `Cockpit/web/src/lib/validators.ts` et `Colab/README.md` ;
  3. compteurs DAG des `4` `arch_test.go` (`CPU 9/7`, `GPU 11/13/4`, `Colab 9/10/5`, `Cockpit 10/22/2`) contre la documentation ;
  4. seuil récursif Fermat (`DefaultFermatRecLimbs = 704`) ;
  5. validité des liens relatifs et ancres GFM (racine `*.md`, `Docs/**/*.md`, `GPU/docs/**/*.md` hors `adr/`) ;
  6. conformité PowerShell 5.1 ASCII pur des `4` `.ps1` racine ;
  7. parité inter-modules (`7a–7d`) : `19` constantes `fibc`, `29` constantes `cert`/`oracle`, `2` tables de primalité (`42` + `7`), `37` tags JSON `TitanCertificate` × 4, `16` `error_code` × 5, seuil mémoire `1536 MiB` (`NTTBudgetKneeBytes`) × 3, et `34` fonctions AST normalisées SHA-256 (`CPU` ↔ `GPU`).
- **[`scripts/verify_invariants.go`](../scripts/verify_invariants.go) (`--module cpu|gpu|colab|cockpit|all` + `--self-test`) & [`CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go)** : profils modulaires (`9` contrôles `cpu`, `14` `gpu`, `10` `colab`, `11` `cockpit` + contrôles transversaux sur `Docs/**`, `formal/**` et `.agents/skills/`, interdisant `.agents/skills.json` et l'héritage `Architecture/`). `GPU/`, `Colab/` et `Cockpit/` y délèguent via leurs `internal/invariants_test.go`, tandis que `CPU/internal/invariants_test.go` exécute en autonomie `11` sous-tests `TestRepoInvariants` + `TestMarkdownLinksValid` (`12` garde-fous : UTF-8 sans BOM + LF strict, isolation inter-modules, `0` dépendance Go sur `GPU`/`Colab`/`Cockpit`, confinement `unsafe`, `0 //nolint`, `NoLinkname`, `NoReadMemStats`, `0 zmm`, `SEC-EXEC-01` zéro shell, `0` conversion base 10, `0` style JSX inline, hygiène de couverture).

### 2.2 Synthèse des métriques de test par module

Les plans de test détaillés des moteurs et de l'orchestrateur résident dans [`CPU/docs/TESTING.md`](../CPU/docs/TESTING.md), [`GPU/docs/TESTING.md`](../GPU/docs/TESTING.md) et [`Colab/docs/TESTING.md`](../Colab/docs/TESTING.md). Les planchers bloquants imposent **`>= 90,0 %`** sur `CPU/` (et `Cockpit/web/` Vitest : `>= 90 %` lignes/instructions/fonctions, `>= 80 %` branches), **`> 90,0 %` strict** sur `GPU/` (Go, C++20, CUDA host), `Colab/` et `Cockpit/` Go, et **`>= 95,0 %`** sur les `8` paquets critiques (`GPU/{fibc,oracle}`, `Colab/{budget,remoteprobe,report}`, `Cockpit/{domain,artifacts,scheduler}`) :

| Module / Cible | Couverture vérifiée | Fuzzing / PBT / Sanitizers | Portes statiques & Sécurité |
|---|---|---|---|
| **`CPU/`** (*FibCalc v6.0.0*) | **`91,1 %`** (`-race`, plancher `>= 90,0 %`) | `10` fuzzers `testing.F` + `2` fichiers `pgregory.net/rapid` (`6` tests : `property_test.go` `5`, `merkle_rapid_test.go` `1`) + parité ASM (`61` noyaux) + `26` vecteurs dorés + `test/e2e` | DAG `9/7`, `golangci-lint@v2.15.0`, `gosec@v2.30.0 -tags purego`, `govulncheck@v1.7.0`, `0 zmm`, `6` cross-builds (`CPU/Makefile` `build-all` : `linux`/`windows`/`darwin` `amd64`+`arm64`) |
| **`GPU/`** (*FibTitan*) | Go **`93,5–93,7 %`** (`fibc` `95,9 %`, `oracle` `95,4 %`) · C++20 **`93,60 %`** · CUDA host **`91,48 %`** | `3` fuzzers (`11,8M` exéc.) + `12` vecteurs dorés binaires + C++20 ASan/UBSan `50/50` & TSan `9/9` + CUDA host ASan/UBSan `3/3`, device `3/3` (`--full-leaf`) & `compute-sanitizer` `0` erreur | DAG `11/13/4`, `golangci-lint`, `govulncheck`, `0` spill PTX (`300/300`), `readelf -d`, WASM `tsc --checkJs` + Playwright `5/5` |
| **`Colab/`** (*FibColab v1.0.0*) | Go **`93,8–93,9 %`** (`budget` `98,3 %`, `remoteprobe` `99,8 %`, `report` `97,6 %` Win / `95,7 %` WSL2) | `7` fuzzers `testing.F` `0-dep` (`make fuzz-smoke`) + suite E2E locale `0 CU / 0 USD` sous `FakeClient` + validation `py_compile` (Win & Linux) de `remote_agent.py` | DAG `9/10/5`, `golangci-lint`, `govulncheck`, `ZeroCUAutomatedGates`, smoke binaire + `4` témoins `exit 2` |
| **`Cockpit/`** (*FibCockpit v1.3*) | Go **`91,8–92,0 %`** (`domain` `98,6 %`, `artifacts` `95,3 %`, `scheduler` `97,3 %`) · Web Vitest **`93,81 %`** (`57/57`) | `2` fuzzers `testing.F` `0-dep` (`FuzzNormalizeExitCode`, `FuzzSchedulerStateMachine`) + Playwright E2E `10/10` sur `cockpit.exe -tags embed_web` | DAG `10/22/2`, `golangci-lint`, `govulncheck`, `tsc --noEmit`, ESLint `0` constat, `py_compile` `wsl_supervisor.py` |

---

## 3. Architecture de vérification formelle (`formal/`)

Le répertoire [`formal/`](../formal/tools.env) complète la pyramide par trois familles de preuves mécaniques épinglées par SHA-256 hors dépôt (`formal/scripts/bootstrap.{ps1,sh}`) et guidées par trois skills dédiés ([`verify-formal-arith`](../.agents/skills/verify-formal-arith/SKILL.md), [`verify-formal-states`](../.agents/skills/verify-formal-states/SKILL.md), [`verify-formal-concurrency`](../.agents/skills/verify-formal-concurrency/SKILL.md)) :

1. **Preuves arithmétiques SMT (`Z3 5.4.1` [[11]](REFERENCES.md#ref-11), logique `QF_BV` pure)** : `4` spécifications `.smt2` (`0` script Python Z3) totalisant **`55` obligations SMT prouvées `unsat`** (`ntt_arith.smt2` : `23`, `garner_192.smt2` : `18` dont `15` `check-sat` et `3` `check-sat-using qfbv`, `memory_sat.smt2` : `10`, `oracle_bitlen.smt2` : `4`) couvrant la réduction Solinas/Montgomery des premiers NTT $P_1, P_2, P_3$, la reconstruction CRT Garner 192 bits sans débordement, l'exactitude Q128 de `ExactBitlen`/`ExactBitlenLucas` et l'arithmétique saturante des budgets mémoire. [`formal/smt/gen_smt.go`](../formal/smt/gen_smt.go) verrouille par empreinte AST ([`formal/smt/ast_lock.json`](../formal/smt/ast_lock.json)) `8` fichiers Go, `31` constantes et `18` fonctions de `CPU/`, formant avec `TestNTTKernelsParity20` et `TestArithKernelsParity` une chaîne de preuve composée jusqu'aux `61` noyaux assembleur (`31` `amd64` + `30` `arm64`).
2. **Tests property-based à états et fuzzing (`rapid` + `testing.F`)** : générateurs `pgregory.net/rapid v1.3.0` dans `CPU/` (`TestMerkleBuilderRapid` sur la pureté Merkle RFC 6962 [[5]](REFERENCES.md#ref-5) + `5` propriétés algébriques et de parité dans `property_test.go`), complétés par les tests concurrents de comptage de références de `GCController` (`arena_gc_test.go`), la parité ASM (`61` noyaux) et `2` fuzzers à états `testing.F` `0-dep` dans `Cockpit/` (`FuzzNormalizeExitCode`, `FuzzSchedulerStateMachine`, exécutés `-fuzztime 2s` dans `verify-formal`).
3. **Model checking concurrent (`TLA+ TLC 1.8.0` [[10]](REFERENCES.md#ref-10) sur OpenJDK 21+, sans `-deadlock`)** : exploration exhaustive de l'espace d'états (avec `-metadir` en répertoire temporaire) de [`GCController.tla`](../formal/tla/GCController.tla) (`44 199` états, `6` invariants dont `DepthMatchesActive` et `RestoredWhenIdle`, `2` propriétés de vivacité ; témoin négatif `GCController_SharedBug.cfg` exécuté à part via [`verify-formal-concurrency`](../.agents/skills/verify-formal-concurrency/SKILL.md), brisant `RestoredWhenIdle` en `4` étapes sur partage d'instance), [`CockpitScheduler.tla`](../formal/tla/CockpitScheduler.tla) (`35 364` états, verrou `engineBuildMu` *writer-preference*, ordre canonique `heavyLocalSem -> gpuLocalSem -> colabSem`, `5` invariants dont `ShutdownColabSafetyNetComplete` prouvant le correctif `EX-B8.3`, et `4` propriétés de vivacité sans famine ni interblocage) et [`ProcessSupervision.tla`](../formal/tla/ProcessSupervision.tla) (`136` états, jalons `--grace-seconds` + marge Go, `4` invariants dont `NoOrphanedProcessGroup` et `SpillDirCleanedOnNormalOrCancelExit` sur Windows Nested Job Objects et `wsl_supervisor.py`).
4. **Qualification continue des preuves par mutations** : [`formal/scripts/test-mutations.ps1`](../formal/scripts/test-mutations.ps1) valide que la chaîne formelle détecte **`14/14`** régressions injectées en `%TEMP%` (`M-SMT-1..5`, `M-PROP-1..6`, `M-TLA-1..3`) tout en laissant le dépôt strictement intact (`0` modification suivie).

---

> **Référence DAS 2027** : [`das/INDEX.md`](das/INDEX.md) · chapitre 13 (architecture détaillée et vulgarisation `CPU/` & `GPU/`) : [`das/13-moteurs-calcul-fibonacci.md`](das/13-moteurs-calcul-fibonacci.md).
