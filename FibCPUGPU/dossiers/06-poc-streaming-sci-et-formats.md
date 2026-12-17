# Dossier 06 — Preuves de Concept `sci-stream` (`P = 1..34`), `stride` ($Q^\Delta$) et spécification normative des formats & digests (`GM-STREAM-01`..`10`)

> **Projet `FibCPUGPU`** · Dossier PoC & `/grill-me` 06 (`algo-stream`) · Cible locale `0 CU` (`Intel Core Ultra 9 275HX` 24 cœurs 8P+16E, `63,4 Gio` DDR5, `NVIDIA GeForce RTX 5080 Laptop GPU` `60 SMs` / `16 303 Mio` GDDR7 `sm_120`, WSL2 Ubuntu 24.04, GCC `13.3.0`, CUDA `13.0`, `zstd 1.5.6`).
> **Convention épistémique** : **`[MESURÉ PoC]`** = exécuté et chronométré dans PoC-5/PoC-6 sur cet hôte ; **`[MESURÉ]`** = repris de [`01-infrastructure-et-baselines.md`](01-infrastructure-et-baselines.md) ou [`03-listes-contigues-et-streaming.md`](03-listes-contigues-et-streaming.md) ; **`[VÉRIFIÉ]`** = prouvé bit-à-bit / caractère-pour-caractère par oracle indépendant ; **`[PROJETÉ]`** = extrapolation analytique ancrée.

---

## Résumé des décisions `/grill-me` tranchées (`GM-STREAM-01` à `GM-STREAM-10`)

Aucune option n'est laissée ouverte pour [`docs/adr/0001-architecture.md`](../docs/adr/0001-architecture.md) :

| ID | Décision normative tranchée | Preuve / justification |
|---|---|---|
| **`GM-STREAM-01`** | Contrat ASCII `sci` strict : `"0"` pour $n=0$, `<d>e+<exp>` pour $P=1$, `<d>.<P-1>e+<exp>` pour $2 \le P \le 34$, exposant `e+` sur `>= 2` chiffres zéro-padés, arrondi IEEE *half-to-even* (ex. `F(10)=55` → `6e+01` à `P=1`). | **`[VÉRIFIÉ]` PoC-5A/5B** : `0` divergence sur `200 004` chaînes vs `FibCPU/fibcalc.exe` (`0..50 000`) et `14 240` chaînes vs Binet 250 chiffres (`1M..100B`). |
| **`GM-STREAM-02`** | Moteur `sci-stream` décimal-prêt à virgule fixe mise à l'échelle par $10^{-(e_{10}-(P-1))}$ : préfixe exact `u256` pour $n \le 250$ ; chemin rapide **`Q64.64` (`u128`)** pour `P <= 18` ; chemin haute précision **`Q116.76` (`u192`)** pour `19 <= P <= 34` ; ancrage périodique **`BigFloat<4>` (256 bits)** + table `INV_POW10_2J` (40 entrées × 512 bits, bornant `sci-stream` en pré-vol à `N <= 5,26T`) tous les **`L_anchor = 65 536`** termes ; garde d'intervalle 2 instructions + repli ponctuel **`BigFloat<8>` (512 bits)**. | **`[MESURÉ PoC]` PoC-5D** : `55,68 Gterms/s` (`1,80 s` à `100B`, `P=7`) et `32,22 Gterms/s` (`3,10 s` à `100B`, `P=34`) sur RTX 5080 ; **`0` déclenchement `BF512` mesuré sur `100B`** (taux/terme $< 10^{-11}$ ; espérance théorique `0,045` en `Q64.64` et $4{,}44 \times 10^{-5}$ en `Q116.76`) ; `205/205` déclenchements forcés `PASS 100 %`. |
| **`GM-STREAM-03`** | Frontières normatives `stride` (`A..B --step Δ`) : `Δ == 0` → `exit 2` ; `Δ > B - A` → émet uniquement `F(A)` ; **Régime 1** `Δ ∈ [1, 12]` (`L1-Tiled`, `S=1024, K=256`) ; **Régime 2a** `Δ ∈ [13, 92]` (récurrence vectorielle $Q^\Delta$ `(M1, M2, M3)` 1-limbe fusionnée 1-passe) ; **Régime 2b** `Δ >= 93` et $L_\Delta < 0{,}5 L_B^{0{,}8}$ avec $M \ge 4P$ (récurrence `(M1, M2, M3)` multi-limbes NTT + `TransformCache REV-14` sur `{F(Δ-2), F(Δ-1), F(Δ)}`) ; **Régime 3** sinon (Fast Doubling parallèle / `Milestone DAG`). | **`[VÉRIFIÉ]` PoC-6A/6B** : `100 %` bit-à-bit sur `0..100 000` (`Δ ∈ {1, 7, 12, 13, 50, 92, 93, 250, 1000}` + `Δ ∈ {2000, 20000}` pour Régime 3 multi-points sur `24` cœurs + cas limites) ; fusion 1-passe `Q^Δ` mesurée à `1,514 ms/chk` sur `1M` limbes (`5,11×` devant `L1-Tiled` à `Δ=12`, `37,3×` à `Δ=92`). |
| **`GM-STREAM-04`** | Format multi-trames **`"FIBC"` v1** strictement identique au monorepo (`24` o en-tête LE + `8L` o limbes LE canoniques, `0` octet de payload pour $n=0$, zéro pied car concaténable). | Identique à [`FibCPU/internal/fibc/format.go`](../../FibCPU/internal/fibc/format.go) et [`FibGPU/engines/cuda/include/fibc.hpp`](../../FibGPU/engines/cuda/include/fibc.hpp). |
| **`GM-STREAM-05`** | Format binaire **`"FIBS"` v1** (`--format sci-bin`) : en-tête **32 octets LE** (`magic="FIBS"`, `version=1`, `precision`, `flags`, `start`, `end`, `mantissa_bytes`, `block_terms=64`, `start_exp10` `u48` **post-arrondi `e_out`**) + blocs de 64 termes (`delta_exp10_mask` `u64` **post-arrondi `e_out`** + mantisses décimales canoniques `q_k`, `8,125` ou `16,125 o/terme`) + pied **`SHA-256` 32 octets** + garde anti-wraparound `count` `u64`. | **`[VÉRIFIÉ]` PoC-6D** : `8 192 o` pour `1 000` termes `P=7`, `SHA-256 = PASS`, `decode = PASS`, zéro double arrondi TMD, vecteur rollover `n = 86 974 243 384` vérifié. |
| **`GM-STREAM-06`** | Format binaire **`"FIBM"` v1** (`--format mod`) : en-tête **32 octets LE** (`magic="FIBM"`, `version=1`, `word_bytes ∈ {4,8}` en bijection stricte avec `(modulus_id, modulus_value)`, `modulus_id ∈ {0..4}`, `start`, `end`, `modulus_value`) + résidus LE contigus canoniques (`r < M`) + pied **`SHA-256` 32 octets** + garde anti-wraparound `count` `u64`. | **`[VÉRIFIÉ]` PoC-6D** : `8 064 o` pour `1 000` termes `mod 2^64`, `SHA-256 = PASS`, `decode = PASS`. |
| **`GM-STREAM-07`** | **Digest parallèle canonique** (`--format digest`, amendé pour `range`/`stride`) : triplet commutatif/associatif et sensible à l'ordre **`{xor64, sum64, indexed_mix_xor64}`** via `splitmix64(k ^ splitmix64(val_k))` (`mod-stream`, `sci-stream`, et projection $O(L)$ exacte pour `range`/`stride`), exclusion mutuelle `--precision` ↔ `--modulus` sous `stream --format digest` (`exit 2`), schéma JSON `schema_version = 1` aligné sur [`04-poc-architecture-et-contrats.md`](04-poc-architecture-et-contrats.md). | **`[VÉRIFIÉ]` PoC-6C + GPU** : invariance 7-voies CPU `1..24T` ≡ GPU `BlockAdd`/`Leapfrog` (`0..100M`) ; permutation `swap(F(1000), F(1001))` détectée à **`37/64` bits** (`xor64`/`sum64` aveugles) ; `100B` en **`411,83 ms`** (`242,8 Gterms/s`) sur RTX 5080 ; vecteurs `range`/`stride` exacts vérifiés (`35/64` bits sur flip 1-bit limbe interne). |
| **`GM-STREAM-08`** | Garde pré-vol $\Theta(N^2)$ et espace disque **`C:`** (`exit 4`) : calcul exact du volume avant toute allocation (`<= 0,1 %` dès $B' \ge 1\,000$, borne majorante `+ 8M` en deçà), marge `>= max(10 %, 4 Gio)` sur `statvfs`/`GetDiskFreeSpaceEx`, rejet absolu de `G:` / `FAT32` dès `> 4 Gio` (et toujours pour `--spill-dir`), plafonnement `range --format bin` `> 10 Go` sauf `--force-large`. | Aligné sur `GM-SYS-06`/`GM-SYS-08` ([`04-poc-architecture-et-contrats.md`](04-poc-architecture-et-contrats.md)) et espace mesuré `C:` `553,6 Go` (`515,6 Gio`). |
| **`GM-STREAM-09`** | Écriture séquentielle `O_DIRECT` alignée **`4 Kio`** (tampons `4 Mio`, `Ordered Ring Buffer` de `2P` slots), troncature finale exacte par **`ftruncate(fd, exact_bytes)`** avant `fsync` + `os.Rename` atomique (`<dir>/.fibcpugpu-<pid>-<rand>.tmp`) ; découplage canal données/IPC via option interne worker `--ipc-out <tmp>` pour flux `stdout` ou `--zstd` (zéro `.tmp` non compressé). | Élimine le surcoût page-cache (`2,14 Go/s` vs `1,18 Go/s` **[MESURÉ]**), garantit la taille exacte au dernier octet pour `"FIBC"`/`"FIBS"`/`"FIBM"`, et reste 100 % compatible `wsl.exe -e`. |
| **`GM-STREAM-10`** | Compression `zstd -1 -T0` autorisée uniquement sur `--format sci` (ratio `2,68×–3,40×` **[MESURÉ]**) et `--format bin` (`"FIBC"` v1 pour parité `FibGPU --zstd`), **interdite (`exit 2`)** sur `--format none`, `--format digest`, `--format sci-bin` et `--format mod` (incompressibles `1,0000×`) ; `SIGPIPE` ignoré, `EPIPE` → nettoyage `.tmp`/`.spill`/`<tmp_ipc>` + **`exit 4`** ; `stderr` fermé (`2>&-`) toléré silencieusement. | Cohérent avec [`03-listes-contigues-et-streaming.md`](03-listes-contigues-et-streaming.md) §4.4 et [`04-poc-architecture-et-contrats.md`](04-poc-architecture-et-contrats.md) §4.2/§4.5. |

---

## 1. PoC-5 — Parité caractère-pour-caractère de `sci-stream` (`P = 1..34`) et débit réel

### 1.1 Architecture normative `sci-stream` décimal-prêt (`GM-STREAM-01`, `GM-STREAM-02`)

Dans [`03-listes-contigues-et-streaming.md`](03-listes-contigues-et-streaming.md) §4.1, le micro-benchmark binaire `(mantisse u128/u192, exp2 u64)` mesurait la vitesse limite de la récurrence binaire seule (`299,8` / `208,5 Gterms/s` GPU), sans conversion décimale par terme. Pour émettre directement du texte `sci` ou des blocs `"FIBS"` v1 sans invoquer `INV_POW10_2J_TABLE` (`40` multiplications) à chaque terme, **PoC-5** met en œuvre une **récurrence à virgule fixe déjà mise à l'échelle décimale** :

1. **Préfixe exact `0 <= n <= 250`** : calcul entier exact `uint256` ($\text{bitlen}(F(250)) = 173 \le 256$) + conversion décimale exacte *half-to-even*. Ce préfixe couvre $F(0) = 0 \to \texttt{"0"}$ et tous les demi-points décimaux exacts (p. ex. $F(10) = 55 \to \texttt{"6e+01"}$ à $P = 1$) en `< 5 µs`.
2. **Ancrage périodique `BigFloat<4>` (256 bits) tous les $L_{\text{anchor}} = 65\,536$ termes** : pour chaque segment `[seg_start .. seg_start + L_anchor - 1]`, chaque thread calcule $(F(\text{seg\_start}), F(\text{seg\_start}+1))$ en `BigFloat<4>` (`>= 225` bits exacts certifiés à `100B`, [`03-listes-contigues-et-streaming.md`](03-listes-contigues-et-streaming.md) §4.1), détermine $e_{10}(\text{seg\_start})$ et multiplie **une seule fois** la paire par $10^{-(e_{10} - (P-1))}$ via la table statique `INV_POW10_2J` (`40` entrées × `512` bits en `__constant__` GPU / `static constexpr` CPU, couvrant $e_{10} < 2^{40}$, soit une borne pré-vol explicite **$N \le 5{,}26 \times 10^{12}$ (`5,26T`)**, rejet `exit 4` au-delà).
3. **Boucle interne sans division matérielle ni table `pow10`** :
   - **Chemin rapide `P <= 18` → `Q64.64` (`u128`)** : $y_k = F(k)/10^{e_{10}-(P-1)} \in [10^{P-1}, 10^P) < 2^{60}$ tient dans les `64` bits entiers (y compris $y_k + y_{k-1} < 2 \cdot 10^{18} < 2^{61}$, zéro débordement) avec **`64` bits fractionnaires**.
   - **Chemin haute précision `19 <= P <= 34` → `Q116.76` (`u192`)** : $y_k + y_{k-1} < 2 \cdot 10^{34} < 2^{114}$ tient dans les `116` bits entiers avec **`76` bits fractionnaires**.
   - **Pas de récurrence** : `qc = qa + qb` (addition entière exacte, **0 erreur d'arrondi** sur les `79,1 %` de pas sans dépassement de puissance de 10). Uniquement lorsque $y_k \ge 10^P$ (`20,9 %` des pas), on divise `qa` et `qb` par `10` par multiplication magique réciproque (`0xcccccccccccccccdULL`, sans instruction `div`, erreur `<= 1` ULP $= 2^{-F}$) et on incrémente `e10 += 1`.
4. **Borne d'erreur déterministe et garde d'intervalle `O(1)`** :
   - Par le théorème de propagation convexe ($\frac{\varphi}{\sqrt{5}} \approx 0{,}7236$) pondéré par la fréquence de rollover ($\log_{10}\varphi \approx 0{,}2090$) et l'amplitude $10^P / 10^{P-1} = 10$, l'erreur absolue en unités du dernier chiffre décimal après $L$ pas vaut :
     $$E_{\max}(L) \le 10^P |\varepsilon_0| + 10 \cdot \log_{10}(\varphi) \cdot \frac{\varphi}{\sqrt{5}} \cdot L \cdot 2^{-F} \approx 1{,}512 \cdot L \cdot 2^{-F}$$
   - À $L_{\text{anchor}} = 65\,536 = 2^{16}$, $1{,}512 \cdot 2^{16} \approx 99\,090 < 2^{17}$ ULPs (et $10^{34} \cdot 2^{-224} < 2^{-111} \ll 2^{-76}$).
   - Le garde normatif adopte une marge de sécurité `>= 42×` :
     - **`Q64.64` (`P <= 18`)** : $E_{\text{BOUND}} = 2^{22}$ ULPs → **`42` bits de garde fractionnaires** ($2 \cdot 10^{11} \cdot 2^{-42} \approx 0{,}045$ déclenchement attendu sur `100B`).
     - **`Q116.76` (`19 <= P <= 34`)** : $E_{\text{BOUND}} = 2^{24}$ ULPs → **`52` bits de garde fractionnaires** ($2 \cdot 10^{11} \cdot 2^{-52} \approx 4{,}44 \times 10^{-5}$ déclenchement attendu sur `100B`).
   - Si $|\text{frac}(y_k) - 0{,}5| \le E_{\text{BOUND}}$, le noyau invoque **`tiebreak_bf512(k, P)`** (`BigFloat<8>`, `512` bits, `>= 480` bits exacts à `100B`), garantissant **0 dérive d'arrondi décimal déterministe** sur `0..100B` pour tout $P \in [1, 34]$.

### 1.2 Résultats vérifiés de PoC-5 (`0` divergence sur `214 244` chaînes)

#### Parité caractère-pour-caractère vs `FibCPU/fibcalc.exe` (`0..50 000`) **[VÉRIFIÉ]**

Référence capturée directement depuis `c:\Github\Fibonacci\FibCPU\fibcalc.exe -list 0..50000 -format sci -precision P -q` (drapeaux vérifiés dans `FibCPU/internal/config/`) :

| Précision $P$ | Chemin `sci-stream` | Plage comparée | Chaînes comparées | Divergences | Déclenchements `BF512` | Verdict |
|---:|---|---|---:|---:|---:|---|
| **`1`** | `Q64.64` (`u128`) | `0..50 000` | `50 001` | **`0`** | `0` | **`PASS 100 %`** |
| **`7`** | `Q64.64` (`u128`) | `0..50 000` | `50 001` | **`0`** | `0` | **`PASS 100 %`** |
| **`15`** | `Q64.64` (`u128`) | `0..50 000` | `50 001` | **`0`** | `0` | **`PASS 100 %`** |
| **`34`** | `Q116.76` (`u192`) | `0..50 000` | `50 001` | **`0`** | `0` | **`PASS 100 %`** |

#### Parité caractère-pour-caractère vs oracle Binet `Decimal` 250 chiffres (`1M..100B` + rollovers + TMD forcé) **[VÉRIFIÉ]**

Fenêtres de `500` termes consécutifs sur `{1M, 10M, 100M, 1B, 10B, 50B, 100B}` (`3 500` termes) + `60` termes extrêmes incluant :
- Rollover `P = 7` : $n = 86\,974\,243\,384$ (`9.99999975833911...e+18176541886` → **`1.000000e+18176541887`** à `P = 7` et `1e+18176541887` à `P = 1`, tout en restant `e+18176541886` à `P = 15, 34`) ;
- Rollover `P = 1` à `100B` : $n = 100\,000\,119\,047$ (`9.9999358496...e+20898788903` → `1e+20898788904` à `P = 1`) ;
- Quasi-demi-points `P = 7` / `P = 10` : $n = 100\,000\,012\,426$ (`3.37913950001122...`, écart $1{,}12 \times 10^{-5}$ du demi-point), $n = 87\,082\,381\,724$ (`3.1415926688...`) et $n = 86\,529\,681\,780$ (`2.7182818331...`).

| Précision $P$ | Termes `1M..100B` + extrêmes | Divergences (mode normal) | `BF512` normal | `BF512` forcés (test repli 512b) | Divergences (mode forcé) | Verdict |
|---:|---:|---:|---:|---:|---:|---|
| **`1`** | `3 560` | **`0`** | `0` | `60` | **`0`** | **`PASS 100 %`** |
| **`7`** | `3 560` | **`0`** | `0` | `60` | **`0`** | **`PASS 100 %`** |
| **`15`** | `3 560` | **`0`** | `0` | `60` | **`0`** | **`PASS 100 %`** |
| **`34`** | `3 560` | **`0`** | `0` | `25` | **`0`** | **`PASS 100 %`** |

#### Débit réel `sci-stream` décimal-prêt (avec `q_k` exact arrondi + `e10` + garde + `BF512` + digest 3-hash) **[MESURÉ PoC]**

| Cible & configuration | `1B` | `10B` | `50B` | `100B` | `BF512` sur `100B` |
|---|---:|---:|---:|---:|---:|
| **RTX 5080 `P = 7` (`Q64.64 u128`, `L <= 65 536`)** | `15,73 ms` (`63,55 G/s`) | `175,98 ms` (`56,83 G/s`) | `870,33 ms` (`57,45 G/s`) | **`1 796,09 ms` (`55,68 G/s`)** | **`0`** mesuré (taux/t $< 10^{-11}$ ; esp. `0,045`) |
| **RTX 5080 `P = 34` (`Q116.76 u192`, `L <= 65 536`)** | `24,88 ms` (`40,19 G/s`) | `308,54 ms` (`32,41 G/s`) | `1 564,02 ms` (`31,97 G/s`) | **`3 103,68 ms` (`32,22 G/s`)** | **`0`** mesuré (taux/t $< 10^{-11}$ ; esp. $4{,}44 \times 10^{-5}$) |
| **CPU 24T `P = 7` (`Q64.64 u128`, `L = 65 536`)** | `302,44 ms` (`3,31 G/s`) | `~3,02 s` **[PROJETÉ]** | `~15,1 s` **[PROJETÉ]** | `~30,2 s` **[PROJETÉ]** | `0` (sur `1B`) |
| **CPU 24T `P = 34` (`Q116.76 u192`, `L = 65 536`)** | `417,65 ms` (`2,39 G/s`) | `~4,18 s` **[PROJETÉ]** | `~20,9 s` **[PROJETÉ]** | `~41,8 s` **[PROJETÉ]** | `0` (sur `1B`) |

- **Parité croisée CPU 24T ≡ GPU (`TPB=128/L=16384`) ≡ GPU (`TPB=256/L=65536`)** sur `100M` termes à `1B` et `1B` termes à `251` : **`PASS 100 %`** (`P = 7` `mix = 50190513c57b2f3f` / `56ce4186969877db`, `P = 34` `mix = 6cafd36409d07196` / `d5b37fe44f04dc84`).
- **Lecture architecturale** : face au débit binaire pur de [`03-listes-contigues-et-streaming.md`](03-listes-contigues-et-streaming.md) (`299,8` / `208,5 G/s` sans mise à l'échelle décimale ni `splitmix64`), la production directe de la mantisse décimale arrondie `q_k + e10` + digest 3-hash coûte un facteur `~5,4×–6,5×` sur GPU, mais reste **`16,8×` (`P=7`) à `13,5×` (`P=34`) plus rapide que le CPU 24T**, boucle **`0..100B` en `1,80 s` (`P <= 18`) à `3,10 s` (`P = 34`)**, et surpasse encore de **`> 250×`** le plafond d'écriture NVMe (`2,14 Go/s` → `~0,26 Gterms/s` en `"FIBS"` v1 `P <= 18`).

---

## 2. PoC-6 — Validation exacte du mode `stride` ($Q^\Delta$) et seuils normatifs (`GM-STREAM-03`)

### 2.1 Formules d'initialisation, cas limites et 4 régimes exacts

Pour la commande `fibcpugpu stride A..B --step Δ` ($M = \lfloor (B - A)/\Delta \rfloor + 1$ points $k_m = A + m\Delta$) :
- **Validation pré-vol (`exit 2`)** : rejeter `A > B` ou `Δ == 0`.
- **Cas limites normatifs** :
  - `A == 0, B == 0` (quel que soit `Δ >= 1`) : émet 1 seul point `F(0) = 0` (`bitlen = 0`, `0` limbe) ;
  - `Δ > B - A` : $M = 1$, émet uniquement `F(A)` (amorcé par Fast Doubling si `A > 0`, ou `0` si `A == 0`) ;
  - `Δ == B - A` : $M = 2$, émet `{F(A), F(B)}`.
- **Initialisation de l'avancée $Q^\Delta$ à 3 produits asymétriques** (`Δ >= 2` ; norme Régimes 2a/2b, distincte de la référence matricielle `FibCPU` `isFibSymMatrix` `p1,p2,p3` sur `{F(Δ+1), F(Δ), F(Δ-1)}` de `GM-FIBCPU-02`) :
  - Précalculer **une seule fois** le triplet $(F(\Delta-2), F(\Delta-1), F(\Delta))$ : en `uint64_t` pour $\Delta \le 92$ où $F(92) = 7\,540\,113\,804\,746\,346\,429 < 2^{63}$ (évitant tout débordement intermédiaire 64 bits en noyau fusionné 1-passe, tandis que $F(93) = 12\,200\,160\,415\,121\,876\,738 > 2^{63}$ et $< 2^{64}$ n'invoque jamais $F(94)$) ; par Fast Doubling exact pour $\Delta \ge 93$ (spectres mis en cache dans `TransformCache REV-14`).
  - Initialiser la paire courante $(a, b) = (F(A), F(A+1))$ (avec $(0, 1)$ si $A = 0$, qui fonctionne identiquement sans cas spécial : $M_1 = F(\Delta)\cdot 1$, $M_2 = 0$, $M_3 = F(\Delta-1)\cdot 1 \implies (F(\Delta), F(\Delta+1))$).
  - À chaque saut :
    $$M_1 = F(\Delta)\cdot(a + b), \quad M_2 = F(\Delta - 2)\cdot a, \quad M_3 = F(\Delta - 1)\cdot b, \quad a' = M_1 - M_2, \quad b' = M_1 + M_3.$$

### 2.2 Parité bit-à-bit sur `0..100 000` et crossover empirique **[VÉRIFIÉ / MESURÉ PoC]**

| Test PoC-6A (`0..100 000`, `0..5 000` pour `Δ=1`) | Régime exécuté | Points vérifiés | Temps **[MESURÉ PoC]** | Parité bit-à-bit |
|---|---|---:|---:|---|
| `Δ = 1` (`0..5 000`) | Régime 1 (`L1-Tiled`) | `5 001` | `0,6 ms` | **`PASS 100 %`** |
| `Δ = 7` (`0..100 000`) | Régime 1 (`L1-Tiled`) | `14 286` | `54,0 ms` | **`PASS 100 %`** |
| `Δ = 12` (`0..100 000`) | Régime 1 (`L1-Tiled`) | `8 334` | `43,5 ms` | **`PASS 100 %`** |
| `Δ = 13` (`0..100 000`) | Régime 2a ($Q^\Delta$ 1-limbe) | `7 693` | `25,3 ms` | **`PASS 100 %`** |
| `Δ = 50` (`0..100 000`) | Régime 2a ($Q^\Delta$ 1-limbe) | `2 001` | `6,4 ms` | **`PASS 100 %`** |
| `Δ = 92` (`0..100 000`) | Régime 2a ($Q^\Delta$ 1-limbe) | `1 087` | `3,3 ms` | **`PASS 100 %`** |
| `Δ = 93` (`0..100 000`) | Régime 2b ($Q^\Delta$ multi-limbes) | `1 076` | `5,7 ms` | **`PASS 100 %`** |
| `Δ = 250` (`0..100 000`) | Régime 2b ($Q^\Delta$ multi-limbes) | `401` | `2,1 ms` | **`PASS 100 %`** |
| `Δ = 1 000` (`0..100 000`) | Régime 2b ($Q^\Delta$ multi-limbes) | `101` | **`0,8 ms`** | **`PASS 100 %`** |
| `Δ = 1 000` (`0..100 000`) | Régime 3 (Fast Doubling //) | `101` | `8,1 ms` | **`PASS 100 %`** |
| Cas limites (`N=0`, `Δ>N`, `Δ=N`, `1000..5000:37`, `Δ=0` rejeté) | Tous | `114` | `< 1 ms` | **`PASS 100 %`** |

**Mesure du crossover Régime 1 vs Régime 2a fusionné 1-passe (PoC-6B, `1 000 000` limbes = `8,00 Mo`, 1 thread)** **[MESURÉ PoC]** :
- En fusionnant le calcul de $a+b$, $M_1, M_2, M_3$, $M_1 - M_2$ et $M_1 + M_3$ dans **une unique passe** sur `(a[i], b[i])`, le CPU exécute les 3 produits `mulx` en parallèle dans ses pipelines hors ordre : **`1,514 ms/checkpoint`** pour tout $\Delta \in [2..92]$.
- Face à `L1-Tiled` mono-thread (`2,820 ms` à `Δ=4` = `1,86×`, `5,156 ms` à `Δ=8` = `3,41×`, `7,729 ms` à `Δ=12` = `5,11×`, `56,445 ms` à `Δ=92` = `37,29×`), le noyau fusionné domine dès `Δ = 4` en régime L3 (`8 Mo`/opérande).
- Toutefois, en régime **24 threads DDR5 hors L3** (`1B` = `86,78 Mo`/opérande), un saut $Q^\Delta$ 1-limbe non tuilé déplace `4 × 86,78 = 347,1 Mo` DDR5 (`4,59 ms/checkpoint` à `75,6 Go/s` **[PROJETÉ]**) contre `0,248 ms/pas` pour `L1-Tiled` (`K=256`, `4 024 pas/s` **[MESURÉ]**), décalant la bascule à `~18` pas (ramenée à `13` en moyenne sur `100M..10B`).

**Règle d'aiguillage normative définitive (`GM-STREAM-03`)** :
1. **`Δ ∈ [1, 12]`** → **Régime 1** : `L1-Tiled Limb-Stripe` (`S = 1 024`, `K = 256`), partitionné en $P$ tuiles si $M \cdot \Delta > W_{\min}(P)$.
2. **`Δ ∈ [13, 92]`** → **Régime 2a** : $Q^\Delta$ 1-limbe **fusionné 1-passe** (64 bits, zéro allocation intermédiaire, partitionné en $P$ sous-chaînes si $M \ge 4P$).
3. **`Δ >= 93` et $L_\Delta < 0{,}5 \cdot L_B^{0{,}8}$ et $M \ge 4P$** → **Régime 2b** : récurrence `(M1, M2, M3)` multi-limbes à 3 produits asymétriques (*overlap-add* NTT avec `TransformCache REV-14` `<= 512 Mio` sur $\widehat{F}(\Delta-2), \widehat{F}(\Delta-1), \widehat{F}(\Delta)$ ; `2` NTT avant + `3` inverses via $\widehat{a+b} = \widehat{a} + \widehat{b}$). *(Note : pour `4 <= M < 4P` à $L_\Delta \ll L_B$, la chaîne unique `Q^Δ` NTT peut être exercée en test unitaire ou à `P = 1`.)*
4. **Sinon (`Δ >= Δ*_2` ou $M < 4P$)** → **Régime 3** : Fast Doublings parallèles / `Milestone DAG` (`C4`). *(Sur `0..100K` à `24` cœurs où $4P = 96$ et $0{,}5 L_B^{0{,}8} = 134{,}06$, exercer le Régime 3 multi-points avec `Δ = 20 000` [$L_\Delta = 217, M = 6$] et/ou `Δ = 2 000` [$M = 51 < 96$].)*

---

## 3. Spécification octet par octet des formats binaires (`GM-STREAM-04`..`06`)

Tous les entiers multi-octets sont strictement **little-endian (LE)**. Aucun bourrage implicite de structure C (`__attribute__((packed))` interdit en lecture directe : sérialisation/désérialisation explicite octet par octet).

### 3.1 `"FIBC"` v1 — Multi-trames exactes (`calc` / `list` / `range` / `stride`, `GM-STREAM-04`)

Strictement identique au contrat monorepo ([`FibCPU/internal/fibc/format.go`](../../FibCPU/internal/fibc/format.go) et [`FibGPU/engines/cuda/include/fibc.hpp`](../../FibGPU/engines/cuda/include/fibc.hpp)). Un fichier ou flux multi-trames est la concaténation sans séparateur de $M$ trames indépendantes :

| Offset | Taille | Type | Champ | Invariant normatif |
|---:|---:|---|---|---|
| `0..3` | `4 o` | ASCII | `magic` | `"FIBC"` (`46 49 42 43`) |
| `4..7` | `4 o` | `uint32` LE | `version` | `1` (toute autre valeur → `exit 3`) |
| `8..15` | `8 o` | `uint64` LE | `n` | Indice $n$ du terme $F(n)$ |
| `16..23` | `8 o` | `uint64` LE | `bitlen` | Longueur binaire exacte (`bitlen == 0 ⇔ n == 0`) |
| `24..24+8L-1` | `8L o` | `uint64[L]` LE | `limbs` | `L = 0` si `bitlen == 0`, sinon `(bitlen - 1)/64 + 1` ; `limbs[L-1] != 0` et `64*(L-1) + bitlen64(limbs[L-1]) == bitlen` |

### 3.2 `"FIBS"` v1 — Flux scientifique binaire compact (`stream --format sci-bin`, `GM-STREAM-05`)

Conçu pour éliminer tout double arrondi TMD en stockant directement la **mantisse décimale déjà arrondie *half-to-even*** ($q_k \in [10^{P-1}, 10^P-1]$, ou `0` pour $F(0)=0$) et en encodant le delta d'exposant **décimal** $e_{10}(k) - e_{10}(k-1) \in \{0, 1\}$ sur **1 bit/terme** (`64×` plus compact qu'un `uint64`).

#### En-tête fixe : `32` octets exacts (`0..31`)

| Offset | Taille | Type | Champ | Valeur / invariant normatif |
|---:|---:|---|---|---|
| `0..3` | `4 o` | ASCII | `magic` | `"FIBS"` (`46 49 42 53`) |
| `4..5` | `2 o` | `uint16` LE | `version` | `1` |
| `6` | `1 o` | `uint8` | `precision` | $P \in [1, 34]$ |
| `7` | `1 o` | `uint8` | `flags` | bit `0` : `mantissa_u128` (`0` si $P \le 18$, `1` si $19 \le P \le 34$) ; bit `1` : `has_sha256_footer` (`1` obligatoire) ; bit `2` : `block64_delta_exp10` (`1` obligatoire) ; bits `3..7` : `0` (rejet `exit 3` si non nuls) |
| `8..15` | `8 o` | `uint64` LE | `start` | Premier indice émis ($A$) |
| `16..23` | `8 o` | `uint64` LE | `end` | Dernier indice émis ($B$, invariant `start <= end`, rejet `exit 3` si `start == 0 && end == 2^64 - 1` anti-wraparound, `count = end - start + 1`) |
| `24` | `1 o` | `uint8` | `mantissa_bytes` | `8` si $P \le 18$ ; `16` si $19 \le P \le 34$ (cohérent avec `flags & 1`) |
| `25` | `1 o` | `uint8` | `block_terms` | `64` (fixe en v1) |
| `26..31` | `6 o` | `uint48` LE | `start_exp10` | **Exposant décimal post-arrondi `e_out(start)`** (`0` ssi `start == 0`, ex. `18 176 541 887` et non `18 176 541 886` si `start = 86 974 243 384`, `P = 7`), couvre $e_{10} \le 2^{48}-1 = 281\,474\,976\,710\,655$ ($N$ jusqu'à $1{,}34 \times 10^{15}$) |

#### Charge utile par blocs de `64` termes + pied `SHA-256` (`32` octets)

Soit $B_{\text{blks}} = \lceil \text{count} / 64 \rceil$. Chaque bloc $b \in [0, B_{\text{blks}}-1]$ couvre $t = \min(64, \text{count} - 64 b)$ termes :
1. **`delta_exp10_mask`** (`8 o`, `uint64` LE) : le bit $j \in [0, t-1]$ vaut **`e_out(k) - e_out(k-1) ∈ {0, 1}` (post-arrondi)** (bit `0` du bloc `0` = `0` ; bits $j \ge t$ = `0`). Vecteur rollover vérifié `[VÉRIFIÉ]` (`n = 86 974 243 384`, `P = 7`) : bloc `[86974243383..86974243385]` (`t = 3`) → `start_exp10 = 18 176 541 886`, `delta_exp10_mask = 0x2` (bit `1` = `1`, bit `2` = `0` ; un calcul pré-arrondi erroné donne `0x4`) ; bloc démarrant au rollover `[86974243384..86974243385]` (`t = 2`) → `start_exp10 = 18 176 541 887`, `delta_exp10_mask = 0x0`.
2. **`mantissas`** (`t × mantissa_bytes` o, `uint64[t]` ou `uint128[t]` LE) : mantisses décimales exactes $q_k$ soumises à l'invariant canonique `q_k == 0 ⇔ k == 0` et $10^{P-1} \le q_k \le 10^P - 1$ pour $k \ge 1$ (`ValidateFIBS` rejette toute violation en `exit 3`).
3. **Pied intégrité (`32 o`)** : condensat **`SHA-256`** couvrant intégralement les octets `[0 .. taille_totale - 33]` (en-tête 32 o + tous les blocs).
- **Taille totale exacte** : $64 + 8 \cdot \lceil \text{count}/64 \rceil + \text{count} \cdot \text{mantissa\_bytes}$ octets (`8,125 o/terme` pour $P \le 18$, `16,125 o/terme` pour $19 \le P \le 34$).
- **Vérification PoC-6D** **[VÉRIFIÉ]** : `1 000` termes `P = 7` → `32 + 8×16 + 1000×8 + 32 = 8 192 o` (`8,192 o/t` total ; `8,128 o/t` charge utile hors en-tête/pied `64 o`), `SHA-256 = PASS`, `decode = PASS`.

### 3.3 `"FIBM"` v1 — Flux modulaire binaire (`stream --format mod`, `GM-STREAM-06`)

#### En-tête fixe : `32` octets exacts (`0..31`)

| Offset | Taille | Type | Champ | Valeur / invariant normatif |
|---:|---:|---|---|---|
| `0..3` | `4 o` | ASCII | `magic` | `"FIBM"` (`46 49 42 4D`) |
| `4..5` | `2 o` | `uint16` LE | `version` | `1` |
| `6` | `1 o` | `uint8` | `word_bytes` | Bijection stricte (`ValidateFIBM → exit 3` sinon) : **`4`** (`uint32`) ssi `modulus_id == 2 || (modulus_id == 0 && modulus_value <= 4294967296)` ; **`8`** (`uint64`) pour `modulus_id ∈ {1, 3, 4}` ou `(modulus_id == 0 && modulus_value > 2^32)` |
| `7` | `1 o` | `uint8` | `modulus_id` | `0` = personnalisé (`modulus_value`), `1` = `2^64` (`low64`), `2` = `10^9+7`, `3` = `2^61-1`, `4` = `crt2x32` (`(10^9+7 << 32) | 998244353`) |
| `8..15` | `8 o` | `uint64` LE | `start` | Premier indice émis ($A$) |
| `16..23` | `8 o` | `uint64` LE | `end` | Dernier indice émis ($B$, `start <= end`, rejet `exit 3` si `start == 0 && end == 2^64 - 1` anti-wraparound, `count = end - start + 1`) |
| `24..31` | `8 o` | `uint64` LE | `modulus_value` | `0` (`id=1`), `1000000007` (`id=2`), `2305843009213693951` (`id=3`, `0x1fffffffffffffff`), `4294967327063015425` (`id=4`, `0x3b9aca073b800001`), ou $M \ge 2$ (`id=0` ; normalisation CLI `1000000007 → id=2`, `2305843009213693951 → id=3` ; rejet `M < 2 → exit 2` ; addition modulaire `carry-safe` si $M > 2^{63}$) |

- **Charge utile** : `count × word_bytes` octets LE contigus ; canonicité contrôlée par `ValidateFIBM` (`exit 3` sinon) : $r < \text{modulus\_value}$ pour `id ∈ {0, 2, 3}`, et pour `crt2x32` (`id = 4`) `((uint64)(F(k) mod 10^9+7) << 32) | (F(k) mod 998244353)` avec `(r >> 32) < 1000000007 && (r & 0xffffffff) < 998244353`.
- **Pied intégrité (`32 o`)** : condensat **`SHA-256`** couvrant `[0 .. 32 + count * word_bytes - 1]`.
- **Taille totale exacte** : $64 + \text{count} \cdot \text{word\_bytes}$ octets.
- **Vérification PoC-6D** **[VÉRIFIÉ]** : `1 000` termes `mod 2^64` → `32 + 8 000 + 32 = 8 064 o` (`8,064 o/t` total ; `8,000 o/t` charge utile hors en-tête/pied `64 o`), `SHA-256 = PASS`, `decode = PASS`.

---

## 4. Invariant critique de digest parallèle canonique (`GM-STREAM-07`)

### 4.1 Pourquoi un simple `XOR` ou `SUM` ne suffit pas

Un digest de flux parallèle doit satisfaire simultanément deux propriétés :
1. **Invariance topologique stricte** : résultat bit-à-bit identique quel que soit le nombre de threads CPU (`1..24`), le découpage de tuiles ou la géométrie CUDA (`gridDim`, `blockDim`, `BlockAdd`, `Leapfrog Q^32`). Cela impose des opérateurs de réduction **commutatifs et associatifs** ($\oplus$ et $+ \bmod 2^{64}$).
2. **Sensibilité à l'ordre et aux doublons** : un simple `XOR_k val_k` annule les paires égales (ex. $F(1) = F(2) = 1$) et demeure **totalement aveugle** à toute permutation d'indices (comme une erreur de réordonnancement de tuiles ou un décalage `k ± 1`), tout comme `SUM_k val_k mod 2^64`.

### 4.2 Définition normative du triplet canonique `{xor64, sum64, indexed_mix_xor64}`

Soit la bijection 64 bits `splitmix64` (constantes canoniques de Steele–Lea–Flood) :
```c
static inline uint64_t splitmix64(uint64_t x) {
    x += 0x9e3779b97f4a7c15ULL;
    x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9ULL;
    x = (x ^ (x >> 27)) * 0x94d049bb133111ebULL;
    return x ^ (x >> 31);
}
```
Pour chaque terme d'indice $k \in [\text{start}, \text{end}]$, on projette la valeur canonique `val_k` en 64 bits :
- **`mod-stream`** : `val_k = F(k) mod M` (ou `((r_1 << 32) | r_2)` en `crt2x32`).
- **`sci-stream` (`P <= 18`)** : `val_k = q_k ^ (e10_k * 0x9e3779b97f4a7c15ULL)`.
- **`sci-stream` (`19 <= P <= 34`)** : `val_k = splitmix64(q_hi) ^ q_lo ^ (e10_k * 0x9e3779b97f4a7c15ULL)` avec `q_hi = uint64(q_k >> 64)` et `q_lo = uint64(q_k)`.

Les trois accumulateurs réduits en parallèle (par `__shfl_xor_sync` + `atomicXor`/`atomicAdd` sur GPU, ou clauses OpenMP `reduction(^:)`/`reduction(+:)` sur CPU) sont :
$$\begin{aligned}
\texttt{xor64} &= \bigoplus_{k=\text{start}}^{\text{end}} \text{val}_k, \qquad \texttt{sum64} = \left(\sum_{k=\text{start}}^{\text{end}} \text{val}_k\right) \bmod 2^{64}, \\
\texttt{indexed\_mix\_xor64} &= \bigoplus_{k=\text{start}}^{\text{end}} \text{splitmix64}\bigl(k \oplus \text{splitmix64}(\text{val}_k)\bigr).
\end{aligned}$$

**Amendement `GM-STREAM-07` — Projection `val_k` exacte pour `range` / `stride --format digest` (`[VÉRIFIÉ]`)** :
Pour un grand entier exact $F(k)$ représenté par $L$ limbes canoniques `uint64` LE (`limbs[0..L-1]`, `limbs[L-1] != 0`, `bitlen = 64*(L-1) + bitlen64(limbs[L-1])`) :
- Si $k = 0$ (`bitlen == 0`, `L == 0`) : `val_0 = 0`.
- Si $k \ge 1$ (`L >= 1`) :
  $$\text{val}_k = \text{splitmix64}(\text{bitlen}) \oplus \bigoplus_{i=0}^{L-1} \text{splitmix64}\bigl(i \oplus \text{splitmix64}(\text{limbs}[i])\bigr)$$
Cette projection $O(L)$ par terme s'accumule en L1d sans trafic DRAM additionnel (`uint64_t acc[K]`, `2 Kio` en `L1-Tiled`, arrêt strict à `i < L_k` sur la dernière tranche), est 100 % data-parallèle $O(\log L)$ sur GPU HBM (`range_hbm.cu`), garantit la parité bit-à-bit CPU/GPU/4 piliers via `MergeDigest3Hash` (`24 o`/worker WAN) et détecte toute corruption 1-bit sur n'importe quel limbe interne :
- **Vecteurs unitaires vérifiés (`[VÉRIFIÉ]`)** : `F(0) → 0x0000000000000000` ; `F(1)`/`F(2)` `→ 0xcf4b86e4fd3b3ddf` ; `F(10)` `→ 0x40f4f1d64b468dd7` ; `F(93)` `→ 0x95e791a654567b8f` ; `F(94)` `→ 0x27eb0a3c1fb1bac5` ; `F(200)` (`bitlen=138`, `3` limbes) `→ 0xb48a27683ce87c81` (flip 1-bit sur `limbs[1]` bit `64` `→ 0x8ab435a353a8733e`, **`35/64` bits basculés**).
- **Vecteurs `range` / `stride` vérifiés (`[VÉRIFIÉ]`)** : `range 0..100` (`count=101`) `→ xor64=333619808cff5251`, `sum64=b7eb922561bfad01`, `indexed_mix_xor64=08f1cd11d953930b` (`swap(93,94)` → `mix_diff=12f4081a8f8859a7`, **`27/64` bits**) ; `range 90..100` (`count=11`) `→ 576867a322b1835b / 337126e3bf1a3165 / 6bcbbcd75da41d10` ; `stride 0..100 --step 7` (`count=15`) `→ 1f4fd5945b70f992 / a8c6583a35e87936 / faebb807e0da4a4c`.

### 4.3 Preuve expérimentale PoC-6C + GPU et schéma JSON (`schema_version = 1`)

- **Invariance 7-voies sur `0..100 000 000` (`100 000 001` termes, `mod 2^64`)** **[VÉRIFIÉ]** :
  - `CPU 1T == CPU 4T == CPU 12T == CPU 24T` ≡ `GPU BlockAdd(256×128)` ≡ `GPU BlockAdd(1024×256)` ≡ `GPU Leapfrog Q^32(1024×256)` : **`PASS 100 %`** (`xor64 = 5e63c8710f048701`, `sum64 = ac5626fcced45757`, `indexed_mix_xor64 = bcd2c465d15cc36b`).
- **Attaque par permutation `swap(F(1000), F(1001))`** **[VÉRIFIÉ]** :
  - `xor64 diff = 0000000000000000` (aveugle), `sum64 diff = 0000000000000000` (aveugle), **`indexed_mix_xor64 diff = 765fceae674bec81`** (**`37/64` bits basculés = `57,8 %` → permutation détectée**).
- **Débit réel sur RTX 5080 (`mod 2^64` + triplet digest complet)** **[MESURÉ PoC]** :
  - `1B` : `3,79 ms` (`263,98 Gterms/s`) ; `10B` : `39,11 ms` (`255,67 Gterms/s`) ; `50B` : `204,40 ms` (`244,62 Gterms/s`) ; **`100B` : `411,83 ms` (`242,82 Gterms/s`)**.
- **Schéma JSON normatif `fibcpugpu stream --json` (`schema_version = 1`)** — strictement aligné sur [`04-poc-architecture-et-contrats.md`](04-poc-architecture-et-contrats.md) §4.3 :

```json
{
  "schema_version": 1,
  "command": "stream",
  "engine": "cuda-stream",
  "start": 0,
  "end": 100000000,
  "format": "digest",
  "modulus": "2^64",
  "precision": null,
  "count": 100000001,
  "digest": {
    "xor64": "5e63c8710f048701",
    "sum64": "ac5626fcced45757",
    "indexed_mix_xor64": "bcd2c465d15cc36b"
  },
  "fallback_bf512_count": 0,
  "output_path": "",
  "compute_ms": 0.42,
  "wall_ms": 84.6
}
```
*(Les trois champs de `digest` sont formatés en hexadécimal minuscule sur `16` caractères zéro-padés ; l'exemple ci-dessus reprend les trois valeurs réelles vérifiées en 7-voies sur `0..100M` en `mod 2^64` ; sous `--format digest`, `--precision` explicite et `--modulus` explicite sont mutuellement exclusifs (`exit 2`) : sans option, `digest` opère en mode modulaire `2^64` avec `"precision": null`, et avec `--precision P` il bascule en mode `sci` avec `"modulus": null` ; `"modulus"` vaut également `null` pour `sci`/`sci-bin` et `"precision"` vaut `null` pour `mod`.)*

---

## 5. Gardes pré-vol $\Theta(N^2)$, `O_DIRECT` / `ftruncate`, `zstd` et `EPIPE` (`GM-STREAM-08`..`10`)

### 5.1 Formule normative de la garde pré-vol $\Theta(N^2)$ et espace disque (`GM-STREAM-08`)

Avant toute allocation RAM/VRAM ou ouverture de fichier `-o`, `internal/sysinfo` calcule la borne exacte $D_{\text{req}}$ (octets requis) sans débordement `uint64` (via `math/bits.Mul64` / `Add64`) :
1. **Mode exact (`range` / `stride` avec `--format bin`)** :
   - Sur `[A..B]` de pas $\Delta$ ($M = \lfloor (B-A)/\Delta \rfloor + 1$ termes, $B' = A + (M-1)\Delta$), le volume `"FIBC"` v1 exact à `<= 0,1 %` près dès $B' \ge 1\,000$ vaut :
     $$D_{\text{req}} = M \cdot 24 + 8 \cdot \left\lceil \frac{M}{2}\cdot\left(\frac{(A + B')\log_2\varphi}{64} + 1\right) \right\rceil$$
     *(Pour les très petites plages $B' < 1\,000$ — ex. `0..10` où l'asymptotique donne `320 o` vs `344 o` exacts, soit `-6,98 %` — utiliser la somme exacte des trames ou ajouter la marge majorante `+ 8 M` octets ; `--zstd` sur `--format bin` ne divise jamais $D_{\text{req}}$ par `2,0`.)*
   - **Portes de blocage pré-vol (ordre strict)** :
     - Si `D_req > 10 * 10^9` (`10 Go`) et `--force-large` absent (en `range` / `stride`) : rejet **`exit 4`** avec message `fibcpugpu: quadratic range guard: disk_required_bytes=<D_req> exceeds 10 GB safety cap (use --force-large or switch to 'fibcpugpu stream')`.
     - Si `-o` pointe vers un système de fichiers `FAT32` (`G:` / `/mnt/g` / `vfat` / `msdos`) et $D_{\text{req}} > 4 \cdot 2^{30}$ (`4 Gio`) : rejet immédiat **`exit 4`** (`SEC-FS`, [`04-poc-architecture-et-contrats.md`](04-poc-architecture-et-contrats.md) §4.6). Tout `--spill-dir` sur `FAT32` est rejeté quelle que soit la taille.
     - Si `-o` cible un fichier disque : requête `statvfs` (Linux/WSL2) ou `GetDiskFreeSpaceExW` (Windows) → calcul de la réserve $R_{\text{safe}} = \max(\lfloor 0{,}10 \cdot F_{\text{free}} \rfloor,\, 4\text{ Gio})$. Si $D_{\text{req}} > F_{\text{free}} - R_{\text{safe}}$ (sur `C:` `553,6 Go` / `515,6 Gio` libres → plafond utilisable `~498 Go`), rejet immédiat **`exit 4`** avec jeton structuré `disk_required_bytes=<D_req> disk_free_bytes=<F_free>`.
2. **Mode streaming (`stream -o PATH`)** :
   - `--format mod` : $D_{\text{req}} = 64 + \text{count} \cdot \text{word\_bytes}$.
   - `--format sci-bin` : $D_{\text{req}} = 64 + 8 \cdot \lceil \text{count}/64 \rceil + \text{count} \cdot \text{mantissa\_bytes}$.
   - `--format sci` (brut) : avec $d_{\text{exp}} = \max(2, \lfloor \log_{10}(\max(1, e_{10}(B))) \rfloor + 1)$ chiffres d'exposant, $D_{\text{req}} = \text{count} \cdot (P + 3 + \mathbf{1}_{P \ge 2} + d_{\text{exp}})$ (`21 o/t` à `P=7, 10B` ; `22 o/t` à `P=7, 100B` ; `49 o/t` à `P=34, 100B` ; divisé par `2,0` en estimation prudente si `--zstd` est actif, puis recontrôlé à l'écriture).
   - Mêmes contrôles `FAT32` et `F_free - R_safe` → `exit 4` pré-vol (à `100B`, bloque proprement avant le départ tout export `-o` de `618 Go`–`1,61 To` sur les `553,6 Go` libres de `C:`!).

### 5.2 Alignement `O_DIRECT`, `ftruncate` et double tamponnage ordonné (`GM-STREAM-09`)

1. **Anneau ordonné `Ordered Ring Buffer`** : `2P` slots préalloués et alignés `4 096` octets (`posix_memalign`), taille de tampon `4 Mio` par slot (pour `stream` et `range -format sci`) ou `2` tampons roulants par producteur actif (pour `range -format bin` à `>= 100M`, où 2 producteurs saturent déjà les `2,14 Go/s` NVMe). Un unique thread écrivain dépile strictement `seq_id = 0, 1, 2, ...` sans verrou dans les boucles de calcul.
2. **Ouverture `O_DIRECT` + troncature finale exacte** :
   - Le fichier temporaire `<dir>/.fibcpugpu-<pid>-<rand>.tmp` (`0600`, `O_CREAT | O_EXCL | O_WRONLY | O_DIRECT`) reçoit uniquement des écritures `write(2)` multiples de `4 096` octets (`4 Mio` en régime permanent).
   - Sur le dernier bloc incomplet de longueur `rem` (`0 < rem < 4096`, incluant le pied `SHA-256` 32 octets de `"FIBS"`/`"FIBM"`), le tampon est complété par des zéros jusqu'au multiple de `4 096` supérieur (`aligned = (rem + 4095) & ~4095`), écrit en `O_DIRECT`, puis ramené à la taille exacte au dernier octet par **`ftruncate(fd, exact_total_bytes)`** avant **`fsync(fd)`**, `close(fd)` et **`os.Rename`** atomique vers la cible `-o` (repli automatique sans `O_DIRECT` si le système de fichiers refuse `EINVAL`, p. ex. `tmpfs` ou 9p/drvfs).

3. **Séparation canal données / canal IPC (`--ipc-out <tmp>`, option interne worker, zéro drapeau CLI public)** :
   - **Mode A (`-o PATH` sans `--zstd`, ou `--format none|digest`)** : `stdout` du worker reste réservé au JSONL `protocol_version = 3` (`INIT → DONE`, `<= 2 048 o`/ligne) et le worker écrit directement `<tmp>` via `O_DIRECT` + `ftruncate` avant `os.Rename` post-`DONE`.
   - **Mode B (`range`/`stride`/`stream` sans `-o` vers `stdout`, ou avec `--zstd`)** : l'orchestrateur Go passe l'option interne `--ipc-out <tmp_ipc>` (`0600 O_EXCL`, `ToWSLPath` sous Windows → `wsl.exe -e`) ; le worker émet les données brutes sur `stdout` (relayé nativement par `wsl.exe -e` sans FD POSIX `>= 3`) et écrit `INIT`/`DONE` dans `<tmp_ipc>` (`fsync` avant `exit 0`). Go streame `worker.stdout` en $O(1)$ RAM/disque vers `os.Stdout` ou dans `internal/fibc.NewZstdWriter` (`zstd -1 -T0`) → `.tmp` → `os.Rename` post-`DONE` (**zéro `.tmp` non compressé sur disque**, cohérent avec `D_req / 2,0` en `stream --format sci --zstd`). *(Pour `calc`/`list --format bin` vers `stdout` ou `--zstd`, l'échange interactif `COMMIT → CHALLENGE → PROOF` s'achève en Mode A sur `<tmp_raw>`, puis Go streame/compresse `<tmp_raw>` uniquement post-`DONE` avant suppression.)*

### 5.3 Politique `zstd`, `EPIPE`/`SIGPIPE` et `stderr` fermé (`GM-STREAM-10`)

- **Politique `zstd`** :
  - Autorisé en `stream --format sci [--zstd]` (`-o PATH` ou `stdout` via `NewZstdWriter`, `zstd -1 -T0` : `2 446 Mo/s` en entrée, ratio **`3,40×`** à `P=7` et **`2,68×`** à `P=34` **[MESURÉ]**) et en `calc`/`list`/`range`/`stride` `--format bin --zstd` (compatibilité `.fibc.zst` avec `FibGPU verify`).
  - **Rejeté statiquement (`exit 2`)** sur `--format none`, `--format digest` (`range`/`stride`/`stream`, cf. [`04-poc-architecture-et-contrats.md`](04-poc-architecture-et-contrats.md) §4.2) ainsi que sur `stream --format sci-bin` et `stream --format mod` : les résidus modulaires (`1,0000×` **[MESURÉ]**) et mantisses compactées ont une entropie quasi maximale, rendant `zstd` strictement contre-productif.
- **`EPIPE` / `SIGPIPE` en streaming `stdout`** : aligné sur [`04-poc-architecture-et-contrats.md`](04-poc-architecture-et-contrats.md) §4.5 — `signal.Ignore(syscall.SIGPIPE)` au démarrage ; toute erreur `EPIPE` annule immédiatement le `context.Context` du worker natif (arrêt propre CPU/GPU + subprocess `zstd`), purge les fichiers temporaires (`<tmp_ipc>`, `.tmp`, `.spill`) et retourne **`exit 4`** (jamais `exit 0` sur un flux tronqué).
- **`stderr` fermé (`2>&-`)** : les écritures de progression ou d'avertissement sur `stderr` ignorent l'erreur d'écriture (`_, _ = fmt.Fprintf(errOut, ...)`) afin de ne jamais perturber un pipeline `stdout` ni la sonde `fibcpugpu --version 2>&-`.
