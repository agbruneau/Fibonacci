# Références bibliographiques — FibTitan (`GPU/`)

Bibliographie numérotée des algorithmes arithmétiques, Out-of-Core et cryptographiques implantés dans `GPU/`. Les documents de [`docs/algorithms/`](algorithms/) (dont [`COMPARISON.md`](algorithms/COMPARISON.md)) renvoient à ces entrées par `[n]` (par exemple [`REFERENCES.md#ref-1`](#ref-1)) ; [`ARCH.md`](ARCH.md) indexe cette bibliographie.

## Suites de Fibonacci et de Lucas

<a id="ref-1"></a>**[1]** D. Takahashi, « A fast algorithm for computing large Fibonacci numbers », *Information Processing Letters* 75(6), 2000, p. 243–246. DOI [10.1016/S0020-0190(00)00112-5](https://doi.org/10.1016/S0020-0190(00)00112-5).
Récurrence de doublage à 2 carrés par bit intérieur et 1 produit final utilisée dans `internal/fastpath` et `engines/common/takahashi_titan.hpp` ([`TAKAHASHI_LUCAS.md`](algorithms/TAKAHASHI_LUCAS.md)).

<a id="ref-2"></a>**[2]** D. E. Knuth, *The Art of Computer Programming*, Vol. 1 : *Fundamental Algorithms*, 3e éd., Addison-Wesley, 1997. ISBN 0-201-89683-4. §1.2.8 : puissances de la matrice $Q$, identités de doublage, identité de Cassini et relation de Lucas-Pell $L(N)^2 - 5F(N)^2 = 4(-1)^N$.

<a id="ref-3"></a>**[3]** E. Lucas, « Théorie des fonctions numériques simplement périodiques », *American Journal of Mathematics* 1(2–4), 1878, p. 184–240, 289–321. DOI [10.2307/2369308](https://doi.org/10.2307/2369308).
Fondements algébriques de la suite compagnon $L(N)$ et des identités de doublage $L(2k) = L(k)^2 - 2(-1)^k$ ([ADR-0002](adr/0002-lucas-lucc-titancert-v12.md)).

## Transformées NTT, Winograd, Bailey et arithmétique modulaire

<a id="ref-4"></a>**[4]** D. H. Bailey, « FFTs in external or hierarchical memory », *The Journal of Supercomputing* 4(1), 1990, p. 23–35. DOI [10.1007/BF00162341](https://doi.org/10.1007/BF00162341).
Décomposition matricielle à 4 étapes (colonnes → twiddles + transposition `32×33` sans conflit de banques → lignes) au cœur des kernels CUDA `k_bailey_*` (`engines/cuda/src/cuda_leaf_15smooth.cu`, [`NTT_15SMOOTH_GARNER.md`](algorithms/NTT_15SMOOTH_GARNER.md)) ; côté CPU, `engines/common/ntt_15smooth_3p64.hpp` applique une variante DIF/DIT tuilée en cache L1 (`L1_SUB_NTT_LEN = 4096`) avec fusion carré L1.

<a id="ref-5"></a>**[5]** S. Winograd, « On computing the discrete Fourier transform », *Mathematics of Computation* 32(141), 1978, p. 175–199. DOI [10.1090/S0025-5718-1978-0468306-4](https://doi.org/10.1090/S0025-5718-1978-0468306-4).
Transformées courtes à nombre minimal de multiplications utilisées pour les têtes `Winograd-3` (2 produits) et `Winograd-5` (5 produits) des longueurs `15-smooth` $M = r_0 \cdot 2^k$ ($r_0 \in \{1, 3, 5, 15\}$).

<a id="ref-6"></a>**[6]** P. L. Montgomery, « Modular multiplication without trial division », *Mathematics of Computation* 44(170), 1985, p. 519–521. DOI [10.1090/S0025-5718-1985-0777282-X](https://doi.org/10.1090/S0025-5718-1985-0777282-X).
Réduction modulaire sans division appliquée aux premiers $P_2 = 2^{64} - 2^{40} + 1$ et $P_3 = 2^{64} - 241\cdot 2^{32} + 1$ (`engines/common/primes_3p64.hpp`), en complément de la réduction de Solinas sur le premier de Goldilocks $P_1 = 2^{64} - 2^{32} + 1$, ainsi qu'aux réductions 63 bits (`internal/fibc/fibc.go`, `internal/oracle/oracle.go`, `engines/common/fast_mod63.hpp`).

<a id="ref-7"></a>**[7]** H. L. Garner, « The residue number system », *IRE Transactions on Electronic Computers* EC-8(2), 1959, p. 140–147. DOI [10.1109/TEC.1959.5219515](https://doi.org/10.1109/TEC.1959.5219515).
Algorithme de reconstruction CRT à base mixte utilisé dans `garner_192_fast` (`engines/common/garner_192.hpp`) et dans les kernels GPU `k_gpu_garner_local` / `k_gpu_carry_*`.

## Multiplication Out-of-Core Toom-Cook

<a id="ref-8"></a>**[8]** A. L. Toom, « The complexity of a scheme of functional elements realizing the multiplication of integers », *Soviet Mathematics – Doklady* 4, 1963, p. 714–716 (trad. de *Doklady Akademii Nauk SSSR* 150(3), 1963, p. 496–498) ; S. A. Cook, *On the Minimum Computation Time of Functions*, thèse de doctorat, Harvard University, 1966.
Schéma d'évaluation-interpolation polynomiale généralisé aux arités `Toom-2..Toom-6` dans `engines/common/toom_ooc.hpp` et `internal/sysinfo/toom.go` ([`OUT_OF_CORE_TOOM.md`](algorithms/OUT_OF_CORE_TOOM.md)).

<a id="ref-9"></a>**[9]** M. Bodrato, « Towards optimal Toom-Cook multiplication for univariate and multivariate polynomials in characteristic 2 and 0 », *WAIFI 2007*, LNCS 4547, Springer, 2007, p. 116–133. DOI [10.1007/978-3-540-73074-3_10](https://doi.org/10.1007/978-3-540-73074-3_10).
Séquences d'interpolation exactes et divisions par inverses impairs modulo $2^{64}$ (`INV_MOD64_{3,5,15,45,1575,7875}`) sur `SignedSlab`.

<a id="ref-10"></a>**[10]** R. P. Brent et P. Zimmermann, *Modern Computer Arithmetic*, Cambridge University Press, 2010. DOI [10.1017/CBO9780511921698](https://doi.org/10.1017/CBO9780511921698).
Référence générale pour le découpage Toom déséquilibré, l'arithmétique d'intervalles en haute précision (`bf768` dans `internal/fibc/sci61.go`) et l'encadrement analytique de Binet 832 bits (`internal/oracle/{oracle,lucas}.go`).

## Cryptographie, primalité et arbres de Merkle

<a id="ref-11"></a>**[11]** B. Laurie, A. Langley et E. Kasper, *Certificate Transparency*, IETF RFC 6962, juin 2013, §2.1 « Merkle Hash Trees ». <https://www.rfc-editor.org/rfc/rfc6962>.
Structure d'arbre de Merkle binaire en streaming à séparation de domaine feuille/nœud adaptée dans `internal/fibc/merkle.go` et `engines/common/sha256_sci61.hpp` (`FIBTITAN-MERKLE-LEAF-V1` / `FIBTITAN-MERKLE-NODE-V1`).

<a id="ref-12"></a>**[12]** S. Josefsson et I. Liusvaara, *Edwards-Curve Digital Signature Algorithm (EdDSA)*, IETF RFC 8032, janvier 2017. <https://www.rfc-editor.org/rfc/rfc8032>.
Signature Ed25519 déterministe utilisée pour sceller `TitanCert v1.1/v1.2` (`FIBTITAN-SIG-V1`, `internal/oracle/ed25519.go`) et les checkpoints signés (`FIBTITAN-CKPT-SIG-V1`, `internal/cli/checkpoint.go`).

<a id="ref-13"></a>**[13]** M. O. Rabin, « Probabilistic algorithm for testing primality », *Journal of Number Theory* 12(1), 1980, p. 128–138. DOI [10.1016/0022-314X(80)90084-0](https://doi.org/10.1016/0022-314X(80)90084-0) ; base déterministe à 7 témoins de J. Sinclair (`{2, 325, 9375, 28178, 450775, 9780504, 1795265022}`, <https://miller-rabin.appspot.com/>) couvrant exactement tout entier non signé de 64 bits dans `oracle.IsPrime64` ([`TITANCERT_ORACLE.md`](algorithms/TITANCERT_ORACLE.md)).

<a id="ref-14"></a>**[14]** NIST, *Secure Hash Standard (SHS)*, FIPS PUB 180-4, août 2015. DOI [10.6028/NIST.FIPS.180-4](https://doi.org/10.6028/NIST.FIPS.180-4).
Spécification SHA-256 implantée avec accélération matérielle `SHA-NI` (`x86_64`) et `ARMv8.2 +crypto` (`aarch64`) dans `engines/common/sha256_sci61.hpp`, ainsi qu'en Go via `crypto/sha256` (`internal/fibc`, `internal/oracle`).
