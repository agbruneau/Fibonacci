# Formats binaires, protocole Commit-Then-Challenge, oracle `TitanCert` et vérificateur WASM

> **Portée** : formats canoniques `FIBC` v1 / `LUCC` v1 (`internal/fibc`), protocole IPC JSONL v4 (`internal/protocol`), oracle cryptographique `TitanCert` (`internal/oracle`) et vérificateur public WebAssembly hors-ligne (`cmd/titancert-wasm`, `web/verifier/`)
> **Versions prises en charge** : `TitanCert v1` (`titancert-v1`), `TitanCert v1.1` (`titancert-v1.1`, Merkle + télémétrie + Ed25519) et `TitanCert v1.2` (`titancert-v1.2`, Lucas / `LUCC` v1 / `pair` + identité de Pell, [ADR-0002](../adr/0002-lucas-lucc-titancert-v12.md))

## 1. Formats binaires canoniques `FIBC` v1 et `LUCC` v1 (`24 + 8L` octets)

Les résultats binaires opt-in (`-o` / `--format bin`) partagent un en-tête fixe de **`24` octets** en *little-endian* ([`internal/fibc/fibc.go`](../../internal/fibc/fibc.go), [`internal/fibc/lucc.go`](../../internal/fibc/lucc.go)), vérifié mécaniquement sur 4 bases de code (`CPU`, `GPU`, `Cockpit Go`, `Cockpit Web`) par la Règle 1 de [`scripts/verify_docs.go`](../../../scripts/verify_docs.go) :

| Décalage | Taille | Champ | Invariant `FIBC` v1 (`fib`) | Invariant `LUCC` v1 (`lucas`) |
|---:|---:|---|---|---|
| `0` | `4 o` | `Magic` | ASCII exact `"FIBC"` (`0x46 0x49 0x42 0x43`) | ASCII exact `"LUCC"` (`0x4c 0x55 0x43 0x43`) |
| `4` | `4 o` | `Version` | `uint32` LE = `1` | `uint32` LE = `1` |
| `8` | `8 o` | `N` | `uint64` LE $\in [0, 2{,}5 \times 10^{18}]$ (`MaxSupportedIndex`) | `uint64` LE $\in [0, 2{,}5 \times 10^{18}]$ |
| `16` | `8 o` | `Bitlen` | `uint64` LE $\in [0, 2^{61}]$ (`MaxBitlen`), avec `N == 0 <=> Bitlen == 0` | `uint64` LE $\in [1, 2^{61}]$ (**jamais `0`**, car $L(N) \ge 1$ pour tout $N \ge 0$) |
| `24` | `8L o` | `Limbs` | $L = \lceil \text{Bitlen}/64 \rceil$ mots `uint64` LE LSW→MSW normalisés (MSB exact au bit `Bitlen - 64*(L-1)`) | Idem (`L >= 1`) |

- **Mode `pair`** : flux séquentiel bi-trame composé d'une trame `FIBC` v1 suivie immédiatement d'une trame `LUCC` v1 pour le même $N$, inspecté en RAM constante $O(1)$ (`StreamChunkLimbs = 16 384`, soit `128 KiB`) par `fibc.InspectMixedFrameStream`.
- **Séparation de domaine des bornes (`BoundaryLimbWindow = 8`)** : `BoundarySHA256` hache sous `"FIBTITAN-BOUNDARY-V1"` et `LucasBoundarySHA256` sous `"FIBTITAN-LUCAS-BOUNDARY-V1"` le tuple `(N, Bitlen, Limbs, len(low), low_limbs..., len(top), top_limbs...)` en `LE64`.

## 2. Protocole interactif `Commit-Then-Challenge` (IPC JSONL v4)

Afin d'empêcher tout bogue arithmétique, corruption mémoire GPU/NVMe ou pré-calcul biaisé sur des modules fixes, [`internal/protocol/protocol.go`](../../internal/protocol/protocol.go) (et [`protocol/lucas.go`](../../internal/protocol/lucas.go)) lance exclusivement les binaires sur liste blanche sans shell (`fibtitan-cpu`, `fibtitan-cuda`, renvoi `SEC-EXEC-01`) avec lignes bornées à `MaxLineBytes = 4 096` octets (`E-12`), tampon circulaire `stderr` de `MaxStderrBytes = 64 KiB` (`E-19`) et échange en deux phases strictes (`ProtocolVersion = 4`) :

1. **Engagement (`COMMIT_ITEM`)** : avant de connaître les modules de défi, le worker transmet et fige `n`, `bitlen`/`lucas_bitlen`, `limbs`/`lucas_limbs`, `fibc_sha256`/`lucc_sha256`, `boundary_sha256`/`lucas_boundary_sha256`, les limbes frontières (`<= 8` mots bas et hauts), `sci`/`lucas_sci`, les témoins internes `parent_cassini_ok`, `step_mod_ok`, `lucas_identity_ok` et la racine Merkle RFC 6962 optionnelle (`merkle_root_sha256` / `lucas_merkle_root_sha256`).
2. **Défi CSPRNG (`CHALLENGE_ITEM`)** : une fois l'engagement validé (y compris re-dérivation `sci61`, `low_limbs` et Binet), l'hôte Go tire via `crypto/rand` entre **`16` et `32` nombres premiers distincts de 63 bits** (`DefaultChallengePrimes = 16`) dans $[2^{62}, 2^{63})$, hors des **`42` constantes interdites `ForbiddenPrimes`** (dont les modules témoins fixes $M_1 = 2^{63} - 25$ et $M_2 = 2^{62} - 57$ ainsi que les premiers NTT/témoins courants), certifiés **100 % déterministes** par un pré-crible sur les petits premiers $\le 53$ suivi de Miller-Rabin sur les 7 bases de Sinclair (`{2, 325, 9375, 28178, 450775, 9780504, 1795265022}`) [[13]](../REFERENCES.md#ref-13).
3. **Preuve et contrôle (`PROOF_ITEM`)** : le worker réduit son résultat engagé modulo chaque premier $p_i$ par multiplication de Montgomery sans division (`FastMod63` dans [`engines/common/fast_mod63.hpp`](../../engines/common/fast_mod63.hpp)) et renvoie `residues` / `lucas_residues` ; l'orchestrateur recalcule indépendamment $F(N) \bmod p_i$ (et $L(N) \bmod p_i$) en $O(\log N)$ dans [`internal/oracle`](../../internal/oracle/oracle.go) et rejette immédiatement toute divergence (`ExitVerifyFail = 3`, `ERR_VERIFY_FAILED`, code aligné `ARC-07`).

**Bornes d'erreur (faux positif face à une corruption $Y \ne F(N)$)** :
- Face à une erreur aléatoire indépendante des défis (modèle CRT uniforme), la probabilité qu'un résidu corrompu coïncide sur les $k$ premiers est au plus $\prod_{i=1}^{k} p_i^{-1} < 2^{-62k}$, soit **$< 2^{-992}$** pour $k = 16$ et **$< 2^{-1984}$** pour $k = 32$.
- Même contre un adversaire adaptatif construisant délibérément $\Delta = |Y - F(N)| > 0$ de longueur $B$ bits comme produit d'un nombre maximal $d \le \lfloor B/62 \rfloor$ de facteurs premiers de 63 bits parmi les $\Pi_{63} = \pi(2^{63}) - \pi(2^{62}) - 42 \approx 1{,}063 \times 10^{17}$ premiers admissibles, le tirage sans remise borne la probabilité de collision par $\binom{d}{k}/\binom{\Pi_{63}}{k} \le \bigl(\frac{\lfloor B/62 \rfloor}{\Pi_{63}}\bigr)^k$ : à `F(100B)` ($B \approx 6{,}94 \times 10^{10}$), cette borne vaut $< 2^{-424}$ ($k = 16$) et $< 2^{-848}$ ($k = 32$) ; à `F(4,39T)` ($B \approx 3{,}05 \times 10^{12}$), elle reste $< 2^{-336}$ ($k = 16$) et $< 2^{-673}$ ($k = 32$), en sus des contrôles analytiques déterministes ci-dessous.

## 3. Vérifications analytiques déterministes et parité CPU ↔ GPU

En complément des défis modulaires, chaque certificat et trame binaire subit cinq contrôles déterministes sans `float64` ([`internal/oracle/oracle.go`](../../internal/oracle/oracle.go), [`internal/oracle/lucas.go`](../../internal/oracle/lucas.go), [`internal/fibc/sci61.go`](../../internal/fibc/sci61.go)) :

1. **Longueur binaire exacte en virgule fixe Q128 (`ExactBitlen` / `ExactBitlenLucas`)** :
   - Fibonacci : $0 \mapsto 0$, $\{1, 2\} \mapsto 1$, $3 \mapsto 2$, et $\lfloor N \log_2 \varphi - \frac{1}{2}\log_2 5 \rfloor + 1$ pour $N \ge 4$ via `log2PhiHi:Lo` et `fracHalfLog2FiveHi:Lo` ;
   - Lucas : $0 \mapsto 2$ ($L(0) = 2$), et $\lfloor N \log_2 \varphi \rfloor + 1$ pour tout $N \ge 1$ ($L(1) = 1 \mapsto 1$). Exact sur tout $N \le 2{,}5 \times 10^{18}$.
2. **Limbes de poids faible exacts (`FastDoublingMod2Pow64W` / `FastDoublingLucasMod2Pow64W`)** : vérifie $F(N) \bmod 2^{64w}$ (et $L(N) \bmod 2^{64w}$) sur les $w \le 8$ limbes bas (`low_limbs`), la cohérence de chevauchement entre `low_limbs` et `top_limbs` lorsque $L < 16$, ainsi que `boundary_sha256` / `lucas_boundary_sha256`.
3. **Encadrement analytique de Binet `832` bits (`VerifyTopLimbsBinet` / `VerifyLucasTopLimbsBinet`)** [[10]](../REFERENCES.md#ref-10) : valeur exacte sur 1 limbe pour $N \le 93$ (`fib`) / $N \le 92$ (`lucas`), puis encadrement de $\varphi^N / \sqrt{5}$ (ou $\varphi^N$ pour Lucas) sur les `<= 8` limbes de poids fort (`top_limbs`) avec précision `big.Float` `832` bits (`eps` $= 2^{-120}$).
4. **Notation scientifique exacte $O(1)$ (`FormatScientific61`)** : arithmétique d'intervalles `bf768` (768 bits) sur `Sci61Levels = 61` paliers de puissances $10^{-2^j}$ (couvrant jusqu'à `MaxBitlen = 2^61`), précision `1..34` chiffres significatifs (`DefaultSciPrecision = 7`) avec arrondi IEEE 754 *half-to-even* et résolution exacte des points médians sur pile (`maxExactMidpointShift10 = 512`).
5. **Identité de Pell et cloisonnement strict `TitanCert v1.2`** [[2]](../REFERENCES.md#ref-2) : `CheckPellIdentityMod` vérifie $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$ sur tous les premiers de défi ainsi que sur $M_1, M_2$. `oracle.ParseCertJSON` impose `DisallowUnknownFields`, des plafonds de taille stricts (`MaxCertJSONBytes = 4 096` octets pour `v1`, `v1.1` et `v1.2 lucas` ; `MaxCertPairJSONBytes = 6 144` octets pour `v1.2 pair`), la séparation des domaines de transcript (`"FIBTITAN-CERT-V1"`, `"FIBTITAN-CERT-V1.1"`, `"FIBTITAN-CERT-V1.2"`) et le rejet préalable sur le JSON brut de toute clé Fibonacci dans `v1.2 lucas` et de toute clé Lucas dans `v1`/`v1.1`.

La Règle 7 de [`scripts/verify_docs.go`](../../../scripts/verify_docs.go) verrouille mécaniquement la parité stricte entre `CPU/` et `GPU/` : `19` constantes `fibc`, `29` constantes `oracle`/`cert`, `42` `ForbiddenPrimes`, `7` bases de Sinclair, `37` champs JSON `TitanCertificate` alignés sur 4 modules (`CPU`, `GPU`, `Colab`, `Cockpit`), ainsi que **`34` fonctions verrouillées par empreinte AST SHA-256** (`25` fonctions `bf768` de `sci61.go` + `9` fonctions critiques d'oracle, Merkle et Ed25519).

## 4. Arbre de Merkle RFC 6962, Ed25519 et honnêteté épistémique (`SEC-CERT-01`)

- **Merkle en streaming $O(1)$ RAM ([`internal/fibc/merkle.go`](../../internal/fibc/merkle.go), [`engines/common/sha256_sci61.hpp`](../../engines/common/sha256_sci61.hpp), [`engines/common/fast_mod63.hpp`](../../engines/common/fast_mod63.hpp))** [[11]](../REFERENCES.md#ref-11) : découpe la trame binaire en blocs puissance de 2 dans `[1 MiB, 64 MiB]` (défaut `16 MiB`), maintient une pile fixe `[64][32]byte` (`MerkleBuilder` en Go et son miroir `MerkleTreeBuilder` en C++20 dans `sha256_sci61.hpp`) avec **promotion directe du sous-arbre droit** (immunisée contre la duplication de feuilles CVE-2012-2459) et hache :
  - chaque feuille $i$ de longueur $\ell$ par $\text{SHA-256}\bigl(\texttt{"FIBTITAN-MERKLE-LEAF-V1"} \parallel \text{LE64}(i) \parallel \text{LE64}(\ell) \parallel \text{bloc}_i\bigr)$ ;
  - chaque nœud interne par $\text{SHA-256}\bigl(\texttt{"FIBTITAN-MERKLE-NODE-V1"} \parallel H_{\text{gauche}} \parallel H_{\text{droite}}\bigr)$.
  Côté worker C++20, `compute_merkle_root_parallel` et `StreamingParallelMerkle` ($O(\text{chunk\_bytes})$ RAM dans `fast_mod63.hpp`) parallélisent le hachage sur 24 threads avec accélération matérielle `SHA-NI` (`x86_64`, **`4,34 Go/s` `[MESURÉ]`**) ou `ARMv8.2 SHA2` (`aarch64`) [[14]](../REFERENCES.md#ref-14). `fibtitan verify --verify-merkle-chunk <idx>` génère et vérifie des preuves d'inclusion logarithmiques $O(\log C)$.
- **Signature Ed25519 opt-in ([`internal/oracle/ed25519.go`](../../internal/oracle/ed25519.go))** [[12]](../REFERENCES.md#ref-12) : disponible sur `titancert-v1.1` et `titancert-v1.2`, elle signe le message de `79` octets **`"FIBTITAN-SIG-V1" || pubkey(32 o) || cert_sha256(32 o)`** (liant la clé publique à l'empreinte du certificat), avec vérification stricte des permissions de clé privée sur POSIX (`mode & 0077 == 0`, soit `0600` ou plus restrictif, fichier régulier $\le 512$ octets).
- **Distinction stricte des statuts de preuve (honnêteté épistémique, renvoi `SEC-CERT-01`)** :
  - Vérifier un `.cert.json` seul retourne **`CERT_CONSISTENT_NOT_E2E_PROOF`** (`oracle.StatusCertConsistentNotE2E`) : confirme la cohérence algébrique interne, `cert_sha256` et la signature Ed25519 éventuelle, sans prétendre avoir relu les octets complets du résultat.
  - Seule l'inspection intégrale d'un fichier `.fibc`, `.lucc` ou bi-trame `pair` avec de nouveaux premiers de défi CSPRNG retourne **`VERIFIED_END_TO_END`** (`oracle.StatusVerifiedEndToEnd`).

### Modèle de menace : corruption silencieuse (SDC) vs prouveur byzantin

Il est essentiel de distinguer deux classes d'adversaires face au protocole `Commit-Then-Challenge` :

| Scénario / Mode | Classe de menace couverte | Garantie exacte et limite formelle |
|---|---|---|
| **`--format sci` (règle `D-08`, sans trame `.fibc`/`.lucc` conservée)** | **Corruption silencieuse (SDC)** : retournement de bit RAM/VRAM/NVMe, défaut matériel GPU, bogue arithmétique NTT/Garner/Toom ou erreur d'I/O `SlabFile`. | L'engagement `fibc_sha256`/`merkle_root_sha256` n'est pas ouvert sur disque par l'hôte (le résultat est purgé à `0 o`). Face à un worker honnête mais fautif, la probabilité qu'un résultat erroné satisfasse $k$ défis CSPRNG est $< 2^{-992}$ ($k=16$) ou $< 2^{-1984}$ ($k=32$). **Limite byzantine explicite** : un worker délibérément malveillant pourrait émettre un `fibc_sha256` arbitraire puis répondre honnêtement aux défis modulaires en $O(\log N)$ sans jamais calculer $F(N)$ en entier. |
| **`--format bin` + `verify` (`VERIFIED_END_TO_END`) ou comparaison croisée `CompareCerts` contre un moteur indépendant de confiance** | **Prouveur non fiable / byzantin** (worker compromis, corruption en transit ou falsification d'artefact). | L'hôte (ou le navigateur hors-ligne `titancert-wasm`) relit **100 % des octets** de la trame `.fibc`/`.lucc`, recalcule `fibc_sha256`, `merkle_root_sha256` et les résidus modulo $k$ nouveaux premiers CSPRNG : l'engagement est cryptographiquement ouvert, éliminant toute attaque par engagement non ouvert. |

## 5. Vérificateur public WebAssembly hors-ligne (`cmd/titancert-wasm`)

[`cmd/titancert-wasm/verifier.go`](../../cmd/titancert-wasm/verifier.go) et [`main_wasm.go`](../../cmd/titancert-wasm/main_wasm.go) compilent cette même pile Go (`0` dépendance tierce) en WebAssembly pour le portail statique [`web/verifier/index.html`](../../web/verifier/index.html) et exposent quatre primitives sans réseau :

- `VerifyCertJSON` (JS `verifyCertJSON`) : validation complète `TitanCert v1/v1.1/v1.2` + re-dérivation `sci61` + Ed25519 optionnelle ;
- `CompareCertsJSON` (JS `compareCertsJSON`) : comparaison croisée multi-moteurs (`oracle.CompareCerts`) ;
- `VerifyMerkleInclusionJSON` (JS `verifyMerkleInclusionJSON`) : vérification autonome d'une preuve d'inclusion RFC 6962 ;
- `NewFrameVerifier` / `FrameVerifier` (JS `newFrameVerifier` retournant `{ok, pushChunk, finish, dispose}`) : automate de streaming `FIBC`/`LUCC`/`pair` avec suivi optionnel des feuilles Merkle (jusqu'à `maxTrackedMerkleLeaves = 4 096`).

Tous les entiers `uint64` retournés en JSON sont sérialisés en chaînes décimales pour éviter toute perte de précision IEEE 754 au-delà de $2^{53} - 1$. Grâce à `File.slice()` par tranches de `16 MiB` (`STREAM_CHUNK_BYTES` dans [`web/verifier/verifier.js`](../../web/verifier/verifier.js)), un navigateur vérifie localement des fichiers `.fibc` ou `.lucc` de plusieurs dizaines de gigaoctets en **mémoire constante $O(1)$**, avec `0` serveur tiers, `0` CDN et `0` télémétrie.
