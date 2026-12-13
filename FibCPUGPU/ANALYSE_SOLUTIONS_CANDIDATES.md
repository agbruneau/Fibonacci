# `FibCPUGPU` — Analyse des solutions candidates et architecture cible (`1B` à `100B`, `0 CU`)

> **Projet `FibCPUGPU`** · Synthèse d'architecture (`architect`) · Régime : **100 % local (`0 CU`, zéro Google Colab)** · Aligné sur les conventions du monorepo (`"FIBC"` v1, `sci` `O(1)` sans base 10, preuve *commit-then-challenge* `< 2 Ko`, orchestrateur Go `0` dépendance tierce, [`AGENTS.md`](../AGENTS.md)).
>
> **Dossiers techniques sources** : [Index `FibCPUGPU`](README.md) · [Dossier 01 — Infrastructure & baselines](dossiers/01-infrastructure-et-baselines.md) · [Dossier 02 — Algorithmes exacts `100B`](dossiers/02-algorithmes-exacts-100b.md) · [Dossier 03 — Listes contiguës & streaming](dossiers/03-listes-contigues-et-streaming.md) · [Analyse comparative du monorepo](../architecture/analyse-comparative-et-decision.md).
>
> **Discipline épistémique** : toute grandeur **[MESURÉ]** provient d'une exécution directe sur cet hôte (`Core Ultra 9 275HX`, `63,38 Gio` DDR5, `RTX 5080 Laptop 15,92 Gio` GDDR7, Windows 11 + WSL2 Ubuntu 24.04) ou d'un relevé certifié du monorepo ; toute grandeur **[VÉRIFIÉ]** résulte d'une preuve par script arithmétique exact ou d'un audit du code source ; toute grandeur **[PROJETÉ]** est une estimation analytique ancrée sur ces mesures physiques.

---

## 1. Résumé exécutif et recommandation retenue

**Verdict** : aucune des approches actuelles du monorepo (`FibCPU`, `FibGPU`, `FibPolyglotte`) ne franchit `100B` en local (`exit 4` systématique sur `FibCPU` à `146,7 Gio`, `cpu-flint` à `74,3–84,9 Gio` et `cuda-ntt` à `36,2 Gio` VRAM **[MESURÉ]**), et toutes exécutent les listes contiguës sur **1 seul cœur CPU**. L'architecture recommandée pour **`FibCPUGPU/`** combine trois briques complémentaires — **`C3 + C4 + C5`** — pilotées par un **orchestrateur Go `1.26+` stdlib sans dépendance tierce**, avec comme prérequis d'hôte `.wslconfig` (`memory=52GB`) sous WSL2 (ou une exécution hybride sur la RAM Windows native de `63,38 Gio`) :

1. **Calcul exact `50B` et `100B` en local (`C3`, `0 CU`)** : moteur hybride **CPU `64 Gio` DDR5 + GPU `RTX 5080 16 Gio` GDDR7** par **CRT séquentiel à 3 nombres premiers 64 bits** sur limbes naturels base $2^{64}$ (`0` dépaquetage 48 bits, **`>= 33,68` bits de marge CRT** **[VÉRIFIÉ]**). Sur le lien PCIe Gen 5 ×8 mesuré (`28,65 Go/s`, `asyncEngineCount = 1`, `14,69 Gio` VRAM libres → garde `13,51 Gio`), le mode **`C(i)` direct $N = 5\cdot 2^{28}$ (`10,4 Gio` VRAM, `28,8 Gio` RAM hôte)** exécute le pas final `50B → 100B` en **`8,22 s` [PROJETÉ]**, complété par **`C(ii-b)` (Karatsuba + $N = 5\cdot 2^{27}$, `12,0 Gio` VRAM double-tamponné, `8,65 s`)** pour les bus PCIe `< 23,6 Go/s` et **`C(iii)` (Bailey 4-step hors-VRAM, `<= 2,2 Gio` VRAM, `13,35 s`)** pour dépasser `250B+`.
2. **Ordonnanceur algébrique de jalons (`C4`, `Milestone DAG`)** : sur `-list 1B,10B,50B,100B` (`13,9716 Go` exacts en 4 trames `"FIBC"` v1 **[VÉRIFIÉ]**), la chaîne **`1B → 5B → 10B → 50B → 100B`** combinant Doubling $2k$ et **Quintupling $P_{\text{hi}}$-partagé** économise **`-35,83 %` d'éléments NTT** (`-35,10 %` de papillons **[VÉRIFIÉ]**) face à 4 calculs indépendants, ramenant les 4 jalons exacts à **`14,05 s` calcul+PCIe** et **`~16–18 s` wall-to-wall** en page cache (**`~18–21 s`** en écriture durable `O_DIRECT+fsync`) **[PROJETÉ]**, tout en livrant $F(n-1)$ pour la preuve `< 2 Ko` à chaque jalon.
3. **Moteur parallèle de listes contiguës (`C5`)** : séparation contractuelle de trois régimes incompatibles — (Mode 1) sous-plages exactes `[A..B]` accélérées par **`L1-Tiled Limb-Stripe`** à **`4 023,7–4 036,4 termes/s`** sur 24 cœurs à `1B` (`1 050,8 Go/s` effectifs pour `2,74 Go/s` DDR5, **`14,0×`** vs naïf 24T, **`52,2×`** vs naïf 1T **[MESURÉ]**), (Mode 2) checkpoints stridés $Q^\Delta$ à 3 produits asymétriques, et (Mode 3) parcours intégral `0..100B` en représentation $O(1)$ exécuté réellement sur RTX 5080 en **`36,43 ms`** (`mod 2^64`, `2 744,8 Gterms/s`) et **`479,73 ms`** (`sci u192` + ancrage `BigFloat<4>` garanti **0 dérive d'arrondi** jusqu'à `precision = 34`) **[MESURÉ]**, avec **`Warp-Coalesced Matrix Leapfrog Q^32`** saturant la GDDR7 à **`828,3 Go/s`** (`8,26×` vs écriture non coalescée) **[MESURÉ]**.
4. **Deux règles physiques démontrées** : (a) la co-exécution horizontale $a^2$ (GPU) $\parallel$ $c^2$ (CPU) est **contre-productive** au-delà de `500M` (ralentit de `4,0×–5,8×` dès que $\rho = T_C/T_G \approx 7\text{–}10\times$ **[VÉRIFIÉ/PROJETÉ]**) — les 24 cœurs servent exclusivement le pipeline vertical 3 étages et les branches secondaires du DAG ; (b) `zstd` n'apporte aucun gain sur les flux binaires Fibonacci (`1,0000×` **[MESURÉ]**) et reste réservé au texte `sci-ASCII` (`3,40×` à `P = 7` **[MESURÉ]**).

---

## 2. Cadrage mathématique et physique des 4 paliers (`1B`, `10B`, `50B`, `100B`)

### 2.1 Dimensionnement binaire exact des 4 jalons `"FIBC"` v1 **[VÉRIFIÉ]**

Par la formule de Binet évaluée en `Decimal` à 120 chiffres significatifs (parties fractionnaires toutes éloignées de 0 et 1 d'au moins `0,099`, contre-vérifiée bit-à-bit sur les 5 valeurs certifiées `1M..10B` du monorepo), chaque trame `"FIBC"` v1 ([`FibCPU/internal/fibc/format.go`](../FibCPU/internal/fibc/format.go)) comprend `24` octets d'en-tête little-endian suivis de $L = \lceil \mathrm{bitlen}/64 \rceil$ limbes `uint64` LSW-first :

| Palier | $N$ | `bitlen` exact | Limbes `uint64` ($L$) | Charge utile $8L$ (SI / IEC) | Trame `"FIBC"` v1 (`24 + 8L`) | Taille SI / IEC |
|---|---:|---:|---:|---:|---:|---:|
| **`1B`** | `1 000 000 000` | `694 241 913` | `10 847 530` | `86,780 Mo` / `82,760 Mio` | `86 780 264 o` | `0,0868 Go` / `0,0808 Gio` |
| **`10B`** | `10 000 000 000` | `6 942 419 136` | `108 475 299` | `867,802 Mo` / `827,601 Mio` | `867 802 416 o` | `0,8678 Go` / `0,8082 Gio` |
| **`50B`** | `50 000 000 000` | `34 712 095 681` | **`542 376 496`** | `4,339 Go` / `4,041 Gio` | `4 339 011 992 o` | `4,3390 Go` / `4,0410 Gio` |
| **`100B`** | `100 000 000 000` | `69 424 191 362` | **`1 084 752 991`** | `8,678 Go` / `8,082 Gio` | `8 678 023 952 o` | `8,6780 Go` / `8,0820 Gio` |
| **Total (4 jalons)** | — | — | **`1 746 452 316`** | `13,9716 Go` / `13,0121 Gio` | **`13 971 618 624 o`** | **`13,9716 Go` / `13,0121 Gio`** |

**Seuil critique pour la NTT** : $F(50\text{B})$ compte `542 376 496` limbes, soit **`+5 505 584` limbes (`+1,025 %`) au-dessus de $2^{29}$**. Sa convolution carrée acyclique (`2L = 1 084 752 992`) franchit donc $2^{30}$ de `1,025 %`, ce qui rend décisif le support du **radix-5** ($N = 5\cdot 2^{28} = 1\,342\,177\,280$ au lieu de $2^{31} = 2\,147\,483\,648$, économisant `37,5 %` de VRAM).

### 2.2 Distinction formelle des 3 régimes de listes (`P1`, `P2a`, `P2b`) et mur $\Theta(N^2)$

Produire « la liste jusqu'à $N$ » recouvre trois problèmes aux ordres de grandeur physiques incommensurables :

| Régime | Contrat d'entrée | Représentation par terme | Volume / Complexité | Faisabilité à `100B` en local (`0 CU`) |
|---|---|---|---|---|
| **(P1) Liste de jalons exacts** | `-list 1B,10B,50B,100B` (ou indices arbitraires) | Exacte `"FIBC"` v1 + `sci` `O(1)` + preuve `< 2 Ko` | **`13,9716 Go`** (`4` trames) · $O(M(N)\log N)$ réduit par DAG | **Faisable** (`~16–21 s` wall **[PROJETÉ]**, `2,5 %` du NVMe libre) |
| **(P2a) Sous-plages exactes `[A..B]` & checkpoints stridés** | `--range A..B` ($W$ borné) ou `--stride Δ` ($M$ jalons) | Exacte `"FIBC"` v1 ou `sci` `O(1)` | $\Theta(W\cdot B)$ (`[A..B]`) · $\Theta(M L_N \log \min(L_\Delta, L_N))$ (stridé) | **Faisable** sur fenêtres bornées (`4 024 t/s` en `sci` à `1B`, borné NVMe `24,7 t/s` en `bin`) |
| **(P2b) Parcours contigu intégral `0..N` exact** | `0..N` en limbes exacts `uint64` | Exacte `"FIBC"` v1 | **Mur quadratique $\Theta(N^2)$** (`433,90 Eo` à `100B`) | **Physiquement impossible** (stockage, DRAM et silicium) |
| **(P2b) Parcours contigu intégral `0..N` en flux $O(1)$** | `--stream sci\|mod` sur `0..N` | `sci-stream` (`u128`/`u192`) ou `mod-stream` (`u64`/CRT) | **Linéaire $\Theta(N)$** ($O(1)$ RAM/thread) | **Exécuté et validé** (`36,4 ms` `mod 2^64` / `479,7 ms` `sci u192` GPU **[MESURÉ]**) |

**Preuve du mur quadratique $\Theta(N^2)$ de `0..N` exact** ([Dossier 03, §1](dossiers/03-listes-contigues-et-streaming.md#L18-L66)) **[VÉRIFIÉ]** :
Avec $\alpha = \log_2(\varphi)/64 \approx 0{,}01084753$ irrationnel (équirépartition de Weyl), la somme des charges utiles de `0..N` vaut :
$$V_{\text{ceil}}(N) = \sum_{k=0}^{N} \left\lceil \frac{k \log_2(\varphi)}{64} \right\rceil \times 8 = \frac{\log_2(\varphi)}{16} N^2 + \left(4 + \frac{\log_2(\varphi)}{16}\right) N + o(N) \approx 0{,}04339012\,N^2 \text{ octets}$$
et le trafic mémoire naïf $3\times$ (`a += b` : 2 lectures + 1 écriture) vaut $T_{3\times}(N) = 3 V_{\text{ceil}}(N)$ :

| Palier $N$ | Volume utile $V(N)$ **[VÉRIFIÉ]** | Trafic mémoire $3\times$ **[VÉRIFIÉ]** | DDR5 $3\times$ (`75,6 Go/s` naïf 24T) **[PROJETÉ]** | GDDR7 $3\times$ (`828,3 Go/s`) **[PROJETÉ]** | Plancher ALU L1d 24T (`0` DRAM) **[PROJETÉ]** | Écriture NVMe $1\times$ (`1,68–2,14 Go/s`) **[PROJETÉ]** |
|---|---:|---:|---:|---:|---:|---:|
| **`1B`** | **`43,39 Po`** (`38,54 Pio`) | `130,17 Po` | `19,93 jours` | `1,82 jour` | `1,43 jour` | `234,6–299,0 jours` |
| **`10B`** | **`4,34 Eo`** (`3,76 Eio`) | `13,02 Eo` | `5,46 ans` | `181,9 jours` | `143,4 jours` | `64,2–81,8 ans` |
| **`50B`** | **`108,48 Eo`** (`94,09 Eio`) | `325,43 Eo` | `136,4 ans` | `12,45 ans` | `9,81 ans` | `1 605–2 046 ans` |
| **`100B`** | **`433,90 Eo`** (`376,35 Eio`) | **`1,30 Zo`** (`1 301,7 Eo`) | `545,6 ans` *(ou `461,3 ans` @`89,4 Go/s`)* | `49,80 ans` | **`39,25 ans`** | **`6 422–8 184 ans`** |

Même sans aucune écriture disque ni aucun accès DRAM ($5{,}424 \times 10^{19}$ additions 64 bits exécutées en cache L1d pur à $4{,}38 \times 10^{10}$ limbes/s **[MESURÉ]**), `0..100B` exact prendrait **`39,25 ans`**. `FibCPUGPU` doit donc verrouiller dès le CLI un **garde-fou $\Theta(N^2)$ (`exit 4`)** sur les listes exactes dépassant le budget disque/temps, et aiguiller vers `(P1)`, `(P2a)` ou `(P2b)` en $O(1)$.

---

## 3. Diagnostic chiffré de l'existant (`FibCPU`, `FibGPU`, `FibPolyglotte`) et profil matériel mesuré (`0 CU`)

### 3.1 Profil matériel exact et bandes passantes mesurées sur cet hôte **[MESURÉ]**

Relevés directs effectués par `bench-infra` ([Dossier 01](dossiers/01-infrastructure-et-baselines.md)) et recoupés par `algo-stream` ([Dossier 03](dossiers/03-listes-contigues-et-streaming.md)) :

- **CPU** : `Intel Core Ultra 9 275HX` (`Arrow Lake-HX`), **24 cœurs / 24 threads** (`8 P-cores × 48 Kio L1d / 3 Mio L2` + `16 E-cores × 32 Kio L1d / 4×4 Mio L2` = `896 Kio L1d`, `40 Mio L2`, `36 Mio L3`, sans SMT). ISA : `AVX2`, `FMA`, `BMI2` (`mulx`), `ADX` (`adcx`/`adox`), `SHA-NI` (**pas d'AVX-512**). Tuile L1d sûre sur P-cores et E-cores simultanément : **`<= 16 Kio`/paire** (`S = 1 024` limbes).
- **RAM DDR5** : **`63,38 Gio`** hôte (`2 × 32 Gio` DDR5-5600, pic théorique `89,60 Go/s`). **Goulet WSL2 actuel** : aucun `%USERPROFILE%\.wslconfig` présent → `MemTotal = 31,03 Gio` (`MemAvailable ~29,4–30,3 Gio`), bloquant `50B`/`100B` sous Linux tant que `memory=52GB`–`54GB` n'est pas configuré.
- **GPU CUDA** : `NVIDIA GeForce RTX 5080 Laptop GPU` (Blackwell `sm_120`, `60 SM`, `48 Mio` L2, `100 Kio` smem/SM, **`15,920 Gio` GDDR7 / `14,692 Gio` libres** → budget garde strict `min(0,92·free, free - 1 Gio) = 13,51 Gio`, pic GDDR7 théorique `896,06 Go/s`, `FP32/FP64 = 64`, pilote `595.79`, CUDA `13.0`). **Découverte matérielle déterminante** : lien actif en charge **PCIe Gen 5 ×8** et **`asyncEngineCount = 1`** (un seul moteur DMA, sérialisant H2D et D2H sur une enveloppe agrégée unique).
- **Stockage & toolchains** : unique NVMe physique `SK hynix HFS001TEJ9X101N` (`953,87 Gio` / `1 024,2 Go`), partition `C:` **`515,6 Gio` (`553,6 Go`) libres** (WSL2 `ext4.vhdx` adossé à `C:`). **`G:` est un montage virtuel `FAT32` Google Drive — à ne jamais cibler pour les E/S.** Toolchains vérifiés : Go `1.27.4` (Win) / `1.27.0` (WSL2), Rust `1.99.1` (Win) / `1.98.0` (WSL2), GCC `13.3.0`, `nvcc 13.0`, FLINT `3.6.0` + GMP `6.3.0` + MPFR `4.2.2` statiques AVX2, Mojo `1.1.0` (WSL2), `zstd 1.5.6`.

| Sous-système mesuré sur l'hôte | Régime / protocole | Débit mesuré **[MESURÉ]** | Ratio / enseignement d'architecture |
|---|---|---:|---|
| **CUDA PCIe H2D / D2H pinné** (`256 Mio`) | 1 stream `cudaMallocHost` | **`28,66` / `28,63 Go/s`** | `~91 %` du plafond PCIe Gen 5 ×8 |
| **CUDA PCIe bidirectionnel simultané** | 2 streams `s1` H2D + `s2` D2H | **`28,72 Go/s` agrégé** (`14,36`/sens) | **Sérialisé par `asyncEngineCount = 1`** : budgéter `H2D + D2H` sur `28,65 Go/s` |
| **CUDA recouvrement DMA + calcul** | `s_copy` H2D + `s_comp` kernel | **`85,5 %` d'overlap effectif** | Le calcul NTT recouvre bien un transfert unidirectionnel |
| **GDDR7 VRAM RTX 5080** | D2D `cudaMemcpyAsync` / `add u64` / `Leapfrog Q^32` écriture | **`767,9`** / **`790,5`** / **`828,3 Go/s`** | **`27,6×`** PCIe (`8,84×` DDR5) ; `88,2–92,4 %` du pic GDDR7 |
| **CPU L1d `32 Kio` (add `u64` + retenue, 3×)** | 1T `_addcarry_u64` → 24T `adcq` / `L1-Tiled` 24T (`1B`) | `81,8` → **`1 000,4`** / **`1 050,8 Go/s`** | **`41,7–43,8 Glimbs/s`** agrégés (**`11–14×`** DDR5) |
| **CPU DDR5 hors cache (add `u64`, 3×)** | `512 Mio`/op `adcq` 1T → 24T (et 24 tuiles `1B` naïf) | `12,1` → **`89,42 Go/s`** (`75,60 Go/s` 24T `1B`) | `99,8 %` du pic DDR5-5600 ; gain `L1-Tiled` / DDR5 vérifié |
| **NVMe WSL2 `ext4.vhdx` (`512 Mio`)** | `O_DIRECT+fsync` / page cache / buffered+`fsync` | **`1,68–2,14`** / `6,06` / `1,10–1,18 Go/s` | Variance normale SLC/`ext4.vhdx` ; `13,97 Go` = `6,5–8,3 s` `O_DIRECT` |
| **Compression `zstd -1 -T0`** | `sci-ASCII P=7` (`21 o/t`) vs binaires Fibonacci (`u64` / `FIBC`) | **`116,5 Mterms/s` (`3,40×`)** vs **`1,0000×`** | `zstd` utile **uniquement** sur `sci-ASCII` (`2,68×` à `P=34`), nul sur binaires |

### 3.2 Baselines mesurées et plafonds exacts bloquant `50B` et `100B`

**Baselines certifiées sur cet hôte** ([`analyse-comparative-et-decision.md`](../architecture/analyse-comparative-et-decision.md), [Dossier 01 §3](dossiers/01-infrastructure-et-baselines.md#L97-L136)) **[MESURÉ]** :
- **Jalons `1B` / `10B`** : `FibGPU cuda-ntt` **`236 ms` / `962,8 ms`** compute (`477 ms` / `1,43 s` wall, `141,1 Mio` RAM hôte), `FibGPU cpu-flint` (`T=8`) `757 ms` wall / **`6,70 s`** compute (`9,38 s` wall), `FibCPU fibcalc` PGO **`790 ms` / `8,80 s`** compute (`1,28 s` / `13,56 s` wall, `10,90 Gio` RAM), `FibPolyglotte` `poly:rust` `1,94 s` / `19,23 s` et `poly:go` `2,23 s` / `21,93 s` wall.
- **Mode liste existant (vérifié à l'octet près)** : sur `100M..100M+200` (`none` / `bin` `1,744 Go`), `FibCPU` met `215,6 ms` / `1 023,3 ms`, `cpu-flint` `189,7 ms` / `1 392,7 ms`, et `cuda-ntt` **`353,1 ms`** / `1 547,3 ms` (pire que CPU car `run_cuda_list_range` itère en mono-thread CPU !). Sur `0..100000` (`sci`), `fibcalc` atteint `795k t/s` (`125,8 ms`) et `cpu-flint` `494k t/s` (`202,4 ms`).

**Audit des plafonds exacts bloquant `50B` (`S = 4,04 Gio`) et `100B` (`S = 8,08 Gio`)** **[VÉRIFIÉ + `exit 4` MESURÉ]** :

| Sous-projet / moteur | Plafonds audités dans le code source | Comportement à `50B` | Comportement à `100B` | Défauts en mode liste |
|---|---|---|---|---|
| **`FibCPU/` (`fibcalc`)** | `largeWordPools` capé à `512M` mots (`4,00 Gio`, [`pool.go`](../FibCPU/internal/bigfft/pool.go#L41-L82), miss dès `~24,5B`) ; `fftSizeThreshold` capé à `k=16` ([`fft.go`](../FibCPU/internal/bigfft/fft.go#L223-L238)) ; `CalculationArena` `2,66×` (`10,73` / `21,47 Gio`, [`arena.go`](../FibCPU/internal/fibonacci/memory/arena.go#L29-L58)) ; `EstimateMemoryUsage` = `18× + 1,26 Gio` ([`budget.go`](../FibCPU/internal/fibonacci/memory/budget.go#L52-L74)) | **`exit 4`** (`74,00 Gio > 64G` ; `PolValues = 8,13 Gio`) | **`exit 4`** (`146,74 Gio`, OOM assuré sur `63,4 Gio`) | `ComputeRange` **1 thread** ([`list.go`](../FibCPU/internal/fibonacci/list.go#L123-L185)) ; `ComputeIndices` sans partage multiplicatif (`delta <= 64`) |
| **`FibGPU/` (`cpu-flint`)** | Garde `fib_check_ram_guard` = `10,5·S` (`T=8`) / `9,1875·S` (`T=7`) ([`fib_flint.c`](../FibGPU/engines/cpu-flint/src/fib_flint.c#L444-L567)) ; plafonné à `T <= 8` (`16` cœurs inactifs) | **`exit 4`** en WSL2 (`42,43` / `37,13 Gio` > `29,4 Gio` ; passerait si `.wslconfig >= 48GB`) | **`exit 4`** même sur hôte `63,4 Gio` (`84,86` / `74,25 Gio` > `57,0 Gio`) | `fib_list_range` **1 thread** ; défaut `fib_flint.c:975` confinant `--list-stdin` à **1 thread** (`201,6` vs `65,5 ms` avec `--threads 8`) |
| **`FibGPU/` (`cuda-ntt`)** | Découpage 48 bits (`+33 %` élém.) + **2 tampons NTT simultanés (`16·n_fft`) + pool `1,5·S`** résidents en VRAM ([`ntt_2p64.cu`](../FibGPU/engines/cuda/src/ntt_2p64.cu#L1168-L1236), [`carry_cub.cuh`](../FibGPU/engines/cuda/include/carry_cub.cuh#L130-L150)). Plafond exact mesuré : **`max_supported_n = 37 119 342 902`** (`12,54 Gio`, `n_fft = 2^29`) | **`exit 4`** (`18,12 Gio` > `14,69 Gio` libres ; `n_fft = 3·2^28`) | **`exit 4`** (`36,23 Gio` = `2,28×` VRAM ; `n_fft = 3·2^29`) | `run_cuda_list_range` ([`takahashi.cu`](../FibGPU/engines/cuda/src/takahashi.cu#L753-L925)) 100 % **CPU 1 thread** `u128` ; `list_stdin` recrée `NttWorkspace` de zéro |
| **`FibGPU/` (`cuda-cufft`)** | FP64 (`FP32/FP64 = 64` sur RTX 5080), garde VRAM dépassée dès `10B` (`19,56 > 15,78 Go`) | **`exit 4`** dès `10B` | **`exit 4`** dès `10B` | Quirk `--allow-slow-fp64` en `list` |
| **`FibPolyglotte/`** | NTT stdlib pure (`Go`/`Rust` `19–22 s` à `10B`), `MAX_LIST = 100 000` | Hors cible (`> 100 s` / RAM) | Hors cible | Liste bornée à `100 000` termes |

---

## 4. Analyse des 5 solutions candidates (`C1` à `C5`)

### 4.1 `C1` — Évolution Go pur hors-cœur / NTT 4-step (`FibCPU++`)

- **Principe** : remplacer l'anneau de Fermat en RAM de `internal/bigfft` par une **NTT 4-step séquentielle à 3 premiers 64 bits** en Go pur (`0` dépendance), avec tampons alloués hors-tas (`mmap` anonyme en tout-RAM ou fichier NVMe temporaire si RAM libre `< 32 Gio`) et `GOMEMLIMIT` strict.
- **Dimensionnement et performances [PROJETÉ]** : en tout-RAM Windows natif (`63,4 Gio`), pic RAM **`~29–32 Gio`** ; en mode hors-cœur `mmap` (WSL2 `31 Gio`), `~100–150 Go` écrits sur NVMe pour `100B`. Ancré sur `FibCPU win-fast = 8,80 s` à `10B` (facteur $n\log n$ de `5,35×` à `50B` et `11,00×` à `100B`), le temps de calcul vaut **`~47–75 s` à `50B`** et **`~97–155 s` à `100B`**.
- **Arbitrage** : portable `100 %` Go sans GPU, mais pénalisé par l'absence d'intrinsèques BMI2/AVX2 et de gestion mémoire déterministe dans le compilateur Go (`8×–12×` plus lent que `C3`). **Non retenu comme moteur principal** ; utile uniquement si un repli sans C/CUDA est exigé ailleurs.

### 4.2 `C2` — Moteur CPU natif pur (Rust / C17-FLINT / Mojo AVX2) à CRT séquentiel en RAM `64 Gio`

- **Principe** : exécuter la **NTT 4-step séquentielle à 3 premiers 64 bits sur limbes base $2^{64}$** sur les 24 cœurs DDR5 (`8P+16E`, `BMI2` `mulx` + `ADX` `adcx`/`adox` + `AVX2`), avec un seul tampon NTT actif (`10,00 Gio` à `100B`) et Garner CRT 192 bits en flux.
- **Comparaison des chaînes natives** :
  - **Rust `1.99.1` (`rayon` + BMI2/ADX) ou C17/C++20 natif** : pic RAM contenu à **`~28,8–31 Gio`** à `100B` (compatible `63,4 Gio` Windows ou WSL2 `memory=52GB`), zéro GC, work-stealing adapté aux 8P+16E. Ancré sur `cpu-flint = 6,70 s` à `10B`, les temps projetés sont **`~40,1 s` à `50B`** et **`~82,5 s` à `100B`** **[PROJETÉ]**.
  - **C17 / FLINT `3.6.0`** : passe `50B` (`~35,8 s` **[PROJETÉ]**, `37,1–42,4 Gio`) si `.wslconfig >= 48GB`, mais **échoue à `100B`** (`74,3–84,9 Gio > 63,4 Gio`) sans découpage Karatsuba manuel autour de `flint_mpn_sqr` (`~46–52 Gio`, `~110 s` **[PROJETÉ]**).
  - **Mojo `1.1.0` (WSL)** : cantonné à WSL2, sans gain démontré sur Rust/C17 pour l'arithmétique entière scalaire BMI2/ADX ni écosystème Blackwell CUDA `13.0`.
- **Arbitrage** : **`6×–8×` plus lent que `C3`** sur la RTX 5080, mais **retenu comme moteur de secours CPU autonome** (sans GPU) et comme socle de l'étage hôte de `C3`.

### 4.3 `C3` — Co-exécution hybride CPU `64 Gio` + GPU RTX 5080 `16 Gio` (CRT séquentiel 3×64b base $2^{64}$)

**Solution centrale retenue pour `50B` et `100B` en local (`0 CU`)** ([Dossier 02 §3.4](dossiers/02-algorithmes-exacts-100b.md#L169-L307)). Elle supprime simultanément les trois goulets de `FibGPU cuda-ntt` en passant aux **limbes naturels `uint64`** (`0` expansion 48 bits) et à **1 seul premier résident à la fois** en VRAM.

#### Triplet de nombres premiers NTT 64 bits et preuve de non-débordement **[VÉRIFIÉ par script]**

L'ancien second premier de `FibGPU` ($2^{64} - 2^{34} + 1$) n'étant pas congru à $1 \pmod 5$, `algo-exact` a exhibé et vérifié (Miller–Rabin déterministe, factorisation complète de $p_j - 1$, racines primitives, réduction 3-passes PTX) un triplet $> 2^{63}$ (strictement disjoint de l'espace `CHALLENGE` $[2^{62}, 2^{63})$) supportant simultanément les **radices `{2, 3, 5}`** jusqu'à $15\cdot 2^{32}$ :

| Premier | Forme algébrique | Hexadécimal | $(v_2, v_3, v_5)$ | $g_j$ | Réduction rapide PTX / x86-64 |
|---|---|---|---|---:|---|
| **$p_1$** *(Goldilocks)* | $2^{64} - 2^{32} + 1$ | `0xffffffff00000001` | `(32, 1, 1)` | `7` | Réduction Goldilocks directe ($2^{64}\equiv 2^{32}-1$) |
| **$p_2$** *(Solinas pur)* | $2^{64} - 2^{40} + 1$ | `0xffffff0000000001` | `(40, 2, 1)` | `19` | 3-passes **sans multiplication** (`(hi << 40) - hi`) |
| **$p_3$** *(pseudo-Solinas)* | $2^{64} - 241\cdot 2^{32} + 1$ | `0xffffff0f00000001` | `(32, 1, 1)` | `7` | 3-passes ($\varepsilon_3 < 2^{40}$, identique à `ct_mulmod_p2_3pass`) |

- **Constantes Garner 192 bits vérifiées (`10 010` cas)** : $p_1^{-1}\bmod p_2 = \texttt{0xfffffefffefeff01}$, $p_2^{-1}\bmod p_3 = \texttt{0x0000000011111101}$ (`29` bits), $(p_1 p_2)^{-1}\bmod p_3 = \texttt{0x0fedcb9a99abcde0}$.
- **Borne de non-débordement CRT** : $M = p_1 p_2 p_3 \approx 2^{192{,}00}$. Pour toute convolution linéaire de longueur $N$, $c_i \le L(2^{64}-1)^2 < N(2^{64}-1)^2$ conserve **`34,68` bits de marge** à $N = 5\cdot 2^{27}$, **`34,42` bits** à $3\cdot 2^{28}$, **`34,00` bits** à $2^{30}$, **`33,68` bits** à $5\cdot 2^{28}$ (`34,68` bits sur $L \le N/2$, cible `100B`) et **`32,68` bits** à $5\cdot 2^{29}$ (`250B`).

#### Arbitrage des 3 variantes GPU sur le pas final `50B → 100B` **[PROJETÉ sur mesures #7]**

Ancrage conservateur : `88,94 G-papillons/s` sur RTX 5080 (dérivé de `962,8 ms` **[MESURÉ]** à `10B`), lien PCIe `28,65 Go/s` avec **`asyncEngineCount = 1`** (`T_PCIe = (H2D + D2H)/28,65`), recouvrement DMA+calcul **`85,5 %`**, garde VRAM stricte **`13,51 Gio`** (sur `14,69 Gio` libres) :

| Variante `C3` au pas `50B → 100B` (`a²` + `c²`, 3 premiers) | VRAM totale (vs `13,51 Gio`) | RAM hôte pic | $T_{\text{GPU}}$ **[PROJETÉ]** | `H2D + D2H` (`T_PCIe`) | Temps mur hôte **[PROJETÉ]** | Sensib. @`12 Go/s` | Rôle retenu |
|---|---|---:|---:|---:|---:|---:|---|
| **`C(i)` Direct $N = 5\cdot 2^{28}$** *(1-buf, `d_in` hôte)* | **`10,4 Gio` (OK, +3,1)** | **`28,8 Gio`** | **`5,49 s`** | `78,1 Go` (`2,73 s`) | **`8,22 s`** | `12,00 s` | **Vainqueur défaut sur cet hôte** (le plus rapide et le plus simple) |
| `C(i)+` Direct $N = 5\cdot 2^{28}$ *(1-buf, `d_in` GPU)* | `14,4 Gio` **(Rejeté)** | `28,8 Gio` | `5,49 s` | `60,8 Go` (`2,12 s`) | *`7,61 s` (hors garde)* | *`10,56 s`* | Écarté (`> 13,51 Gio` sur `14,69 Gio` libres) |
| **`C(ii-b)` Karatsuba + $N = 5\cdot 2^{27}$** *(2-buf)* | **`12,0 Gio` (OK, +1,5)** | **`28,8 Gio`** | `7,96 s` | `91,1 Go` (`3,18 s`) | **`8,65 s`** | **`9,60 s`** | **Mode adaptatif PCIe `< 23,6 Go/s`** (`-20 %` @`12 Go/s`) |
| `C(ii-c)` Karatsuba + $N = 2^{29}$ + queue `1,025 %` | `10,2 Gio` (OK) | `28,8 Gio` | `8,54 s` | `92,0 Go` (`3,21 s`) | `9,23 s` | `10,19 s` | Dominé par `C(i)` et `C(ii-b)` (coût du terme croisé `X_2`) |
| **`C(iii)` Bailey 4-step hors-VRAM** *(tuilé)* | **`<= 2,2 Gio` (OK, +11,3)** | `30,7 Gio` | `5,49 s` | `335,8 Go` (`11,72 s`) | **`13,35 s`** | `29,66 s` | **Repli extensible `250B+`** ou GPU `8 Gio` |

#### Maîtrise du pic RAM hôte (`28,8 Gio`) et pipeline asynchrone à 3 étages

Trois invariants prouvés ramènent le pic RAM hôte à **`28,8 Gio`** à `100B` : (1) **troncature acyclique à `2L` limbes** (la queue $N - 2L$ nulle, contrôlée par sentinelle GPU, n'est ni transférée ni stockée → `8,08 Gio` par résidu), (2) **Garner CRT *in-place* sur $p_3$** par anneau pinné `256 Mio` écrivant le carré final par-dessus `R_1`, et (3) **fusion Takahashi + streaming `"FIBC"` v1 + `SHA-NI`** pendant l'arrivée de $p_3$ de $c^2$ (la partie fractionnaire Binet `0,900766` fixe `bitlen` sans ambiguïté ; le limbe de tête est contre-vérifié avant `COMMIT`, sinon `exit 3`). L'étage CPU (Garner 192b `mulx`/`adcx` + retenues sur 96 blocs L2) ne consomme que **`0,39–0,58 s`** en DDR5 à `89,4 Go/s` **[PROJETÉ]**, totalement masqué derrière le GPU.

```mermaid
flowchart LR
    subgraph S1["Étage 1 — CUDA Stream Compute"]
        G1["NTT fwd + Sqr + NTT inv (p_{j+1})\n10,0 Gio 1-buf C(i) / 5,0 Gio 2-buf C(ii-b)"]
    end
    subgraph S2["Étage 2 — CUDA Stream DMA PCIe (asyncEngineCount=1)"]
        D1["Transfert pinné 64 Mio (28,65 Go/s agrégés)\nRecouvrement calcul/DMA mesuré : 85,5 %"]
    end
    subgraph S3["Étage 3 — 24 cœurs CPU (AVX2 / BMI2 / SHA-NI)"]
        H1["p_2 : Garner k_1 in-place\np_3 : Garner 192b + retenues L2\n+ fusion Takahashi + SHA-NI + NVMe FIBC"]
    end
    G1 -. "cudaEventRecord" .-> D1
    D1 -. "anneau pinné 256 Mio" .-> H1
```

**Preuve contre la co-exécution horizontale $a^2$ (GPU) $\parallel$ $c^2$ (CPU)** ([Dossier 02 §3.5](dossiers/02-algorithmes-exacts-100b.md#L289-L307)) **[VÉRIFIÉ/PROJETÉ]** :
Avec $\rho = T_C / T_G$ et facteur de contention DDR5 $\alpha \approx 1{,}15$, la barrière Takahashi impose $G(\rho) = 2 / (\alpha\max(1,\rho)) > 1 \iff \rho < 2/\alpha \approx \mathbf{1{,}74}$. Or à `10B..100B`, $\rho \in [7, 10]$ : déléguer $c^2$ au CPU **ralentit le pas de `4,0×` à `5,8×`**. Les 24 cœurs CPU doivent être dédiés **exclusivement** au pipeline vertical 3 étages et aux branches secondaires du DAG.

### 4.4 `C4` — Ordonnanceur algébrique `Milestone DAG`

- **Identités vérifiées sur $k \in \{0..500\}$** ([Dossier 02 §2](dossiers/02-algorithmes-exacts-100b.md#L41-L128)) **[VÉRIFIÉ]** :
  - État canonique $(F(k), L(k))$ donnant $F(k-1) = (L(k) - F(k))/2$ en $O(L)$ (preuve `< 2 Ko` immédiate à chaque jalon) ;
  - **Doubling $2k$** en 2 carrés stricts *in-place* (forme Takahashi sur $F(k)^2$ et $F(k-1)^2$) ;
  - **Quintupling $5k$** : $S = F(k)^2$, $Q = S^2$, $P_F = 25Q + 25\varepsilon S + 5$, $P_L = P_F - 10\varepsilon S - 4$, puis $F(5k) = F(k)P_F$ et $L(5k) = L(k)P_L$ ;
  - **Optimisation $P_{\text{hi}}$-partagé (*overlap-add* à 2 blocs, $M = 2L_k + 1$)** : comme $|P_F - P_L| < 2^{64M}$, la moitié haute $P_{\text{hi}}$ est identique pour $P_F$ et $P_L$ (à une retenue/emprunt scalaire près). Réutiliser $\widehat{F}, \widehat{L}, \widehat{P_{\text{hi}}}$ ramène `10B → 50B` à $N = 5\cdot 2^{26}$ (**`2,50 Gio`/tampon VRAM** au lieu de `5,00 Gio`) et bat Takahashi depuis zéro de **`-13,7 %`** (`4,631G` vs `5,369G` élém.).
- **Économie mesurée/vérifiée sur `-list 1B,10B,50B,100B`** :

| Stratégie sur `-list 1B,10B,50B,100B` | Radix `{2,3,5}` : $\sum N$ **[VÉRIFIÉ]** | $\sum N\log_2 N$ **[VÉRIFIÉ]** | Temps `C3` `C(i)` calcul+PCIe **[PROJETÉ]** |
|---|---:|---:|---:|
| 4 Takahashi indépendants (baseline) | `17,281G` (`0,00 %`) | `497,08G` (`0,00 %`) | `20,42 s` |
| Préfixes binaires seuls (`50B → 100B`) | `11,912G` (`-31,07 %`) | `345,03G` (`-30,59 %`) | `~14,8 s` |
| **DAG `1B→5B→10B→50B→100B` ($P_{\text{hi}}$-partagé)** | **`11,090G` (`-35,83 %`)** | **`322,62G` (`-35,10 %`)** | **`14,05 s` (`-31,2 %`)** |

*(Sous puissances de 2 `{2}`, le gain atteint **`-39,93 %`**. Avec vidage NVMe `13,97 Go` + `SHA-NI` + `PROOF`, le temps wall-to-wall complet de la liste vaut **`~16–18 s`** en page cache et **`~18–21 s`** en `O_DIRECT+fsync` **[PROJETÉ]**.)*

- **Généralisation aux listes arbitraires $n_1, \dots, n_m$** : déduplication/tri → trie de préfixes binaires → raccourcis additifs ($\Delta \le 64$), **Tripling $3k$** (`-20,8 %`, $\widehat{P_F}$ 100 % partagé **[VÉRIFIÉ]**) et **Quintupling $P_{\text{hi}}$** → sélection par plus court chemin → routage hétérogène (`<= 200M` sur CPU 24T, *work-stealing* des branches secondaires indépendantes, colonne vertébrale lourde sur GPU) et gestion RAM par compteur de références (*liveness*, 1 seul jalon vivant sur une chaîne linéaire).

### 4.5 `C5` — Moteur parallèle de listes contiguës (`L1-Tiled Limb-Stripe` + `Matrix Leapfrog` / `BlockAdd`)

Développé et micro-benchmarké réellement sur cet hôte ([Dossier 03](dossiers/03-listes-contigues-et-streaming.md)) :

1. **Mode 1 — Sous-plages exactes `[A..B]` (`L1-Tiled Limb-Stripe Addition`)** :
   - **Principe** : bloquer temporellement $K = 256$ termes consécutifs par tranches de `S = 1 024` limbes (`16 Kio`/paire, résident L1d sur P-cores `48 Kio` et E-cores `32 Kio`) avec un vecteur `uint8_t carries[256]`, réduisant le trafic DDR5 d'un facteur $\frac{3K}{4} = \mathbf{192\times}$ (et `384×` à `K = 512`).
   - **Mesures réelles à `1B` (`10,85M` limbes = `86,78 Mo`, validation bit-à-bit `PASS`) [MESURÉ]** :
     - 1 thread : `77,3 termes/s` (naïf `u128` `takahashi.cu`, `20,1 Go/s`) → **`303,1 termes/s`** (`78,9 Go/s` effectifs, `0,41 Go/s` DDR5, **`3,92×`**) ;
     - 24 threads : `288,0 termes/s` (naïf `u128` 24T, `75,0 Go/s` DDR5 saturée) → **`4 023,7 termes/s`** (`K = 256`, `5,46 Go/s` DDR5) à **`4 036,4 termes/s`** (`K = 512`, **`1 050,8 Go/s` effectifs**, `2,74 Go/s` DDR5, **`14,0×`** vs naïf 24T, **`52,2×`** vs naïf 1T).
   - **Amorçage & E/S ordonnées** : partitionnement en 24 tuiles rentable dès $W > W_{\min} \approx 1\,350$ termes à `1B` (avec amorçage GPU ou produit matriciel $Q^{\Delta_{\text{tile}}}$) ; anneau ordonné à `2P` slots ; en `-format sci`, l'E/S (`< 0,2 Mo/s`) est nulle, tandis qu'en `-format bin` (`"FIBC"` v1 incompressible), le NVMe (`1,68–2,14 Go/s`) borne le débit à `~19,4–24,7 termes/s` à `1B` (2 producteurs double-tamponnés suffisent).
2. **Mode 2 — Checkpoints stridés `0, Δ, 2Δ, ..., N`** : identité vérifiée à **3 produits asymétriques** $Q^\Delta$ pré-transformés ($M_1 = F(\Delta)(F(n)+F(n+1))$, $M_2 = F(\Delta-2)F(n)$, $M_3 = F(\Delta-1)F(n+1)$) ; aiguillage analytique selon $L_\Delta^* = 0{,}5 L_N^{0,8}$ : `1..12` en `L1-Tiled`, `13..92` en $Q^\Delta$ scalaire 1-limbe tuilé L1d, `93..Δ*_2` (`19,6M` à `1B`, `123,6M` à `10B`, `779,7M` à `100B`) en $Q^\Delta$ NTT *overlap-add*, et `>= Δ*_2` en Fast Doubling parallèle / `Milestone DAG`.
3. **Mode 3 — Parcours intégral `0..100B` en $O(1)$ (`mod-stream` & `sci-stream`)** :
   - **Validation croisée bit-à-bit CPU 24T AVX2 $\equiv$ GPU RTX 5080 jusqu'à `100B` (`PASS`) [MESURÉ]** sur les digests XOR de `mod 2^64`, `mod 10^9+7`, `mod 2^61-1` et `sci-stream` (`u128` et `u192`).
   - **Arbitrage GPU clair [MESURÉ]** :
     - Calcul pur / réduction / digest (`-format none`) : **`BlockAdd`** domine (`36,43 ms` `mod 2^64` à **`2 744,8 Gterms/s`**, `45,36 ms` `mod 10^9+7`, `97,89 ms` `mod 2^61-1`, `101,55 ms` CRT `2×32`, `333,54 ms` `sci u128`, **`479,73 ms`** `sci u192` sur `0..100B`) ;
     - Matérialisation en VRAM / DMA (`1B × u64 = 8,00 Go`) : **`Warp-Coalesced Matrix Leapfrog Q^32`** atteint **`828,3 Go/s`** GDDR7 (`103,54 Gterms/s`, `0` octet smem, **`8,26×`** vs `BlockAdd` non coalescé à `100,2 Go/s`), et **`BlockAdd + transposition smem 32×33`** égale cette saturation (`822,2 Go/s`) pour `sci-stream`.
   - **Repli CPU 24T AVX2 [MESURÉ/PROJETÉ]** : `mod 2^64` en **`310,34 ms`** (`322,2 Gterms/s`), `mod 10^9+7` en **`314,66 ms`** (`317,8 Gterms/s`), `sci u192` à **`6,59 Gterms/s`** (`~15,2 s` à `100B` **[PROJETÉ]**).
   - **Exactitude certifiée 0 dérive d'arrondi (`precision <= 34` sur `100B`) [VÉRIFIÉ/MESURÉ]** : la récurrence normalisée a un gain de dérive exact $c = \varphi/\sqrt{5} \approx 0{,}7236$, et l'ancrage flottant `BigFloat<4>` (256 bits) conserve **`229,0` bits exacts** à `100B` (`>= 225` bits certifiés). Pour `precision <= 18`, `u128` (`L_anchor = 2^{20}`) suffit (`>= 48` bits de garde) ; pour **`19 <= precision <= 34` (`112,95` bits)**, l'analyse TMD impose **`u192`** (`32` octets alignés) avec **`L_anchor = 2^{18}`** (troncature) ou **`2^{20}`** (RNE) conservant **`>= 59,5` bits de garde** + test d'intervalle + départage ponctuel `BigFloat<8>` (512 bits), donnant une **garantie mathématique déterministe de 0 dérive** (probabilité de déclenchement `2,5 × 10^{-7}` sur `100B` termes).
   - **Mur d'export NVMe à `100B` [PROJETÉ]** : exporter `0..100B` sur disque exige `800 Go` (`mod u64`, `374–476 s`), `618 Go` (`sci-ASCII P=7` + `zstd -1 -T0`, `859 s`) ou `812,5 Go` (`sci-bin` compact : delta d'exposant **décimal** 1 bit + mantisse décimale déjà arrondie, zéro collision TMD, `380–484 s` à `1,68–2,14 Go/s`), ce qui **dépasse les `553,6 Go` (`515,6 Gio`) libres sur `C:`**. À `100B`, le mode par défaut doit donc être la **réduction / hachage / filtrage in-GPU** (`-format none` / digest), l'export complet vers disque ou pipe `stdout` exigeant un opt-in explicite avec contrôle d'espace libre.

---

## 5. Matrice comparative multicritère et estimations de performance ancrées

### 5.1 Comparaison globale des existants et des 5 solutions candidates (`0 CU`)

*(Sauf mention **[MESURÉ]**, les durées `50B`/`100B` exactes des solutions `C1`–`C4` sont **[PROJETÉ]** sur les ancrages mesurés de l'hôte.)*

| Solution / moteur | Périmètre | `1B` | `10B` | `50B` | `100B` | Pic RAM hôte (`100B`) | Pic VRAM (`100B`) | Volume E/S (`100B`) | Portabilité | Complexité | Coût |
|---|---|---:|---:|---:|---:|---:|---:|---:|---|---|---:|
| **`FibCPU`** *(existant)* | Exact + liste 1T | `0,79 s` **[M]** | `8,80 s` **[M]** | `exit 4` **[M]** | `exit 4` **[M]** | `146,7 Gio` (est.) | `0` | `8,68 Go` | Win/Lin/Mac | Faible | `0 CU` |
| **`FibGPU cpu-flint`** *(existant)* | Exact + liste 1T | `0,76 s` wall **[M]** | `6,70 s` **[M]** | `exit 4` WSL **[M]** | `exit 4` hôte **[M]** | `74,3–84,9 Gio` | `0` | `8,68 Go` | Linux/WSL2 | Moyenne | `0 CU` |
| **`FibGPU cuda-ntt`** *(existant)* | Exact `<= 37,1B` | `0,24 s` **[M]** | `0,96 s` **[M]** | `exit 4` **[M]** | `exit 4` **[M]** | `0,14 Gio` (`10B`) | `36,2 Gio` (`>15,9`) | `8,68 Go` | CUDA Linux/WSL2 | Haute | `0 CU` |
| **`C1` (`FibCPU++` Go pur)** | Exact sans GPU | `~0,8 s` **[P]** | `~8,8 s` **[P]** | `~47–75 s` **[P]** | `~97–155 s` **[P]** | `~29–32 Gio` *(ou mmap)* | `0` | `8,68 Go` *(+150 Go mmap)* | Win/Lin/Mac | Moyenne | `0 CU` |
| **`C2` (CPU natif Rust/C17)** | Exact sans GPU | `~0,6 s` **[P]** | `~7,4 s` **[P]** | `~40,1 s` **[P]** | `~82,5 s` **[P]** | `28,8–31 Gio` | `0` | `8,68 Go` | Win/Linux x86-64 | Moyenne-haute | `0 CU` |
| **`C3` (Hybride CPU+GPU 3×64b)** | Exact isolé `1B..250B+` | `~0,08 s`\* **[P]** | `~0,95 s` **[P]** | `~5,6 s` **[P]** | **`~13,8 s`** `C(i)` / `~14,3 s` `C(ii-b)` / `~19,0 s` `C(iii)`\*\* **[P]** | **`28,8 Gio`** | **`10,4 Gio`** (`C(i)`) / `12,0` (`C(ii-b)`) / `2,2` (`C(iii)`) | `8,68 Go` | CUDA 13 + x86-64 | Haute | `0 CU` |
| **`C4` (`Milestone DAG`)** | Multi-jalons (`+C3`) | *(chaîne)* | *(chaîne)* | *(chaîne)* | **`14,05 s`** calcul+PCIe sur `{1B,10B,50B,100B}` (`-31,2 %`) **[P]** | **`28,8 Gio`** *(liveness)* | **`10,4 Gio`** | **`13,97 Go`** (4 trames) | Go pur (`0-dep`) | Moyenne | `0 CU` |
| **`C5` (Listes `[A..B]` & `0..N`)** | Plages exactes & `0..N` $O(1)$ | `[A..B]` `4 024 t/s` · `mod` `0,41 ms` · `sci u192` `5,53 ms` **[M]** | `mod` `3,51 ms` · `sci u192` `48,1 ms` **[M]** | `mod` `18,1 ms` · `sci u192` `267 ms` **[M]** | `mod` **`36,4 ms`** · `sci u192` **`479,7 ms`** GPU / `310 ms` CPU `mod` **[M]** | `<= 35 Gio` (`[A..B]`) / **`< 64 Mio`** (`0..N` $O(1)$) | **`< 64 Mio`** (`0..N` digest) | `0 o` (`none`) / `618–800 Go` (opt-in) | CUDA + CPU 24T | Moyenne-haute | `0 CU` |
| **Cible `C3 + C4 + C5`** | **Couverture intégrale** | **`0,08 s` exact [P] / `0,41 ms` stream [M]** | **`0,95 s` DAG [P] / `3,51 ms` stream [M]** | **`5,83 s` DAG (`+4,88 s`) [P] / `18,1 ms` stream [M]** | **`14,05 s` DAG (`~16–21 s` wall) [P] / `36–480 ms` stream [M]** | **`<= 28,8 Gio`** *(WSL `52GB`)* | **`<= 10,4–12,0 Gio`** *(`< 13,51`)* | `13,97 Go` (P1) / opt-in (P2b) | Go 0-dep + CUDA/CPU | Haute mais modulaire | **`0 CU`** |

*\*Note : `0,08 s` représente le temps pur GPU+PCIe extrapolé à `88,94 G-papillons/s` ; en mur incluant lancement de contexte CUDA, compter `~0,25–0,45 s` (comparable aux `477 ms` **[MESURÉ]** de `FibGPU cuda-ntt`).*
*\*\*Pour `C(iii)` Bailey, `~19,0 s` correspond à l'usage hybride `0→50B` en VRAM (`~5,6 s`) suivi de `50B→100B` hors-VRAM (`13,35 s`).*

### 5.2 Tableau d'ancrage détaillé de la combinaison recommandée `C3 + C4 + C5`

| Scénario d'usage | `1B` | `10B` | `50B` | `100B` | Régime épistémique |
|---|---:|---:|---:|---:|---|
| **Jalons exacts DAG `{1B, 10B, 50B, 100B}`** (incrément `C3+C4` `C(i)`, calcul+PCIe) | `0,08 s` (`0→1B`) | `+0,87 s` (`1B→5B→10B`) | `+4,88 s` (`10B→50B`) | `+8,22 s` (`50B→100B`) = **`14,05 s`** | **[PROJETÉ]** (ancré `10B=962,8 ms` + PCIe `28,65 Go/s`) |
| **Wall-to-wall DAG `13,97 Go` `"FIBC"` v1 + `SHA-NI` + `PROOF < 2 Ko`** | — | — | — | **`~16–18 s`** (cache) / **`~18–21 s`** (`O_DIRECT+fsync`) | **[PROJETÉ]** (NVMe `1,68–6,06 Go/s` mesuré) |
| **Sous-plage exacte `[A..B]` (`L1-Tiled` 24T, `-format none/sci`)** | **`4 024 t/s`** **[MESURÉ]** | `~240–280 t/s` (12T) / `~402 t/s` (24T) **[PROJETÉ]** | `~13–20 t/s` (4T) **[PROJETÉ]** | `~5–7 t/s` (2T) **[PROJETÉ]** | `1B` **[MESURÉ]** (`PASS`), `10B..100B` **[PROJETÉ]** |
| **Parcours `0..N` `mod 2^64` GPU `BlockAdd` (`-format none`/XOR)** | **`0,41 ms`** | **`3,51 ms`** | **`18,13 ms`** | **`36,43 ms`** (`2 744,8 G/s`) | **[MESURÉ]** (concordance XOR CPU $\equiv$ GPU `PASS`) |
| **Parcours `0..N` `sci u192` + `BF256` GPU (`precision <= 34`, 0 dérive)** | **`5,53 ms`** | **`48,08 ms`** | **`267,18 ms`** | **`479,73 ms`** (`208,5 G/s`) | **[MESURÉ]** (`u128` : `333,54 ms` à `100B`) |
| **Parcours `0..N` `mod 2^64` / `sci u192` CPU 24T AVX2 (`-format none`)** | **`9,96 ms`** / **`160,8 ms`** | **`35,03 ms`** / **`1,52 s`** | `~155 ms` / `~7,59 s` **[P]** | **`310,34 ms`** / `~15,2 s` **[P]** | `1B`, `10B`, `100B mod` **[MESURÉ]** ; autres **[PROJETÉ]** |
| **Export NVMe `0..N` `mod u64` (`8 o/t`) / `sci P=7 + zstd` (`6,18 o/t`)** | `8,0 Go` (`3,7 s`) / `6,2 Go` (`8,6 s`) | `80 Go` (`37 s`) / `62 Go` (`86 s`) | `400 Go` (`187 s`) / `309 Go` (`429 s`) | `800 Go` (`374 s`†) / `618 Go` (`859 s`†) | **[PROJETÉ]** (`2,14 Go/s` NVMe, `116,5 Mt/s` `zstd` ; †`> 553,6 Go` / `515,6 Gio` `C:`) |

---

## 6. Architecture cible recommandée pour `FibCPUGPU/` (`C3 + C4 + C5`)

### 6.1 Topologie logicielle et répartition des langages

```mermaid
flowchart TD
    CLI["Orchestrateur CLI Go 1.26+ (0-dep stdlib)\nfibcpugpu calc | list | range | stride | stream | verify"]
    CLI --> GUARD["Garde-fous pré-vol (exit 4)\nMur Θ(N²) + VRAM 13,51 Gio + RAM + NVMe C: + 0 CU"]
    GUARD --> PLAN["Planificateur C4 (Milestone DAG)\nTrie binaire + Doubling + Tripling + Quintupling P_hi + liveness"]
    PLAN -->|"JSONL v2 + shm/pipe pinné"| WGPU["Worker natif fibcpugpu-cuda (C++20 + CUDA 13.0 sm_120)\nC3 : NTT 3×64b C(i)/C(ii-b)/C(iii) + Garner 192b BMI2/ADX\nC5 Mode 3 GPU : BlockAdd + Warp-Coalesced Leapfrog Q^32 + BF256"]
    PLAN -->|"JSONL v2 (CPU <= 200M, branches DAG, secours)"| WCPU["Worker natif fibcpugpu-cpu (Rust 1.99 ou C17 AVX2/BMI2)\nC2 : NTT 4-step 3×64b DDR5\nC5 Mode 1/2/3 CPU : L1-Tiled S=1024 K=256 + Q^Δ + AVX2 stream"]
    WGPU --> VER["Oracle Go commit-then-challenge (< 2 Ko)\n8 premiers [2^62, 2^63) hors ForbiddenPrimes + SHA-256 + sci O(1)"]
    WCPU --> VER
    VER --> OUT["Sorties canoniques\nFIBC v1 | sci O(1) | sci-bin | mod-stream | digest JSON"]
```

| Composant `FibCPUGPU/` | Langage retenu | Justification technique (coût de frontière maîtrisé) |
|---|---|---|
| **Orchestrateur CLI, `Milestone DAG`, garde-fous, protocole `"FIBC"` v1, oracle `< 2 Ko`** | **Go `1.26+` stdlib (`0` dép.)** *(hôte vérifié : `1.27.4` Win / `1.27.0` WSL2)* | Alignement intégral avec `FibCPU`, `FibGPU`, `tests/` et `cockpit/` ; binaire statique instantané Win + Linux ; `ZeroThirdPartyDeps` mécanique. |
| **Worker GPU hybride `fibcpugpu-cuda` (`C3` + `C5` Mode 3 GPU)** | **C++20 / CUDA `13.0` (`sm_120`)** *(incluant l'étage CPU Garner 192b / Takahashi BMI2-ADX dans le même binaire)* | Seule chaîne native Blackwell `sm_120` + PTX `mul.hi.u64`/`add.cc`. Intégrer l'étage hôte Garner/Takahashi directement en C++20/AVX2-BMI2 dans `fibcpugpu-cuda` **supprime une 3e frontière FFI** (Rust↔CUDA) sur l'anneau pinné `256 Mio`. |
| **Worker CPU pur `fibcpugpu-cpu` (`C2` secours + `C5` Mode 1 `L1-Tiled` / Mode 2 / Mode 3 AVX2)** | **Rust `1.99.1` (`rayon`, `std::arch::x86_64`) ou C17 + OpenMP** | Zéro GC, contrôle strict du layout `<= 28,8 Gio`, tuilage L1d `S = 1 024`, work-stealing 8P+16E. Rust offre la sûreté mémoire sur les tranches parallèles ; C17 offre une compilation directe avec `gcc 13.3.0` et partage d'en-têtes avec `fibcpugpu-cuda` (arbitrage figé en `J0`). |
| **FLINT `3.6.0` / Mojo `1.1.0`** | **Hors chemin critique** | FLINT reste oracle croisé `<= 50B` via `FibGPU` existant ; Mojo (`1.1.0` WSL) n'apporte ni PTX Blackwell ni gain sur BMI2/ADX et n'est pas retenu. |

### 6.2 Prérequis hôte WSL2 / Windows et contrat CLI unifié

- **Prérequis mémoire hôte (`J0`)** : sous WSL2, créer `%USERPROFILE%\.wslconfig` avec `[wsl2] memory=52GB` et `swap=8GB` (libère `~52 Gio` en WSL2 face au pic de `28,8 Gio`, en préservant `~11 Gio` pour Windows). Alternative sans WSL2 : orchestrateur et tampons RAM en Windows natif (`63,38 Gio`) + worker CUDA compilé Windows (`nvcc` MSVC). **Interdiction stricte** d'écrire des trames ou scratchs sur `G:` (montage virtuel Google Drive FAT32).
- **Contrat CLI `fibcpugpu` (strictement `0 CU`, zéro base 10)** :
  - `fibcpugpu calc -n 100B [--format bin|sci|none] [--precision 1..34] [--engine auto|cuda-3p64|cuda-bailey|cpu-3p64] [-o out.fibc]`
  - `fibcpugpu list --indices 1B,10B,50B,100B [--dag] [--format bin|sci|none] [-o dir_or_file]`
  - `fibcpugpu range --from A --to B [--format bin|sci|none] [--tile-k 256] [--allow-disk-gb N]`
  - `fibcpugpu stride --to N --step Δ [--format bin|sci|none]`
  - `fibcpugpu stream --to 100B --mode mod|sci [--mod 2^64|1e9+7|2^61-1|crt2x32] [--precision 1..34] [--format none|digest|sci-bin|sci|mod] [--zstd] [--allow-disk-gb N]`
  - `fibcpugpu verify <file.fibc>` (vérification streaming `O(1)` RAM : en-tête `"FIBC"` v1, `SHA-256`, `sci` `O(1)`, 8 premiers indépendants).
- **Garde-fous et codes de sortie harmonisés** (`0` ok, `2` usage / drapeau Colab inexistant, `3` échec preuve/format, `4` garde RAM/VRAM/disque/$\Theta(N^2)$, `5` timeout/signal) :
  - Garde $\Theta(N^2)$ : tout `range`/`stride`/`stream` écrivant sur disque vérifie `volume_estime <= min(--allow-disk-gb, 0.85 * disk_free)` avant toute allocation ;
  - `--zstd` activé uniquement sur `sci-ASCII` (`3,40×`), refusé avec avertissement sur `bin`/`mod`/`sci-bin` (`1,0000×`) sauf `--force-zstd` ;
  - `ForbiddenPrimes` : ajouter explicitement $p_1, p_2, p_3$ aux 36 premiers interdits de l'oracle `CHALLENGE` par défense en profondeur (même s'ils sont déjà $> 2^{63}$).

### 6.3 Intégration future dans `tests/` et `cockpit/`

- **Suite consolidée [`tests/`](../tests/README.md)** : déclarer `fibcpugpu` comme nouvelle cible boîte noire dans `./runner` (0 dépendance tierce, `0 CU` strict) validant (1) la parité SHA-256 `"FIBC"` v1 bit-à-bit contre `FibCPU`/`FibGPU` sur `1M..10B` (`standard`, `high`, `extreme`), (2) un nouveau palier opt-in `--tier ultra` (`50B` et `100B` vérifiés par preuve `< 2 Ko` + `fibcpugpu verify`), et (3) les tests négatifs de garde $\Theta(N^2)$ (`exit 4`) et de parité XOR `0..1B` CPU $\equiv$ GPU.
- **Web Cockpit [`cockpit/`](../cockpit/README.md)** : exposer `FibCPUGPU` comme 4e moteur local derrière la boucle `127.0.0.1` authentifiée par `X-Cockpit-Token` (`SEC-CU-01` `0 CU` par défaut, `os.Root` strict, zéro accès `G:`), en affichant le plan `Milestone DAG` et la télémétrie des 3 étages dans les vues existantes sans enfreindre [`AGENTS.md`](../AGENTS.md) (**Black Dark Blueprint** WCAG AA/AAA, `@layer` CSS, zéro style inline JSX, zéro CDN hors ligne).

---

## 7. Feuille de route d'implémentation (`J0` à `J4`), risques et portes de qualité

### 7.1 Jalons d'implémentation

| Jalon | Contenu livrable | Critère d'acceptation vérifiable (preuve réelle) |
|---|---|---|
| **`J0` — Socle & prérequis hôte** | Config `.wslconfig` (`memory=52GB`), squelette Go `1.26+` `0-dep` (`FibCPUGPU/cmd`, `internal/{fibc,dag,oracle,guard}`), liste blanche d'imports `arch_test.go`, garde $\Theta(N^2)$ et espace disque `C:`, décision finale Rust vs C17 pour `fibcpugpu-cpu`. | `go test -race ./...`, `go vet`, couverture Go `>= 90 %`, `0` dép. tierce, `exit 4` prouvé sur `range 0..1B -format bin` sans opt-in, `FreeRAM WSL2 >= 50 Gio`. |
| **`J1` — Moteur `C5` (Listes `[A..B]` & `0..100B` $O(1)$)** | `L1-Tiled Limb-Stripe` (`S = 1 024, K = 256`, anneau ordonné `2P`), `BlockAdd` + `Warp-Coalesced Matrix Leapfrog Q^32` CUDA, `sci-stream` (`u128` `P<=18`, `u192` + `BigFloat<4>` + garde d'intervalle + `BigFloat<8>` `P<=34`), repli CPU 24T AVX2. | Parité bit-à-bit `fibcpugpu range 1M..1M+2000` vs `FibCPU`, `>= 3 500 t/s` à `1B` (`L1-Tiled` 24T), concordance XOR CPU $\equiv$ GPU sur `0..100B` en `< 50 ms` (`mod 2^64`) et `< 600 ms` (`sci u192`), `0` écart `sci P=34` sur `100k` cas aléatoires et cas limites TMD. |
| **`J2` — Moteur `C3` (Exact `1B..100B` local)** | Noyaux CUDA 13.0 3×64b ($p_1, p_2, p_3$, radices `{2,3,5}`), modes `C(i)` ($5\cdot 2^{28}$, `10,4 Gio`) et `C(ii-b)` (Karatsuba $5\cdot 2^{27}$, `12,0 Gio`), pipeline asynchrone 3 étages + Garner 192b BMI2/ADX *in-place* + fusion Takahashi + `SHA-NI`, plus repli CPU `C2` (`<= 31 Gio`). | Parité SHA-256 `"FIBC"` v1 bit-à-bit contre `FibCPU`/`FibGPU` sur `1M..10B` ; exécution réussie de **`F(50B)`** et **`F(100B)`** en local (`0 CU`), pic VRAM `< 13,51 Gio`, pic RAM `< 32 Gio`, preuve `PROOF < 2 Ko` (`8` premiers + Cassini + Doubling) `PASS`. |
| **`J3` — Ordonnanceur `C4`, Mode 2 et `C(iii)` Bailey** | `Milestone DAG` complet (Doubling, Tripling $3k$, Quintupling $P_{\text{hi}}$-partagé, trie binaire, *liveness*, work-stealing `<= 200M`), Mode 2 checkpoints stridés $Q^\Delta$, repli `C(iii)` Bailey 4-step hors-VRAM (`<= 2,2 Gio` VRAM). | Exécution complète `-list 1B,10B,50B,100B` (`13 971 618 624 o`, `4/4` preuves `< 2 Ko` `PASS`) avec gain mur mesuré `>= 25 %` vs 4 calculs indépendants ; validation `C(iii)` sur `50B`/`100B` sous budget VRAM forcé `<= 2,5 Gio`. |
| **`J4` — Intégration monorepo `tests/` + `cockpit/`** | Branchement cible `fibcpugpu` dans `tests/` (`standard`, `high`, `extreme`, `--tier ultra` opt-in), exposition dans `cockpit/` (conforme `AGENTS.md`), campagne `benchstat` ABBA et audit sécurité/qualité. | Suite consolidée `tests/` verte (`0 CU`), tests Vitest + Playwright `cockpit/` verts, `0` suppression de lint (`nolint`, `@ts-ignore`), `0` fuite mémoire/VRAM. |

### 7.2 Risques techniques et mitigations

| Risque identifié | Impact | Probabilité | Mitigation déterministe |
|---|---|---|---|
| **OOM WSL2 (`31 Gio` par défaut sans `.wslconfig`)** | Échec `50B`/`100B` (`28,8 Gio` pic) | Élevée sans `J0` | Vérification pré-vol `MemAvailable >= 34 Gio` (`exit 4` explicite recommandant `.wslconfig memory=52GB`), et repli `C(iii)` / Windows natif `63,4 Gio`. |
| **Sous-estimation PCIe (`asyncEngineCount = 1`)** | Dérive de latence sur bus dégradé ou PCIe Gen 4 | Moyenne | Micro-sonde PCIe au démarrage ou profil matériel basculant automatiquement de `C(i)` vers `C(ii-b)` double-tamponné sous `23,6 Go/s`. |
| **Saturation NVMe `C:` (`553,6 Go` / `515,6 Gio` libres) ou écriture sur `G:`** | Échec disque ou effondrement I/O (Google Drive FAT32) | Moyenne | Garde-fou pré-vol `0,85 × free`, mode `-format none`/digest par défaut pour `0..100B`, rejet explicite des systèmes de fichiers réseau/FAT32 (`G:`). |
| **Dérive d'arrondi TMD en `sci-stream` (`precision = 34`)** | Écart de 1 ULP sur 1 terme parmi `100B` | Faible avec `u192` | Promotion automatique `u192` + `BigFloat<4>` dès `P > 18`, borne d'intervalle systématique et départage exact `BigFloat<8>` (512 bits). |
| **Erreur de prédiction `bitlen` en streaming `SHA-256` (`100B`)** | En-tête `"FIBC"` v1 invalide | Quasi nulle (`0,900766`) | Recalcul/contrôle exact du limbe de tête avant `COMMIT` ; en cas d'écart, invalidation du fichier temporaire et `exit 3` (zéro artefact corrompu). |
| **Contagion du monorepo ou régression `0 CU`** | Rupture des invariants existants | Faible | Isolation stricte dans `FibCPUGPU/`, tests `MonorepoIsolation`, `ZeroThirdPartyDeps` et `ErrColabForbidden` calqués sur `FibGPU/` et `tests/`. |

### 7.3 Portes de qualité mécaniques (non négociables)

1. **Exactitude non tautologique** : parité SHA-256 `"FIBC"` v1 bit-à-bit avec `FibCPU` et `FibGPU` sur `1M..10B` ; à `50B` et `100B`, preuve *commit-then-challenge* `< 2 Ko` (`8` premiers aléatoires dans $[2^{62}, 2^{63})$ hors `ForbiddenPrimes`, identité de Cassini + auto-vérification Doubling/Quintupling) ; en Mode 3 `0..100B`, concordance bit-à-bit des digests XOR entre CPU AVX2 et GPU CUDA.
2. **Hygiène d'ingénierie** : `0` dépendance Go tierce dans l'orchestrateur, couverture Go `>= 90 %`, `go vet` / `golangci-lint` / `clippy` / `-Wall -Wextra -Werror` à zéro avertissement, **zéro** commentaire-alibi ni suppression de lint (`nolint`, `nosec`, `@ts-ignore`, `eslint-disable`), **zéro** conversion base 10 résiduelle.
3. **Invariant `0 CU` absolu** : aucun chemin de code vers Google Colab dans `FibCPUGPU/` ; toute la validation `1B..100B` s'exécute 100 % sur l'hôte local.
