# Carte des fonctionnalités et parcours utilisateur réel (`IA-R2`)

Ce document inventorie les parcours observables de bout en bout à exécuter sur le **binaire compilé réel** (`./build/fibaccel` sous Linux/WSL ou `.\build\fibaccel.exe` sous Windows — jamais via `go run`).

## Parcours actifs (`J0` / `T01` — CLI noyau & erreurs, `0 CU`)

| ID | Commande sur binaire compilé | Préconditions | Code attendu | Observables obligatoires (`stdout` / `stderr`) |
|---|---|---|---|---|
| **FM-01** | `./build/fibaccel --help` et `./build/fibaccel -h` | Aucune | `0` | `stdout` identique à l'octet près au texte d'usage racine (`PRD.md` § 5.1, 6 lignes, LF pur, ASCII) ; `stderr` vide. |
| **FM-02** | `./build/fibaccel --version` / `-V` et `./build/fibaccel --version extra` | Aucune | `0` puis `2` | Sur `--version` : `fibaccel <version> (<commit>)\n` ; sur `--version extra` : code `2`, `stdout` vide, ligne unique `fibaccel: ...` sur `stderr`. |
| **FM-03** | `./build/fibaccel colab badaction --help`, `./build/fibaccel --bogus --help`, `./build/fibaccel bad --help`, `./build/fibaccel run -- -h` | Aucune | `0`, `2`, `2`, `2` | `colab badaction --help` affiche l'aide `colab` en code `0` ; les 3 autres sortent en code `2` avec `stdout` vide et une ligne `fibaccel: ...` sur `stderr`. |
| **FM-04** | `./build/fibaccel run -- "<val>"` pour `<val> ∈ {"", "+5", "-1", "1_000", "1,000", "0x10", "1e8", " 5 ", "٣", "18446744073709551616"}` | Aucune | `2` | Validation stricte `^[0-9]+$` avant conversion `uint64` : code `2`, `stdout` vide, aucune trace de pile ni texte d'usage recopié sur `stderr`. |
| **FM-05** | Contraintes D2 (`--target local --colab-config`, `--accelerator t4`, `cuda-cufft` sur `T4` sans `--allow-slow-fp64`, `--remote-build` sur `auto`+`cpu`, `--fibgo-bin` + `--no-fibgo`, `bench --export-bin`, `verify` chemin absent/répertoire/`--parity --no-fibgo`, `colab stop-all` sans `--yes` hors TTY) | Chemin valide temporaire pour `--parity --no-fibgo` | `2` | Tous rejetés statiquement à `0 CU` en code `2` avec `stdout` strictement vide. |
| **FM-06** | `./build/fibaccel run --target colab --accelerator L4 --high-mem 10` (avec et sans `-q`) et `--target colab --accelerator A100 10` | Aucune | `4` | `L4 --high-mem` émet `[fibaccel] warning:` sur `stderr` (supprimé par `-q`) puis sort en code `4` (`0 CU`) ; `auto` GPU en `J0` passe la validation statique et sort en code `4` (`0 CU`). |
| **FM-07** | `./build/fibaccel --version 2>&-` et `./build/fibaccel run -1 2>&-` *(POSIX)* | Descripteur `2` fermé | `0` puis `2` | Comportement identique : `stdout` inchangé sur `--version` (`0`), `stdout` vide sur erreur (`2`). |

## Parcours planifiés (`T02`–`T12`)

- **Vérification `"FIBC"` v1 (`T02`, `0 CU`)** : `verify` sur les 6 vecteurs `contracts/fib_*.fibc`, `.fibc.zst`, `--parity`, rejet corruption/troncature en code `3`.
- **Colab pré-vol & sécurité (`T03`, `T06`, `0 CU`)** : `colab doctor --check-mcp`, `colab status`, `colab usage`, zéro fuite de secret tiers.
- **Calcul local `cpu-flint` & exports (`T04`, `0 CU`)** : `run --target local --engine cpu-flint` (`n = 0..10^6`), `--json`, `-q`, `--export-bin --zstd` + `verify`, `--export-dec`.
- **Banc local & Colab (`T05`, `T07`, `T10`, `T11`)** : `bench` local (`0 CU`) puis campagnes série `CPU High-RAM`, `cuda-cufft`, `cuda-ntt`, record `10^11+` et export streamé sans PTY avec `0` session orpheline.
