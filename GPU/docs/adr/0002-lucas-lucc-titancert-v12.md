# ADR-0002 : Suite de Lucas $L(N)$, trame binaire `LUCC` v1 et attestation `TitanCert v1.2` (`GPU/`, J6 · `v1.6.0`)

- **Statut** : Accepté et normatif (jalon `J6` · `v1.6.0`, issu des spécifications historiques `PRD.md` v1.2.0 / `PLAN.md` lot `P7` du jalon `J6`, désormais archivées)
- **Date** : 2026-12-28 (commit `ae15c68`, aligné monorepo `agbruneau/Fibonacci`, module `GPU/`)
- **Module Go** : `github.com/agbruneau/Fib/GPU` (`go 1.26.1`, `0` dépendance tierce, `0` `go.sum`)
- **Références normatives** : [ADR-0001](0001-architecture-fibtitan.md) · [`GPU/README.md`](../../README.md) · [`TAKAHASHI_LUCAS.md`](../algorithms/TAKAHASHI_LUCAS.md) · [`TITANCERT_ORACLE.md`](../algorithms/TITANCERT_ORACLE.md) · [`INDEX.md`](../audits/INDEX.md) · [`README.md` (racine)](../../../README.md) · [`Docs/adr/README.md`](../../../Docs/adr/README.md)

## 1. Contexte et objectifs

La suite de Lucas $L(N)$ ($L(0)=2$, $L(1)=1$, $L(N)=L(N-1)+L(N-2)$) partage la même récurrence linéaire que Fibonacci $F(N)$ et vérifie l'identité algébrique de Pell $L(N)^2 - 5F(N)^2 = 4(-1)^N$ ainsi que $L(N) = 2F(N+1) - F(N)$.

L'objectif du jalon `J6` (`v1.6.0`) est d'exposer `--sequence <fib|lucas|pair>` de bout en bout sur les `4` régimes ($\mathcal{R}_0$, $\mathcal{R}_1$, $\mathcal{R}_2$, $\mathcal{R}_3$ Out-of-Core) et les `2` workers natifs (`fibtitan-cpu`, `fibtitan-cuda`), tout en garantissant :

1. **Immuabilité absolue de `FIBC` v1 et `TitanCert v1 / v1.1`** : aucun octet ni champ existant en mode `--sequence fib` (défaut) ne change.
2. **Séparation cryptographique stricte** entre Fibonacci (`FIBC` v1) et Lucas (`LUCC` v1), tant sur les en-têtes binaires que sur les domaines SHA-256 et les clés JSON de `TitanCert v1.2`.
3. **Préservation du DAG Clean Architecture** : aucune nouvelle arête ni aucun nouveau paquet au jalon `J6` (`10` paquets / `11` arêtes / `4` feuilles pures au jalon `J6`, ensuite étendu à `11` paquets / `13` arêtes / `4` feuilles pures au jalon `J7` / `v2.0.0` par `cmd/titancert-wasm` ; feuilles pures `internal/dag`, `internal/fibc`, `internal/oracle`, `internal/sysinfo`), `0` nouvelle dépendance et `0` `unsafe` supplémentaire.

## 2. Format binaire canonique `LUCC` v1

### 2.1 Structure de trame (`24 + 8*L` octets, little-endian)

| Champ | Décalage | Taille | Type et invariant |
|---|---:|---:|---|
| `Magic` | `0` | `4 o` | ASCII exact `"LUCC"` (`0x4c 0x55 0x43 0x43`) |
| `Version` | `4` | `4 o` | `uint32` LE = `1` |
| `N` | `8` | `8 o` | `uint64` LE (borné à $[0, 2{,}5 \times 10^{18}]$ par `oracle.MaxSupportedIndex`) |
| `Bitlen` | `16` | `8 o` | `uint64` LE $\in [1, 2^{61}]$ (**jamais `0`**, car $L(N) \ge 1$ pour tout $N \ge 0$) |
| `Limbs` | `24` | `8*L o` | $L = \lceil \text{Bitlen} / 64 \rceil$ mots `uint64` LE LSW→MSW normalisés (longueur binaire `bits.Len64` du dernier limbe exactement égale à `Bitlen - 64*(L-1)`) |

- **Séparation de domaine** : `LucasBoundaryDomain = "FIBTITAN-LUCAS-BOUNDARY-V1"`, strictement disjoint de `BoundaryDomain = "FIBTITAN-BOUNDARY-V1"`.
- **Mode `pair`** : flux séquentiel bi-trame composé d'une trame `FIBC` v1 suivie immédiatement d'une trame `LUCC` v1 pour le même indice $N$ (inspectable en RAM $O(1)$ par `fibc.InspectMixedFrameStream` et `fibtitan verify`).

### 2.2 Six vecteurs étalons figés (`contracts/lucas_*.lucc`)

| Fichier | $N$ | $L(N)$ | `Bitlen` | `Limbs` | Taille | `SHA-256` |
|---|---:|---|---:|---:|---:|---|
| `lucas_0.lucc` | `0` | `2` | `2` | `1` | `32 o` | `4235ada0e1c6eb91158c30e0d04e02d33943f13c5b8ec7b211b730e25976d156` |
| `lucas_1.lucc` | `1` | `1` | `1` | `1` | `32 o` | `7aec85ac944b7adcc4d325dbc74fdeb8a317d0ff3d9ab97ee33711cdcae39062` |
| `lucas_2.lucc` | `2` | `3` | `2` | `1` | `32 o` | `81fb8d68a670375be5f61ee84d23b771d1e4b597033fe7b20b93af6e2f1052b0` |
| `lucas_10.lucc` | `10` | `123` | `7` | `1` | `32 o` | `89576a3f1a41cc622573a869f251db827d9a797cd0f8eafb3dee7a9cb91d3e8b` |
| `lucas_92.lucc` | `92` | `16860207025497407047` | `64` | `1` | `32 o` | `e03abfd1e476281d84b2eba3a8e4379ae19199849b24164c62dfbb0a2dd0283f` |
| `lucas_93.lucc` | `93` | `27280388024614569596` | `65` | `2` | `40 o` | `d00efd1260458d98c87bdc99a476def29b79edaa61d093c953a0db741647660f` |

Note de borne : $L(92) < 2^{64} < L(93)$ (`65` bits, `2` limbes `[8833643950905017980, 1]`), d'où la limite de registre $\mathcal{R}_0$ à $N \le 92$ en modes `lucas` et `pair` (contre $N \le 93$ pour Fibonacci).

## 3. Schéma cryptographique `TitanCert v1.2`

- **Version et domaine** : `cert_version = "titancert-v1.2"`, `CertDomainV12 = "FIBTITAN-CERT-V1.2"`, signature Ed25519 sur `SigDomainV1 || pubkey(32 o) || cert_sha256(32 o)` avec `SigDomainV1 = "FIBTITAN-SIG-V1"` (prise en charge sur `v1.1` et `v1.2`).
- **Plafonds JSON stricts** : `MaxCertJSONBytes = 4096` octets (`v1`, `v1.1` et `v1.2` mode `lucas`), `MaxCertPairJSONBytes = 6144` octets (`v1.2` mode `pair`).
- **Clés ajoutées (`omitempty`, `11` champs)** : `sequence` (`"lucas" | "pair"`), `lucas_bitlen`, `lucas_limbs`, `lucc_sha256`, `lucas_boundary_sha256`, `lucas_low_limbs`, `lucas_top_limbs`, `lucas_sci`, `lucas_residues`, `lucas_merkle_root_sha256`, `lucas_identity_ok` (`*bool`, non-nil `*true` obligatoire en `v1.2`, interdit en `v1`/`v1.1`).
- **Séparation stricte des clés JSON** :
  - En `v1` / `v1.1` : `0` clé `sequence`, `lucas_*` ou `lucc_sha256`.
  - En `v1.2` `sequence == "lucas"` : **`0` clé Fibonacci** (`bitlen`, `limbs`, `fibc_sha256`, `boundary_sha256`, `low_limbs`, `top_limbs`, `sci`, `residues`, `merkle_root_sha256`), vérifiée sur le JSON brut avant désérialisation stricte (`DisallowUnknownFields` dans `oracle.ParseCertJSON` / `oracle.VerifyCertJSON`) et imposée à la sérialisation par `TitanCertificate.MarshalJSON`.
  - En `v1` / `v1.1` / `v1.2 pair` : `"bitlen": 0, "limbs": 0` est préservé pour $F(0)$.
- **Transcript `ComputeCertSHA256` (`v1.2`)** : domaine `"FIBTITAN-CERT-V1.2"`, préfixe commun (`CertVersion..Residues`), bloc `v1.1 || v1.2` (`MerkleChunkBytes`, `MerkleRootSHA256`, `*PeakDiskBytes`, `*RAMPeakBytes`, `*ElapsedMS`, `*LocalCUCost`), puis bloc `v1.2` (`Sequence`, `LucasBitlen`, `LucasLimbs`, `LUCCSHA256`, `LucasBoundarySHA256`, `LucasLowLimbs`, `LucasTopLimbs`, `LucasSci`, `LucasResidues`, `LucasMerkleRootSHA256`, `LucasIdentityOK`).

## 4. Oracle mathématique et algorithmes natifs (`R0`–`R3`)

- **Longueur binaire exacte Q128 (`0 float64`)** : `ExactBitlenLucas(0) = 2` et `ExactBitlenLucas(n >= 1) = floor(n * log2(phi)) + 1` (dont `L(1) = 1` sur `1` bit) via les constantes 128 bits `log2PhiHi` / `log2PhiLo`.
- **Vérification des limbes de tête (`VerifyLucasTopLimbsBinet`)** : valeur exacte sur `1` limbe pour $N \le 92$ et développement de Binet `832` bits ($\varphi^N$ sans division par $\sqrt{5}$) pour $N \ge 93$.
- **Identité de Pell modulaire (`CheckPellIdentityMod`)** : $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{p_i}$ vérifiée sur les modules témoins fixes $M_1 = 2^{63} - 25$ et $M_2 = 2^{62} - 57$ ainsi que sur chacun des `16..32` premiers CSPRNG du protocole `Commit-Then-Challenge`.
- **Pas final unifié à `1` produit (`R1` / `R2` / `R3`)** à partir de $(F(k), F(k+1))$ ($k = \lfloor N/2 \rfloor$) :
  - $N = 2k$ (pair) : $L(2k) = L(k)^2 - 2(-1)^k$ (`1` carré pur `is_square = true`, libérant $F(k)$ et $F(k+1)$ avant l'élévation au carré ; pic disque OOC `<=` Fibonacci).
  - $N = 2k+1$ (impair) : $L(2k+1) = L(k)\cdot L(k+1) - (-1)^k$ avec $L(k+1) = 2F(k) + F(k+1)$ (`1` produit, libérant $F(k)$ et $F(k+1)$ dès la préparation).
  - Mode `pair` : `2` produits au total ($F(N)$ puis $L(N)$) en conservant $L(k)$ (et $L(k+1)$ si $N$ est impair) entre les deux passes ; en $\mathcal{R}_3$ Out-of-Core (prise en compte du surcoût disque bi-trame, réf. `RSK-PGM-11`), [`sysinfo.PlanExecution`](../../internal/sysinfo/plan.go) comptabilise la dalle Fibonacci conservée pendant la passe Lucas ainsi que la taille bi-trame dans `ResultBytes`, `PeakDiskBytes` et `EstimatedTBWGiB`.
- **Protocole IPC JSONL v4** : champ optionnel `INIT.sequence` (omis pour `"fib"`), champs `lucc_sha256` et `lucas_*` dans `COMMIT_ITEM`, champ `lucas_residues` dans `PROOF_ITEM`, toutes les lignes bornées strictement à `<= 4096 o` (`MaxLineBytes`, `~1 735 o` max pour `COMMIT_ITEM` en `pair`), rejet explicite validé par témoins négatifs (réf. `PROTO-04`) de toute valeur inconnue.

## 5. Preuves, vérification et suivi

- **Fichiers d'implantation** : [`internal/fibc/lucc.go`](../../internal/fibc/lucc.go), [`internal/oracle/lucas.go`](../../internal/oracle/lucas.go), [`internal/fastpath/lucas.go`](../../internal/fastpath/lucas.go), [`internal/protocol/lucas.go`](../../internal/protocol/lucas.go), [`internal/sysinfo/plan.go`](../../internal/sysinfo/plan.go), [`engines/common/takahashi_titan.hpp`](../../engines/common/takahashi_titan.hpp), [`engines/common/jsonl_v4.hpp`](../../engines/common/jsonl_v4.hpp).
- **Portes mécaniques et interopérabilité** : vecteurs figés verrouillés par `GoldenVectorsAligned` dans [`scripts/verify_invariants.go` (racine)](../../../scripts/verify_invariants.go), parité AST et schéma `CPU/` ↔ `GPU/` dans [`scripts/verify_docs.go` (racine)](../../../scripts/verify_docs.go) (Règle 7), suites unitaires et de contrat [`internal/fibc/lucc_test.go`](../../internal/fibc/lucc_test.go), [`internal/oracle/lucas_test.go`](../../internal/oracle/lucas_test.go), [`contracts/cli_contract_test.go`](../../contracts/cli_contract_test.go) et interopérabilité croisée [`scripts/test-interop.sh` (racine)](../../../scripts/test-interop.sh) / [`scripts/test-interop.ps1` (racine)](../../../scripts/test-interop.ps1).
- **Suivi jalon `J7` (`v2.0.0`, `2026-12-28`)** : prise en charge native de `TitanCert v1.2` et du streaming `.lucc` / `pair` par tranches `16 MiB` dans le vérificateur public WebAssembly hors-ligne [`cmd/titancert-wasm/verifier.go`](../../cmd/titancert-wasm/verifier.go).
