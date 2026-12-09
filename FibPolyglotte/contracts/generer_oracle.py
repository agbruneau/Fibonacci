"""Génère l'oracle binaire canonique F(0) … F(2000) au format « FIBC » v1 par la formule de Binet en virgule fixe binaire.

La formule F(n) = round(φⁿ / √5) en entier binaire pur (math.isqrt, zéro base 10, zéro decimal)
est indépendante des trois algorithmes testés (iterative, matrix, fast).
Le test de contrat vérifie ensuite la table par la définition seule (ORA-04, ORA-05).
Le format de sortie est une concaténation directe de 2 001 trames « FIBC » v1 little-endian.
"""

from math import isqrt
from pathlib import Path
import struct

# F(2000) compte 1 388 bits; 2 048 bits fractionnaires laissent > 600 bits de marge sur 2 000 produits.
FRAC_BITS = 2048
ONE = 1 << FRAC_BITS
SQRT5 = isqrt(5 << (2 * FRAC_BITS))
PHI = (ONE + SQRT5) >> 1
HALF_SQRT5 = SQRT5 >> 1

HEADER = struct.Struct("<4sIQQ")


def encode_fibc(n: int, value: int) -> bytes:
    bitlen = value.bit_length()
    if (bitlen == 0) != (n == 0):
        raise ValueError(f"invariant bitlen==0 ssi n==0 violé (n={n}, bitlen={bitlen})")
    limbs = 0 if bitlen == 0 else (bitlen - 1) // 64 + 1
    header = HEADER.pack(b"FIBC", 1, n, bitlen)
    if limbs == 0:
        return header
    return header + value.to_bytes(limbs * 8, "little")


def main() -> None:
    frames = []
    power = ONE  # φⁿ * 2^FRAC_BITS
    prev2 = 0
    prev1 = 1
    for n in range(2001):
        # |F(n) − φⁿ/√5| < 0,45 pour tout n ≥ 0 : l'arrondi au plus proche donne F(n).
        val = (power + HALF_SQRT5) // SQRT5
        # Vérification immédiate par la définition de Fibonacci.
        if n == 0:
            assert val == 0
        elif n == 1:
            assert val == 1
        else:
            assert val == prev1 + prev2, f"écart Binet à n={n}"
            prev2, prev1 = prev1, val
        frames.append(encode_fibc(n, val))
        power = (power * PHI) >> FRAC_BITS

    out_path = Path(__file__).with_name("oracle.fibc")
    out_path.write_bytes(b"".join(frames))


if __name__ == "__main__":
    main()
