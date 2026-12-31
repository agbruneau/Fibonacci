# Ingénierie de plateforme, DevSecOps et pyramide de preuves — Plateforme `Fib`

> Ancrage méthodologique : *Solutions Architect's Handbook (Fourth Edition)* [[1]](REFERENCES.md#ref-1) — **Chapitre 14** (*DevOps and Solution Architecture Framework* : *Golden Paths*, *Policy as Code*, *DevSecOps*, tests continus) et **Chapitre 17** (*Solution Delivery & Testing*).

---

## 1. Ingénierie de plateforme locale et *Golden Paths* (`0 CU / 0 USD`)

Suite au retrait volontaire des workflows cloud externes (`e4603dc`), la plateforme `Fib` fonctionne comme une **plateforme développeur interne autonome (*Self-Contained Local IDP*)** dont `100 %` des portes qualité, d'interopérabilité et de preuves formelles s'exécutent localement à **`0 CU / 0 USD`** sur Windows 11 et Linux/WSL2 :

| *Golden Path* (Racine du dépôt) | Commande POSIX / WSL2 | Commande Windows PowerShell 5.1 | Ce qui est prouvé |
|---|---|---|---|
| **Porte monorepo intégrale** | `make check` | `powershell -ExecutionPolicy Bypass -File scripts\check.ps1` | Sync `tools.env` 4 voies, liens Markdown, `verify_docs` (`7/7`), `verify_invariants`, portes complètes `CPU/`, `GPU/`, `Colab/`, `Cockpit/` et `test-interop` |
| **Hygiène & contrats racine rapide** | `bash scripts/check.sh --root-only` | `powershell -ExecutionPolicy Bypass -File scripts\check.ps1 -RootOnly` | Sync `tools.env`, liens Markdown, `verify_docs` + `--self-test`, `verify_invariants --module all` + `--self-test` |
| **Interopérabilité inter-moteurs** | `make test-interop` | `powershell -ExecutionPolicy Bypass -File scripts\test-interop.ps1` | Parité bit à bit `CPU` ↔ `GPU` sur `"FIBC"` v1, `"LUCC"` v1, `pair`, `sci` (`P=1,7,15,34`), `TitanCert v1.1/v1.2`, Merkle `16M`, Ed25519, `CompareCerts` + témoins négatifs |
| **Vérificateur WASM hors-ligne** | `make test-wasm-verifier` | `powershell -ExecutionPolicy Bypass -File scripts\test-wasm-verifier.ps1` | Build `titancert.wasm`, `tsc --noEmit --checkJs` (`0` erreur) et Playwright E2E `5/5` (`0` requête réseau hors loopback) |
| **Vérification formelle unifiée** | `make verify-formal` | `powershell -ExecutionPolicy Bypass -File formal\scripts\verify-formal.ps1` | Verrou AST `gen_smt.go`, `Z3` `QF_BV` (`42/42` `unsat`), `rapid` + `testing.F`, `TLA+ TLC` (`3` modèles concurrents) en `< 60 s` |
| **Qualification par mutations** | — | `powershell -ExecutionPolicy Bypass -File formal\scripts\test-mutations.ps1` | Injection de `14` fautes ciblées en `%TEMP%` via `go test -overlay` (`0` fichier dépôt modifié, `14/14` détectées) |

---

## 2. Pyramide de vérification déterministe à cinq étages

```mermaid
flowchart TB
    L5["Étage 5 — Preuves formelles mathématiques & Mutations (formal/ : Z3 QF_BV 42/42 unsat, TLA+ TLC 3 modèles, 14/14 mutations)"]
    L4["Étage 4 — Interopérabilité croisée & E2E hors-ligne (test-interop CPU x GPU, Playwright Cockpit 10/10 & WASM 5/5)"]
    L3["Étage 3 — Tests property-based, Fuzzing & Sanitizers natifs (rapid, 15 fuzzers Go, ASan/UBSan 50/50, TSan 9/9, compute-sanitizer)"]
    L2["Étage 2 — Suites unitaires sous -race & Planchers de couverture bloquants (> 90 % global, >= 95 % paquets critiques)"]
    L1["Étage 1 — Policy-as-Code AST & Gardes binaires (4 arch_test.go, verify_invariants.go, verify_docs.go 7/7, 0 zmm, 0 spill PTX, readelf -d)"]

    L1 --> L2 --> L3 --> L4 --> L5
```

### 2.1 *Policy-as-Code* et discipline de témoins négatifs (`PROTO-04`)

Toute règle architecturale critique est encodée sous forme de vérificateur AST Go stdlib sans dépendance (`0-dep`) accompagné de son propre **auto-test négatif en mémoire (`--self-test`)** prouvant que la garde échoue réellement lorsqu'une violation est introduite :
- **[`scripts/verify_docs.go`](../scripts/verify_docs.go) (`7/7` règles + `--self-test`)** : taille d'en-tête `FIBC` (`24 o` × 4), barèmes Colab CU/h (`budget.go` ↔ `validators.ts` ↔ `Colab/README.md`), compteurs DAG des `4` `arch_test.go` contre la documentation, seuil récursif Fermat (`704` limbes), validité de tous les liens relatifs et ancres GFM, conformité PowerShell 5.1 ASCII pur, et parité AST SHA-256 des `34` fonctions partagées `CPU` ↔ `GPU`.
- **[`scripts/verify_invariants.go`](../scripts/verify_invariants.go) & [`CPU/internal/invariants_test.go`](../CPU/internal/invariants_test.go)** : UTF-8 sans BOM + LF strict, isolation inter-modules, `0` dépendance Go sur `GPU`/`Colab`/`Cockpit`, confinement `unsafe`, `0 //nolint`, `SEC-EXEC-01` zéro shell, `0` conversion base 10, `0` style JSX inline, hygiène de couverture et liens Markdown valides sur tous les modules, `Docs/`, `formal/` et `.agents/skills/`.

### 2.2 Synthèse des métriques de test par module

| Module / Cible | Couverture vérifiée | Fuzzing / PBT / Sanitizers | Portes statiques & Sécurité |
|---|---|---|---|
| **`CPU/`** (*FibCalc v6.0.0*) | **`91,1 %`** (plancher `>= 90,0 %`) | `10` fuzzers `testing.F` + `2` suites `pgregory.net/rapid` (`6` propriétés) + `26` vecteurs dorés | DAG `9/7`, `golangci-lint`, `gosec -tags purego`, `govulncheck`, `0 zmm`, `6` cross-builds |
| **`GPU/`** (*FibTitan*) | Go **`93,5–93,7 %`** (`fibc` `95,9 %`, `oracle` `95,4 %`) · C++20 **`93,60 %`** · CUDA host **`91,48 %`** | `3` fuzzers (`11,8M` exéc.) + `12` vecteurs dorés + C++20 ASan/UBSan `50/50` & TSan `9/9` + CUDA `compute-sanitizer` `0` erreur | DAG `11/13/4`, `golangci-lint`, `govulncheck`, `0` spill PTX (`300/300`), `readelf -d`, WASM Playwright `5/5` |
| **`Colab/`** (*FibColab*) | Go **`90,8–90,9 %`** (`budget` `98,8 %`, `remoteprobe` `99,7 %`) | Suite E2E locale `0 CU / 0 USD` sous `FakeClient` + validation `py_compile` de `remote_agent.py` | DAG `9/10/5`, `golangci-lint`, `govulncheck`, `ZeroCUAutomatedGates` |
| **`Cockpit/`** (*FibCockpit v1.3*) | Go **`91,8–92,0 %`** (`domain` `98,6 %`, `scheduler` `97,3 %`) · Web Vitest **`93,81 %`** (`57/57`) | `2` fuzzers `testing.F` `0-dep` (`exitnorm`, `scheduler`) + Playwright E2E `10/10` sur `cockpit.exe -tags embed_web` | DAG `10/22/2`, `golangci-lint`, `govulncheck`, `tsc --noEmit`, ESLint `0` constat, `py_compile` `wsl_supervisor.py` |

---

## 3. Architecture de vérification formelle (`formal/`)

Le répertoire [`formal/`](../formal/tools.env) complète la pyramide de tests par trois familles de preuves mécaniques épinglées par SHA-256 hors dépôt (`formal/scripts/bootstrap.{ps1,sh}`) et guidées par trois skills dédiés sous [`.agents/skills/`](../.agents/skills/verify-formal-arith/SKILL.md) :

1. **Preuves arithmétiques SMT (`Z3 5.4.1`, logique `QF_BV` pure)** : `4` spécifications `.smt2` totalisant **`42` obligations `check-sat` prouvées `unsat`** (réduction Solinas/Montgomery des premiers NTT $P_1, P_2, P_3$, reconstruction CRT Garner 192 bits sans débordement, exactitude Q128 de `ExactBitlen`/`ExactBitlenLucas` et arithmétique saturante des budgets mémoire). [`formal/smt/gen_smt.go`](../formal/smt/gen_smt.go) verrouille par empreinte AST ([`formal/smt/ast_lock.json`](../formal/smt/ast_lock.json)) `8` fichiers, `31` constantes et `18` fonctions Go de `CPU/` afin qu'aucune modification du code ne puisse désynchroniser silencieusement les théorèmes Z3.
2. **Tests à états (*Stateful Property-Based Testing*)** : machines à états aléatoires `pgregory.net/rapid` sur l'arbre de Merkle RFC 6962, le comptage de références de `GCController` et la parité entre noyaux assembleur et Go pur, complétées par `2` fuzzers à états `testing.F` `0-dep` dans `Cockpit/`.
3. **Model checking concurrent (`TLA+ TLC 1.8.0` sans `-deadlock`)** : exploration exhaustive de l'espace d'états de [`GCController.tla`](../formal/tla/GCController.tla) (`44 199` états + modèle négatif `GCController_SharedBug` démontrant le contre-exemple), [`CockpitScheduler.tla`](../formal/tla/CockpitScheduler.tla) (`35 364` états, absence de famine et d'interblocage sur les 4 verrous) et [`ProcessSupervision.tla`](../formal/tla/ProcessSupervision.tla) (`104` états, absence de groupe de processus orphelin sous Windows Nested Job Objects et `wsl_supervisor.py`).
