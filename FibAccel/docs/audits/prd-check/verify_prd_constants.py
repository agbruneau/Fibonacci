#!/usr/bin/env python3
"""Recalcule les constantes mathematiques du PRD FibAccel (bibliotheque standard seule).

Usage : python FibAccel/docs/audits/prd-check/verify_prd_constants.py
Code 0 si toutes les verifications passent, 1 sinon.
"""
import hashlib
import json
import math
import random
import struct
import sys
from decimal import Decimal, getcontext

sys.set_int_max_str_digits(0)
FAILS = []
COUNT = 0


def check(name, actual, expected):
    global COUNT
    COUNT += 1
    if actual == expected:
        print(f"OK     {name}")
    else:
        FAILS.append(name)
        print(f"ECHEC  {name} : attendu {expected!r}, obtenu {actual!r}")


def fib_pair(n):
    """Retourne (F(n), F(n+1))."""
    if n == 0:
        return (0, 1)
    a, b = fib_pair(n >> 1)
    c = a * (2 * b - a)
    d = a * a + b * b
    return (d, c + d) if n & 1 else (c, d)


def fib(n):
    return fib_pair(n)[0]


def fib_mod(n, m):
    def rec(k):
        if k == 0:
            return (0, 1)
        a, b = rec(k >> 1)
        c = a * (2 * b - a) % m
        d = (a * a + b * b) % m
        return (d, (c + d) % m) if k & 1 else (c, d)
    return rec(n)[0]


def is_prime(n):
    """Miller-Rabin deterministe pour n < 2^64 (bases de Sinclair)."""
    if n < 2:
        return False
    for p in (2, 3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37):
        if n % p == 0:
            return n == p
    d, s = n - 1, 0
    while d % 2 == 0:
        d //= 2
        s += 1
    for a in (2, 325, 9375, 28178, 450775, 9780504, 1795265022):
        a %= n
        if a == 0:
            continue
        x = pow(a, d, n)
        if x in (1, n - 1):
            continue
        for _ in range(s - 1):
            x = x * x % n
            if x == n - 1:
                break
        else:
            return False
    return True


def factor_small(n):
    f, p = {}, 2
    while p * p <= n and p < 10**6:
        while n % p == 0:
            f[p] = f.get(p, 0) + 1
            n //= p
        p += 1
    if n > 1:
        f[n] = f.get(n, 0) + 1
    return f


def section(title):
    print(f"\n== {title}")


random.seed(20261205)
getcontext().prec = 80
SQ5 = Decimal(5).sqrt()
PHI = (1 + SQ5) / 2
L10PHI, L10S5 = PHI.log10(), SQ5.log10()
L2PHI, L2S5 = PHI.ln() / Decimal(2).ln(), SQ5.ln() / Decimal(2).ln()

section("§ 3.1 Table des tailles de F(n)")
TABLE = {  # e: (pas, bitlen, limbs, octets, chiffres, top18)
    6: (20, 694241, 10848, 86784, 208988, "195328212870775773"),
    7: (24, 6942418, 108476, 867808, 2089877, "112983437822539976"),
    8: (27, 69424191, 1084753, 8678024, 20898764, "473710347345633696"),
    9: (30, 694241913, 10847530, 86780240, 208987640, "795231787455468346"),
    10: (34, 6942419136, 108475299, 867802392, 2089876403, "141352122961470245"),
    11: (37, 69424191362, 1084752991, 8678023928, 20898764025, "445029063904865895"),
    12: (40, 694241913630, 10847529901, 86780239208, 208987640250, "425842268899588358"),
}
for e, exp in TABLE.items():
    n = 10**e
    x = n * L10PHI - L10S5
    frac = x - int(x)
    top18 = str(int(Decimal(10) ** (frac + 17)))
    bitlen = int(n * L2PHI - L2S5) + 1
    limbs = -(-bitlen // 64)
    got = (n.bit_length(), bitlen, limbs, limbs * 8, int(x) + 1, top18)
    check(f"table n=10^{e}", got, exp)
f6 = fib(10**6)
check("table n=10^6 (exact big int)", (f6.bit_length(), len(str(f6)), str(f6)[:18]),
      (694241, 208988, "195328212870775773"))

section("§ 3.1 / § 4.4 Constantes scalaires")
check("F(92), F(93), F(94)", (fib(92), fib(93), fib(94)),
      (7540113804746346429, 12200160415121876738, 19740274219868223167))
check("F(92) < 2^63 <= F(93) < 2^64 <= F(94)",
      fib(92) < 2**63 <= fib(93) < 2**64 <= fib(94), True)
check("F(87) a 18 chiffres, F(88) en a 19", (len(str(fib(87))), len(str(fib(88)))), (18, 19))
check("bitlen F(186)=128, F(187)=129", (fib(186).bit_length(), fib(187).bit_length()), (128, 129))
check("2 F(47) < 2^34", 2 * fib(47) < 2**34, True)
check("bitlen F(144000) < 10^5", fib(144000).bit_length() < 10**5, True)

section("§ 4.1 Vecteurs dores FIBC v1")


def fibc(n):
    v = fib(n)
    bl = v.bit_length()
    return b"FIBC" + struct.pack("<IQQ", 1, n, bl) + v.to_bytes(8 * ((bl + 63) // 64), "little")


check("hex n=0", fibc(0).hex(), "464942430100000000000000000000000000000000000000")
check("hex n=1", fibc(1).hex(), "4649424301000000010000000000000001000000000000000100000000000000")
check("hex n=2", fibc(2).hex(), "4649424301000000020000000000000001000000000000000100000000000000")
GOLD = {
    0: (24, "67b6ceb9a5c95142a44d46cb01c1612e663d0c463bbab021d66d2ee0cf24502a"),
    1: (32, "ecf68c7458b1ee81a6dc9e16bf8722e371cc2415349049f34167227be6bf19f9"),
    2: (32, "04430251295ec06997aa8e10ed1c5aea631f0721650b350a96ad9de0069a036e"),
    10: (32, "f79e25801337ebbd09b18b2472c262daa98e6fd40ca68cf94bb03536e1d3665b"),
    93: (32, "09d4cd1a9ef5b7c8e0f422d89e80d9cff8edeb61b338d5a3d3e874b4e318a08c"),
    94: (40, "4ceedd994c273333e2ae4a89099f651904bb9a1a9f563533d55eb44cee7d52cc"),
}
for n, exp in GOLD.items():
    b = fibc(n)
    check(f"FIBC n={n} (taille, sha256)", (len(b), hashlib.sha256(b).hexdigest()), exp)

section("§ 3.4 Premiers NTT, racines et CRT")
P1, P2 = 2**64 - 2**32 + 1, 2**64 - 2**34 + 1
check("p1 = 0xffffffff00000001 premier", (hex(P1), is_prime(P1)), ("0xffffffff00000001", True))
check("p2 = 0xfffffffc00000001 premier", (hex(P2), is_prime(P2)), ("0xfffffffc00000001", True))
check("factorisation p1 - 1", factor_small(P1 - 1), {2: 32, 3: 1, 5: 1, 17: 1, 257: 1, 65537: 1})
check("factorisation p2 - 1", factor_small(P2 - 1), {2: 34, 3: 2, 7: 1, 11: 1, 31: 1, 151: 1, 331: 1})


def smallest_primitive_root(p):
    qs = list(factor_small(p - 1))
    g = 2
    while any(pow(g, (p - 1) // q, p) == 1 for q in qs):
        g += 1
    return g


check("g1 = 7, g2 = 10", (smallest_primitive_root(P1), smallest_primitive_root(P2)), (7, 10))
ROOTS = [(P1, 31, 0x400A7F755588E659), (P1, 32, 0x185629DCDA58878C),
         (P2, 31, 0x109A4B1BE22AFBB7), (P2, 32, 0x805FF23193E9A2A6), (P2, 34, 0x7D8837688C46C287)]
for p, k, w in ROOTS:
    check(f"racine d'ordre exact 2^{k} mod {'p1' if p == P1 else 'p2'}",
          (pow(w, 2**(k - 1), p) == p - 1, pow(w, 2**k, p) == 1), (True, True))
P = P1 * P2
check("P = p1 p2", hex(P), "0xfffffffb00000005fffffffb00000001")
check("p1^-1 mod p2", pow(P1, -1, P2), 0xFFFFFFFBAAAAAAAD)
check("p2^-1 mod p1", pow(P2, -1, P1), 0x55555555)
check("2^64 = 2^32 - 1 (p1), 2^96 = -1 (p1), 2^64 = 2^34 - 1 (p2)",
      (pow(2, 64, P1), pow(2, 96, P1), pow(2, 64, P2)), (2**32 - 1, P1 - 1, 2**34 - 1))
check("3 * 2^32 | p1 - 1 et 9 * 2^34 | p2 - 1",
      ((P1 - 1) % (3 * 2**32), (P2 - 1) % (9 * 2**34)), (0, 0))
check("2^126 ~= 0,2500000003 P", 2**126 < P and abs(2**126 / P - 0.2500000003) < 1e-9, True)
ok = True
for _ in range(20000):
    x = random.randrange(P)
    r1, r2 = x % P1, x % P2
    y = r2 + ((r1 - r2) % P1) * 0x55555555 % P1 * P2
    r1m2 = r1 - P2 if r1 >= P2 else r1
    z = r1 + ((r2 - r1m2) % P2) * 0xFFFFFFFBAAAAAAAD % P2 * P1
    ok &= x == y == z
check("CRT : formes optimisee et canonique (20 000 tirages)", ok, True)

section("§ 3.3 / § 3.4 Capacites")
L2 = float(L2PHI)
check("NTT N = 2^31 : n max", round(48 * 2**31 / L2 / 1e11, 4), 1.4848)
check("NTT N = 3 * 2^30 : n max (borne CRT)", round(48 * 3 * 2**30 / L2 / 1e11, 3), 2.227)
check("NTT 3 * 2^29 * (2^48 - 1)^2 < P", 3 * 2**29 * (2**48 - 1)**2 < P, True)
CUFFT = [(18, 18, 6.8e6), (22, 17, 1.03e8), (26, 16, 1.55e9), (29, 15, 1.16e10),
         (30, 14, 2.17e10), (31, 13, 4.02e10)]
for lg, b, nmax in CUFFT:
    check(f"cuFFT 2^{lg}, b={b} : n max ~ {nmax:.3g}", float(f"{2**lg * b / L2:.3g}"), nmax)
check("mur mpz_t : n max ~ 1,9797e11, (2^31 - 1) limbs ~ 16 GiB",
      (round((2**31 - 1) * 64 / L2 / 1e11, 4), round((2**31 - 1) * 8 / 2**30, 3)), (1.9797, 16.0))

section("§ 4.3 Premiers interdits, exemple CHALLENGE et borne")
KS = [3, 18, 21, 23, 36, 44, 78, 98, 99, 116, 120, 141, 146, 155, 186, 191, 198, 204, 216,
      230, 255, 273, 300, 318, 371, 381, 393, 395, 414, 461, 465, 494, 504]
check("33 premiers k * 2^41 + 1, k < 512 (liste complete)",
      [k for k in range(1, 512) if is_prime(k * 2**41 + 1)], KS)
check("premier par defaut fft_small = 0x0003f00000000001", 504 * 2**41 + 1, 0x0003F00000000001)
check("p_int = 2^61 - 1 premier", is_prime(2**61 - 1), True)
CH = [5764607523034235009, 6123456789012345773, 6891234567890123467, 7234567890123456823,
      7789012345678901279, 8123456789012345743, 8567890123456789067, 9123456789012345697]
check("exemple CHALLENGE : 8 premiers distincts dans [2^62, 2^63)",
      (len(set(CH)), all(2**62 <= c < 2**63 and is_prime(c) for c in CH)), (8, True))
M_CRUDE = 2**62 / (63 * math.log(2))
for e in range(6, 13):
    m = (int(10**e * L2) + 1) // 62
    check(f"P_miss(10^{e}) <= 1,60e-{152 - 8 * e}", (m / M_CRUDE) ** 8 <= 1.60 * 10.0 ** -(152 - 8 * e), True)

section("§ 3.1 Takahashi et prefixe scalaire uint64")
ok = True
for k in range(1, 400):
    a, c = fib(k), fib(k - 1)
    sa, sc, sg = a * a, c * c, (1 if k % 2 == 0 else -1)
    ok &= fib(2 * k - 1) == sa + sc and fib(2 * k + 1) == 4 * sa - sc + 2 * sg
    ok &= fib(2 * k) == 3 * sa - 2 * sc + 2 * sg and sc % 4 in (0, 1)
check("identites de Takahashi, k < 400", ok, True)


def takahashi(n):
    k, fk, fk1, i = 1, 1, 1, n.bit_length() - 2
    while i > 0:
        bit = (n >> i) & 1
        nxt = (k << 1) | bit
        if nxt > 92:
            break
        f2k, f2k1 = fk * (2 * fk1 - fk), fk * fk + fk1 * fk1
        assert f2k1 < 2**64
        fk, fk1 = (f2k1, f2k + f2k1) if bit else (f2k, f2k1)
        assert fk1 < 2**64
        k, i = nxt, i - 1
    a, c, s = fk, fk1 - fk, k & 1
    assert k == n >> (i + 1) and s == (n >> (i + 1)) & 1
    for j in range(i, -1, -1):
        sa, sc = a * a, c * c
        f2m1 = sa + sc
        f2p1 = 4 * sa - sc + (2 if s == 0 else -2)
        a, c, s = (f2p1, f2p1 - f2m1, 1) if (n >> j) & 1 else (f2p1 - f2m1, f2m1, 0)
    return a, c, k


ns = list(range(94, 3000)) + [random.randrange(3000, 10**5) for _ in range(200)]
res = [(takahashi(n), fib(n), fib(n - 1)) for n in ns]
check("prefixe + Takahashi = (F(n), F(n-1))", all(t[0] == f and t[1] == g for t, f, g in res), True)
ks = [t[2] for t, _, _ in res]
check("k en sortie de prefixe dans [46, 92]", (min(ks), max(ks)), (46, 92))

section("§ 3.3 / § 3.4 Operateurs de retenue")


def carry_op(l, r):
    lg, lp, rg, rp = (l >> 1) & 1, l & 1, (r >> 1) & 1, r & 1
    return ((rg | (rp & lg)) << 1) | (rp & lp)


S3 = (0, 1, 2)
check("CarryOp associatif, neutre 0x01, non commutatif",
      (all(carry_op(carry_op(a, b), c) == carry_op(a, carry_op(b, c)) for a in S3 for b in S3 for c in S3),
       all(carry_op(1, x) == x == carry_op(x, 1) for x in S3),
       any(carry_op(a, b) != carry_op(b, a) for a in S3 for b in S3)), (True, True, True))


def signed_op(l, r):
    o = [(r >> (2 * ((l >> (2 * j)) & 3))) & 3 for j in range(3)]
    return o[0] | (o[1] << 2) | (o[2] << 4)


VALID = [x for x in range(64) if all(((x >> (2 * j)) & 3) < 3 for j in range(3))]
check("SignedCarryOp associatif, neutre 0x24",
      (all(signed_op(signed_op(a, b), c) == signed_op(a, signed_op(b, c)) for a in VALID for b in VALID for c in VALID),
       all(signed_op(0x24, x) == x == signed_op(x, 0x24) for x in VALID)), (True, True))


def signed_carry_resolve(r, b):
    mask, n_ext = (1 << b) - 1, len(r) + 6

    def slice_(k, i):
        if i < 0 or i >= len(r):
            return 0
        return (r[i] >> (k * b)) & mask if k < 5 else r[i] >> (5 * b)
    s = [sum(slice_(k, i - k) for k in range(6)) for i in range(n_ext)]
    e = [(s[i] & mask) + (s[i - 1] >> b if i > 0 else 0) for i in range(n_ext)]
    acc, out = 0x24, []
    for ei in e:
        out.append((ei + ((acc >> 2) & 3) - 1) & mask)
        code = sum((((ei + c) >> b) + 1) << (2 * (c + 1)) for c in (-1, 0, 1))
        acc = signed_op(acc, code)
    return sum(o << (b * i) for i, o in enumerate(out))


ok = True
for b in (10, 11, 13, 16, 18):
    for _ in range(60):
        r = [random.randrange(-2**52, 2**52) for _ in range(48)]
        r[-1] = abs(r[-1])
        exact = sum(v << (b * i) for i, v in enumerate(r))
        if exact >= 0:
            ok &= signed_carry_resolve(r, b) == exact
check("SignedCarryOp : resolution de bout en bout (b = 10..18)", ok, True)

section("§ 4.4 mod10e18 et Pisano")
check("R64 = 2^64 mod 10^18", 2**64 % 10**18, 446744073709551616)
check("F(10^11) mod 10^18 (identique a fibcalc -last-digits 18)", f"{fib_mod(10**11, 10**18):018d}", "037656499560546875")


def pisano(m):
    a, b, i = 0, 1, 0
    while True:
        a, b, i = b, (a + b) % m, i + 1
        if (a, b) == (0, 1):
            return i


check("pi(10^K), K = 1..4", [pisano(10**k) for k in range(1, 5)], [60, 300, 1500, 15000])

section("§ 4.2 Taille des messages JSONL")
msgs = [
    {"type": "COMMIT", "protocol_version": 1, "engine": "cuda-ntt", "n": 100000000000, "bitlen": 69424191362,
     "num_limbs": 1084752991, "sha256": "0" * 64, "top18_digits": "445029063904865895",
     "mod10e18": "037656499560546875", "compute_ms": 912.40, "max_roe": None},
    {"type": "CHALLENGE", "protocol_version": 1, "primes": [str(c) for c in CH]},
    {"type": "PROOF", "protocol_version": 1, "fn_mod_p": [str(c - 1) for c in CH],
     "fnm1_mod_p": [str(c - 1) for c in CH], "cassini_ok": True, "doubling_ok": True, "verify_ms": 0.84},
]
sizes = [len(json.dumps(m, separators=(",", ":"))) + 1 for m in msgs]
print(f"       tailles COMMIT/CHALLENGE/PROOF = {sizes}, total = {sum(sizes)} o")
check("chaque ligne <= 2048 o et total < 2000 o", (max(sizes) <= 2048, sum(sizes) < 2000), (True, True))

print(f"\n{COUNT - len(FAILS)}/{COUNT} verifications OK")
sys.exit(1 if FAILS else 0)
