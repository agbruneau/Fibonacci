# References

Numbered bibliography for the arithmetic, sequence, and cryptographic algorithms implemented in FibCalc (`CPU/`). Other pages cite an entry as `[n]`, linking to its anchor here (for example [`REFERENCES.md#ref-1`](#ref-1)). For platform-level solution architecture and formal-verification references, see `Docs/REFERENCES.md`; for GPU/Out-of-Core Toom-Cook references, see `GPU/docs/REFERENCES.md`.

## Integer Multiplication & Transforms

<a id="ref-1"></a>**[1]** A. Schönhage and V. Strassen, "Schnelle Multiplikation großer Zahlen",
*Computing* 7(3–4), 1971, pp. 281–292. DOI [10.1007/BF02242355](https://doi.org/10.1007/BF02242355).
The Fermat-ring FFT multiplication implemented in Tier 2 of `internal/arith`, achieving $O(n \log n \log \log n)$ via recursive bump-hosted negacyclic FFT above `DefaultFermatRecLimbs = 704` limbs ([`FFT.md § Complexity Analysis`](algorithms/FFT.md#complexity-analysis), [`BIGFFT.md`](algorithms/BIGFFT.md)).

<a id="ref-2"></a>**[2]** D. Harvey and J. van der Hoeven, "Integer multiplication in time O(n log n)",
*Annals of Mathematics* 193(2), 2021, pp. 563–617. DOI [10.4007/annals.2021.193.2.4](https://doi.org/10.4007/annals.2021.193.2.4).
The theoretical $O(n \log n)$ bound. Not implemented here.

<a id="ref-3"></a>**[3]** A. Karatsuba and Yu. Ofman, "Multiplication of many-digital numbers by automatic computers", *Doklady Akademii Nauk SSSR* 145(2), 1962, pp. 293–294 (in Russian). Math-Net.Ru record <http://mi.mathnet.ru/dan26729>.
The $\Theta(n^{\log_2 3}) \approx \Theta(n^{1.585})$ divide-and-conquer algorithm used in Tier 1 of `internal/arith` (`karatsuba.go`: `karatsubaThreshold = 40` limbs for multiplication, `karatsubaSqrThreshold = 80` limbs for squaring) and in 1-level Compact NTT (`N/2`).

<a id="ref-4"></a>**[4]** J. W. Cooley and J. W. Tukey, "An algorithm for the machine calculation of complex Fourier series", *Mathematics of Computation* 19(90), 1965, pp. 297–301. DOI [10.1090/S0025-5718-1965-0178586-1](https://doi.org/10.1090/S0025-5718-1965-0178586-1).
The radix-2 / radix-4 decimation-in-frequency and decimation-in-time butterfly decomposition over $\mathbb{Z}/(2^{n'}+1)$ (Tier 2 Fermat FFT) and prime fields $\mathbb{Z}/P_i\mathbb{Z}$ (Tier 3 NTT; combined with Bailey's 4-step structure [[16]](#ref-16)).

## Matrix Multiplication

<a id="ref-5"></a>**[5]** V. Strassen, "Gaussian elimination is not optimal", *Numerische Mathematik* 13(4), 1969, pp. 354–356. DOI [10.1007/BF02165411](https://doi.org/10.1007/BF02165411).
Seven products for a 2×2 matrix product instead of eight ([`MATRIX.md`](algorithms/MATRIX.md)).

<a id="ref-6"></a>**[6]** S. Winograd, "On multiplication of 2 × 2 matrices", *Linear Algebra and its Applications* 4(4), 1971, pp. 381–388. DOI [10.1016/0024-3795(71)90009-7](https://doi.org/10.1016/0024-3795(71)90009-7).
Seven multiplications with 15 additions/subtractions — the fallback in `internal/fib/matrix_ops.go` (`multiplyMatrixStrassen`, skipping $P_1$ when $S_2 = 0$ or $S_6 = 0$).

## Fibonacci & Lucas Numbers

<a id="ref-7"></a>**[7]** D. Takahashi, "A fast algorithm for computing large Fibonacci numbers",
*Information Processing Letters* 75(6), 2000, pp. 243–246. DOI [10.1016/S0020-0190(00)00112-5](https://doi.org/10.1016/S0020-0190(00)00112-5).
Doubling through $F(k)$ and $F(k-1)$ with two squarings per interior bit and one final product ([`FAST_DOUBLING.md`](algorithms/FAST_DOUBLING.md)).

<a id="ref-8"></a>**[8]** D. E. Knuth, *The Art of Computer Programming*, Vol. 1: *Fundamental Algorithms*, 3rd ed., Addison-Wesley, Reading, MA, 1997. ISBN 0-201-89683-4. §1.2.8: Q-matrix powers, doubling identities, Cassini's identity, and Lucas-Pell relation.

<a id="ref-9"></a>**[9]** D. E. Knuth, *The Art of Computer Programming*, Vol. 2: *Seminumerical Algorithms*, 3rd ed., Addison-Wesley, Reading, MA, 1997. ISBN 0-201-89684-2. §4.3.3 (fast multiplication) and §4.6.3 (binary exponentiation).

## Surveys and Reference Implementations

<a id="ref-10"></a>**[10]** R. P. Brent and P. Zimmermann, *Modern Computer Arithmetic*, Cambridge Monographs on Applied and Computational Mathematics 18, Cambridge University Press, 2010. DOI [10.1017/CBO9780511921698](https://doi.org/10.1017/CBO9780511921698).
Chapter 2, "Modular arithmetic and the FFT" (pp. 47–78), high-precision interval arithmetic (`bf768` in `internal/fibc/sci61.go`), and Binet bounds.

<a id="ref-11"></a>**[11]** *GNU MP: The GNU Multiple Precision Arithmetic Library*, manual for version 6.3.0. §15.1.6 "FFT Multiplication", <https://gmplib.org/manual/FFT-Multiplication>; §15.7.4 "Fibonacci Numbers", <https://gmplib.org/manual/Fibonacci-Numbers-Algorithm>.

<a id="ref-12"></a>**[12]** R. Oudompheng, `bigfft` — BSD-3-Clause Fermat-ring FFT implementation (<https://github.com/remyoudompheng/bigfft>, commit `24d4a6f8daec`), upstream origin of the 6 derived Tier 2 Fermat FFT files in `internal/arith` (license preserved in [`internal/arith/LICENSE`](../internal/arith/LICENSE) and [`NOTICE`](../NOTICE); see [`BIGFFT.md § Provenance`](algorithms/BIGFFT.md#provenance)).

<a id="ref-13"></a>**[13]** The Go Authors, package `math/big`, `src/math/big/natmul.go` and `arith.go` (`go1.26.1`). Reference for Tier 1 Schoolbook/Karatsuba thresholds (`12`/`40`/`80` limbs) and multi-word arithmetic kernel semantics (`NOTICE`); `math/big` itself is excluded from `internal/{arith,fib,cli}` and `cmd/fibcalc` per [ADR-0019](adr/0019-native-uint64-stateless-rewrite.md).

<a id="ref-14"></a>**[14]** Project Nayuki, "Fast Fibonacci algorithms", <https://www.nayuki.io/page/fast-fibonacci-algorithms>.

## Software Engineering

<a id="ref-15"></a>**[15]** S. Shahsavan, *Building Enterprise Projects with Go: Clarity at Scale in Production-Grade Go Systems*, Apress, 2026. ISBN 979-8-8688-2369-5. DOI [10.1007/979-8-8688-2370-1](https://doi.org/10.1007/979-8-8688-2370-1).

## 4-Step NTT, Modular Arithmetic & Lucas Recurrences

<a id="ref-16"></a>**[16]** D. H. Bailey, "FFTs in external or hierarchical memory", *The Journal of Supercomputing* 4(1), 1990, pp. 23–35. DOI [10.1007/BF00162341](https://doi.org/10.1007/BF00162341).
4-step strip-mined L2-fused matrix decomposition (columns → twiddle multiply & transpose → rows) implemented in `internal/arith/ntt_4step.go` for Tier 3 5-smooth NTT ([`BIGFFT.md`](algorithms/BIGFFT.md), [`FFT.md`](algorithms/FFT.md)).

<a id="ref-17"></a>**[17]** P. L. Montgomery, "Modular multiplication without trial division", *Mathematics of Computation* 44(170), 1985, pp. 519–521. DOI [10.1090/S0025-5718-1985-0777282-X](https://doi.org/10.1090/S0025-5718-1985-0777282-X).
Division-free modular reduction used for NTT prime $P_3 = 2^{64} - 241\cdot 2^{32} + 1$ (`internal/arith/ntt_primes.go`), 2-way interleaved 63-bit Horner reduction in `internal/fibc/reduce.go` (`ReduceModPrimes`), and odd-modulus doubling/primality in `internal/cert/oracle.go`.

<a id="ref-18"></a>**[18]** H. L. Garner, "The residue number system", *IRE Transactions on Electronic Computers* EC-8(2), 1959, pp. 140–147. DOI [10.1109/TEC.1959.5219515](https://doi.org/10.1109/TEC.1959.5219515).
Mixed-radix Chinese Remainder Theorem reconstruction implemented as 2-pass parallel 192-bit Garner CRT directly into `[]uint64` (`internal/arith/ntt_3p64.go`, `ntt_ref.go`, `ntt_{amd64,arm64}.s`; formally verified by Z3 in `formal/smt/garner_192.smt2`).

<a id="ref-19"></a>**[19]** E. Lucas, "Théorie des fonctions numériques simplement périodiques", *American Journal of Mathematics* 1(2–4), 1878, pp. 184–240, 289–321. DOI [10.2307/2369308](https://doi.org/10.2307/2369308).
Algebraic foundations of the companion Lucas sequence $L(N)$, linear derivation $L(N) = 2F(N+1) - F(N)$, and the Pell identity $L(N)^2 - 5F(N)^2 = 4(-1)^N$ enforced across `internal/fib`, `internal/fibc` (`"LUCC"` v1), and `internal/cert` (`TitanCert v1.2`).

## Cryptography, Primality & Merkle Trees

<a id="ref-20"></a>**[20]** B. Laurie, A. Langley, and E. Kasper, *Certificate Transparency*, IETF RFC 6962, June 2013, §2.1 "Merkle Hash Trees". <https://www.rfc-editor.org/rfc/rfc6962>.
Streaming binary Merkle tree with leaf/node domain separation (`FIBTITAN-MERKLE-LEAF-V1` / `FIBTITAN-MERKLE-NODE-V1`) and right promotion (CVE-2012-2459 immune) in `internal/fibc/merkle.go`.

<a id="ref-21"></a>**[21]** S. Josefsson and I. Liusvaara, *Edwards-Curve Digital Signature Algorithm (EdDSA)*, IETF RFC 8032, January 2017. <https://www.rfc-editor.org/rfc/rfc8032>.
Deterministic Ed25519 signature scheme (`FIBTITAN-SIG-V1`) used to sign and verify `TitanCert v1.1/v1.2` in `internal/cert/ed25519.go`.

<a id="ref-22"></a>**[22]** NIST, *Secure Hash Standard (SHS)*, FIPS PUB 180-4, August 2015. DOI [10.6028/NIST.FIPS.180-4](https://doi.org/10.6028/NIST.FIPS.180-4).
SHA-256 specification underlying `"FIBC"`/`"LUCC"` frame digests, `BoundarySHA256`, Merkle trees, and `TitanCert` transcript sealing (`ComputeSHA256`).

<a id="ref-23"></a>**[23]** M. O. Rabin, "Probabilistic algorithm for testing primality", *Journal of Number Theory* 12(1), 1980, pp. 128–138. DOI [10.1016/0022-314X(80)90084-0](https://doi.org/10.1016/0022-314X(80)90084-0); paired with J. Sinclair's 7-base deterministic Miller-Rabin set `{2, 325, 9375, 28178, 450775, 9780504, 1795265022}` (<https://miller-rabin.appspot.com/>), exact for every 64-bit unsigned integer in `internal/cert/oracle.go::IsPrime64`.
