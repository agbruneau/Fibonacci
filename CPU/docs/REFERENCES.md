# References

Numbered bibliography for the algorithm documentation. Other pages cite an entry as `[n]`, linking to its anchor here (for example [`REFERENCES.md#ref-1`](#ref-1)).

## Integer multiplication

<a id="ref-1"></a>**[1]** A. Schönhage and V. Strassen, "Schnelle Multiplikation großer Zahlen",
*Computing* 7(3–4), 1971, pp. 281–292. DOI [10.1007/BF02242355](https://doi.org/10.1007/BF02242355).
The Fermat-ring FFT multiplication implemented in Tier 2 of `internal/arith`, achieving $O(n \log n \log \log n)$ via recursive bump-hosted negacyclic FFT above `704` limbs ([FFT.md § Complexity Analysis](algorithms/FFT.md#complexity-analysis)).

<a id="ref-2"></a>**[2]** D. Harvey and J. van der Hoeven, "Integer multiplication in time O(n log n)",
*Annals of Mathematics* 193(2), 2021, pp. 563–617. DOI [10.4007/annals.2021.193.2.4](https://doi.org/10.4007/annals.2021.193.2.4).
The theoretical $O(n \log n)$ bound. Not implemented here.

<a id="ref-3"></a>**[3]** A. Karatsuba and Yu. Ofman, "Multiplication of many-digital numbers by automatic computers", *Doklady Akademii Nauk SSSR* 145(2), 1962, pp. 293–294 (in Russian). Math-Net.Ru record <http://mi.mathnet.ru/dan26729>.
The $\Theta(n^{\log_2 3}) \approx \Theta(n^{1.585})$ divide-and-conquer multiplication used in Tier 1 of `internal/arith` (`karatsuba.go`, threshold `40` / `80` limbs) and in Compact NTT (`N/2`).

<a id="ref-4"></a>**[4]** J. W. Cooley and J. W. Tukey, "An algorithm for the machine calculation of complex Fourier series", *Mathematics of Computation* 19(90), 1965, pp. 297–301. DOI [10.1090/S0025-5718-1965-0178586-1](https://doi.org/10.1090/S0025-5718-1965-0178586-1).
The radix-2 transform structure over $\mathbb{Z}/(2^{n'}+1)$ and 4-step Bailey decomposition for the 3-prime 64-bit NTT.

## Matrix multiplication

<a id="ref-5"></a>**[5]** V. Strassen, "Gaussian elimination is not optimal", *Numerische Mathematik* 13(4), 1969, pp. 354–356. DOI [10.1007/BF02165411](https://doi.org/10.1007/BF02165411).
Seven products for a 2×2 matrix product instead of eight.

<a id="ref-6"></a>**[6]** S. Winograd, "On multiplication of 2 × 2 matrices", *Linear Algebra and its Applications* 4(4), 1971, pp. 381–388. DOI [10.1016/0024-3795(71)90009-7](https://doi.org/10.1016/0024-3795(71)90009-7).
Seven multiplications with 15 additions/subtractions — the fallback in `internal/fib/matrix_ops.go`.

## Fibonacci numbers

<a id="ref-7"></a>**[7]** D. Takahashi, "A fast algorithm for computing large Fibonacci numbers",
*Information Processing Letters* 75(6), 2000, pp. 243–246. DOI [10.1016/S0020-0190(00)00112-5](https://doi.org/10.1016/S0020-0190(00)00112-5).
Doubling through $F(k)$ and $F(k-1)$ with two squarings per interior bit and one final product ([FAST_DOUBLING.md](algorithms/FAST_DOUBLING.md)).

<a id="ref-8"></a>**[8]** D. E. Knuth, *The Art of Computer Programming*, Vol. 1: *Fundamental Algorithms*, 3rd ed., Addison-Wesley, Reading, MA, 1997. ISBN 0-201-89683-4. §1.2.8: Q-matrix powers, doubling identities, and Cassini's identity.

<a id="ref-9"></a>**[9]** D. E. Knuth, *The Art of Computer Programming*, Vol. 2: *Seminumerical Algorithms*, 3rd ed., Addison-Wesley, Reading, MA, 1997. ISBN 0-201-89684-2. §4.3.3 (fast multiplication) and §4.6.3 (binary exponentiation).

## Surveys and reference implementations

<a id="ref-10"></a>**[10]** R. P. Brent and P. Zimmermann, *Modern Computer Arithmetic*, Cambridge Monographs on Applied and Computational Mathematics 18, Cambridge University Press, 2010. DOI [10.1017/CBO9780511921698](https://doi.org/10.1017/CBO9780511921698).
Chapter 2, "Modular arithmetic and the FFT" (pp. 47–78).

<a id="ref-11"></a>**[11]** *GNU MP: The GNU Multiple Precision Arithmetic Library*, manual for version 6.3.0. §15.1.6 "FFT Multiplication", <https://gmplib.org/manual/FFT-Multiplication>; §15.7.4 "Fibonacci Numbers", <https://gmplib.org/manual/Fibonacci-Numbers-Algorithm>.

<a id="ref-12"></a>**[12]** R. Oudompheng, `bigfft` — BSD-3-Clause Fermat-ring FFT implementation (<https://github.com/remyoudompheng/bigfft>), upstream origin of Tier 2 Fermat FFT in `internal/arith`.

<a id="ref-13"></a>**[13]** The Go Authors, package `math/big`, `src/math/big/natmul.go` (`go1.26.1`). Historical comparison reference for Tier 1 Schoolbook/Karatsuba thresholds (`12/40/80`).

<a id="ref-14"></a>**[14]** Project Nayuki, "Fast Fibonacci algorithms", <https://www.nayuki.io/page/fast-fibonacci-algorithms>.

## Software engineering

<a id="ref-15"></a>**[15]** S. Shahsavan, *Building Enterprise Projects with Go: Clarity at Scale in Production-Grade Go Systems*, Apress, 2026. ISBN 979-8-8688-2369-5. DOI [10.1007/979-8-8688-2370-1](https://doi.org/10.1007/979-8-8688-2370-1).
