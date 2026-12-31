# Protocole Commit-Then-Challenge, Oracle `TitanCert` et Vérificateur WASM

> **Portée** : attestation cryptographique sans confiance aveugle envers le worker natif (`internal/protocol`, `internal/oracle`, `internal/fibc`) et vérification publique hors-ligne en navigateur (`cmd/titancert-wasm`, `web/verifier/`)
> **Versions prises en charge** : `TitanCert v1`, `TitanCert v1.1` (Merkle + télémétrie + Ed25519) et `TitanCert v1.2` (Lucas / `LUCC` v1 / `pair` + identité de Pell, [`ADR-0002`](../adr/0002-lucas-lucc-titancert-v12.md))

## 1. Protocole interactif `Commit-Then-Challenge` (IPC JSONL v4)

Afin d'empêcher tout bogue arithmétique, corruption mémoire GPU/NVMe ou pré-calcul biaisé sur des modules fixes, `internal/protocol` ([`protocol.go`](../../internal/protocol/protocol.go)) impose un échange en deux phases strictes entre l'orchestrateur Go et le worker natif (`fibtitan-cpu` ou `fibtitan-cuda`) :

1. **Engagement (`COMMIT_ITEM`)** : avant de connaître les modules de défi, le worker transmet et fige `n`, `bitlen`, `limbs`, `fibc_sha256` (et/ou `lucc_sha256`), `boundary_sha256` (`FIBTITAN-BOUNDARY-V1` / `FIBTITAN-LUCAS-BOUNDARY-V1` couvrant les `<= 8` limbes de queue et de tête), `sci` (`sci61`), les témoins internes `parent_cassini_ok`, `step_mod_ok`, `lucas_identity_ok` et la racine Merkle RFC 6962 (`merkle_root_sha256`).
2. **Défi CSPRNG (`CHALLENGE_ITEM`)** : une fois l'engagement reçu, l'hôte Go tire via `crypto/rand` entre **`16` et `32` nombres premiers distincts de 63 bits** dans $[2^{62}, 2^{63})$, hors de la liste noire `ForbiddenPrimes` (`42` constantes dont $M_1, M_2$ et les premiers courants), testés de manière **100 % déterministe** par Miller-Rabin sur les 7 bases de Sinclair (`{2, 325, 9375, 28178, 450775, 9780504, 1795265022}`) [[13]](../REFERENCES.md#ref-13).
3. **Preuve et contrôle (`PROOF_ITEM`)** : le worker réduit son résultat engagé modulo chaque premier $p_i$ (`fast_mod63.hpp`) et renvoie les résidus ; l'orchestrateur recalcule indépendamment $F(N) \bmod p_i$ (et $L(N) \bmod p_i$) en $O(\log N)$ dans `internal/oracle` et rejette immédiatement toute divergence (`ExitVerifyFail = 3`).

Probabilité de faux positif face à une corruption arbitraire du résultat : au plus $\prod_{i=1}^{k} p_i^{-1} < 2^{-62 \times 16} = 2^{-992}$ (et $< 2^{-1984}$ avec `32` premiers).

## 2. Vérifications analytiques indépendantes (`internal/oracle` & `internal/fibc`)

En complément des défis modulaires, chaque certificat et trame binaire subit quatre contrôles déterministes sans `float64` :

- **Longueur binaire exacte en virgule fixe Q128 (`ExactBitlen` / `ExactBitlenLucas`)** : évalue $\lfloor N \log_2 \varphi - \frac{1}{2}\log_2 5 \rfloor + 1$ (et $\lfloor N \log_2 \varphi \rfloor + 1$ pour Lucas, $N \ge 2$) sur 128 bits (`log2PhiHi:Lo`, `fracHalfLog2FiveHi:Lo`), exact sur tout $N \le 2{,}5 \times 10^{18}$.
- **Encadrement analytique de Binet `832` bits (`VerifyTopLimbsBinet` / `VerifyLucasTopLimbsBinet`)** [[10]](../REFERENCES.md#ref-10) : vérifie que les limbes de poids fort (`top_limbs`, jusqu'à `8` mots `uint64`) encadrent exactement $\varphi^N / \sqrt{5}$ (ou $\varphi^N$ pour Lucas).
- **Notation scientifique exacte $O(1)$ (`FormatScientific61`)** : arithmétique d'intervalles `bf768` (768 bits) sur table de puissances $10^{-2^j}$ (`61` paliers jusqu'à `MaxBitlen = 2^61`), précision `1..34` chiffres avec arrondi IEEE 754 *half-to-even* (25 fonctions verrouillées par AST SHA-256 contre `CPU/internal/fibc/sci61.go`).
- **Identité de Pell (`CheckPellIdentityMod`, `TitanCert v1.2`)** [[2]](../REFERENCES.md#ref-2) : vérifie $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$ sur tous les premiers de défi ainsi que la séparation stricte des clés JSON entre `v1`/`v1.1`, `v1.2 lucas` (`<= 4096 o`, `0` clé Fibonacci) et `v1.2 pair` (`<= 6144 o`).

## 3. Arbre de Merkle RFC 6962, Ed25519 et honnêteté épistémique (`SEC-CERT-01`)

- **Merkle en streaming $O(1)$ RAM (`internal/fibc/merkle.go`)** [[11]](../REFERENCES.md#ref-11) : découpe la trame binaire en blocs puissance de 2 de `1 MiB` à `64 MiB` (défaut `16 MiB`), hache les feuilles sous `"FIBTITAN-MERKLE-LEAF-V1"` et les nœuds internes sous `"FIBTITAN-MERKLE-NODE-V1"`, et génère des preuves d'inclusion logarithmiques `merkle_proof` (`--verify-merkle-chunk <idx>`).
- **Signature Ed25519 opt-in (`internal/oracle/ed25519.go`)** [[12]](../REFERENCES.md#ref-12) : signe le domaine `"FIBTITAN-SIG-V1"` concaténé au `cert_sha256` avec permissions de clé privée contrôlées (`0600` POSIX).
- **Distinction stricte des statuts de preuve (`SEC-CERT-01`)** :
  - Vérifier un `.cert.json` seul retourne **`CERT_CONSISTENT_NOT_E2E_PROOF`** (prouve la cohérence algébrique interne et la signature Ed25519 du certificat, sans prétendre avoir relu les octets du résultat complet).
  - Seule l'inspection intégrale d'un fichier `.fibc`, `.lucc` ou bi-trame `pair` avec nouveaux premiers de défi CSPRNG retourne **`VERIFIED_END_TO_END`**.

## 4. Vérificateur public WebAssembly hors-ligne (`cmd/titancert-wasm`)

[`cmd/titancert-wasm/verifier.go`](../../cmd/titancert-wasm/verifier.go) expose quatre primitives sans réseau au portail statique [`web/verifier/`](../../web/verifier/index.html) (`VerifyCertJSON`, `CompareCertsJSON`, `VerifyMerkleInclusionJSON` et l'automate de streaming `FrameVerifier`). Grâce à l'API navigateur `File.slice()` par tranches de `16 MiB`, un utilisateur peut vérifier localement un fichier `.fibc` ou `.lucc` de plusieurs dizaines de gigaoctets en **mémoire navigateur constante $O(1)$**, avec `0` serveur tiers, `0` CDN et `0` télémétrie.
