"""Fibonacci académique : bibliothèque binaire pure (fib, fib_pair, iter_fib_range, fib_list, format_exp), puis CLI."""
import struct
import sys
import time


def _iterative(n):
    """Applique la définition indice par indice, avec deux termes consécutifs en mémoire."""
    a, b = 0, 1
    for _ in range(n):
        a, b = b, a + b
    return a


def _matrix(n):
    """[[1,1],[1,0]]^n = [[F(n+1), F(n)], [F(n), F(n-1)]], par carrés successifs, du poids fort au poids faible de n.
    La puissance est symétrique, donc trois coefficients (a, b, c) suffisent : [[a, b], [b, c]]."""
    if n < 2:
        return n
    # Le bit de tête (1) est déjà absorbé : Q^1 = [[1, 1], [1, 0]].
    a, b, c = 1, 1, 0
    bits = format(n, "b")
    for bit in bits[1:-1]:
        # Trois carrés, aucun produit (un carré coûte moins) : le nouveau b = a² − c² = (a − c)(a + c) = b(a + c).
        # Libérer chaque grand temporaire mort au fil du tour coupe le pic mémoire aux très grands indices.
        square_b = b * b
        b = None
        square_a = a * a
        a = square_a + square_b
        del square_a
        square_c = c * c
        c = square_b + square_c
        del square_b, square_c
        b = a - c
        if bit == "1":
            # fois [[1,1],[1,0]] : que des additions; libérer l'ancien c avant a + b coupe le pic mémoire
            c = b
            b = a
            a = b + c
    # Dernier bit : un seul produit via Cassini a·c − b² = (−1)^k, k = n >> 1.
    if bits[-1] == "1":
        del b
        s = a + c
        del c
        prod = a * s
        del a, s
        return prod + (1 if bits[-2] == "1" else -1)
    s = a + c
    del a, c
    return b * s


def _fast(n):
    """Doublement rapide : (F(k), F(k−1)) devient celui de 2k, ou de 2k+1 si le bit vaut 1, en suivant les bits de n.
    Formules de GMP, deux carrés par bit; le dernier bit ne calcule que F(n), en un seul produit."""
    if n < 2:
        return n
    f, g = 1, 0
    # le bit de tête est déjà lu : k = 1
    *middle, last = format(n, "b")[1:]
    sign = -2  # 2·(−1)^k
    for bit in middle:
        # Libérer les grands temporaires morts avant l'étape suivante coupe le pic mémoire aux très grands indices.
        square_f = f * f
        f = None
        square_g = g * g
        g = None
        before = square_f + square_g  # F(2k−1)
        odd = 4 * square_f
        del square_f
        odd = odd - square_g
        del square_g
        odd = odd + sign  # F(2k+1)
        f, g = (odd, odd - before) if bit == "1" else (odd - before, before)  # F(2k) = F(2k+1) − F(2k−1)
        del before, odd
        sign = -2 if bit == "1" else 2
    # La différence de deux carrés vaut un produit : F(2k+1) = (2f − g)(2f + g) + sign, et F(2k) = f(f + 2g).
    if last == "1":
        f2 = f + f
        del f
        lo = f2 - g
        hi = f2 + g
        del f2, g
        prod = lo * hi
        del lo, hi
        return prod + sign
    g2 = g + g
    del g
    s = f + g2
    del g2
    return f * s


# Seul aiguillage des algorithmes : PERF-PY-26, 27 et 31 y substituent un algorithme qui discorde ou qui espionne,
# et PERF-PY-30 en vérifie les couples nom-fonction par identité.
_ALGOS = {"iterative": _iterative, "matrix": _matrix, "fast": _fast}


def _check_index(n):
    # ni float ni bool : sans lui, fast rendrait 1 pour 1.5 et 0 pour 0.0, et True passerait pour 1
    if type(n) is not int:
        raise TypeError(f"indice invalide : {n!r}")
    # Avant tout calcul : sur n < 0, les algorithmes rendraient un terme faux au lieu d'une erreur.
    if n < 0:
        raise ValueError(f"indice invalide : {n}")


def fib(n, algo):
    """Rend F(n) en int binaire pur par l'algorithme algo.
    Lève ValueError pour un algorithme inconnu ou un indice négatif, TypeError pour un indice qui n'est pas un int."""
    if algo not in _ALGOS:
        raise ValueError(f"algorithme inconnu : {algo!r}")
    _check_index(n)
    return _ALGOS[algo](n)


def fib_pair(n):
    """Rend le couple (F(n), F(n+1)) en O(log n) par doublement rapide (formules de GMP en int binaire pur)."""
    _check_index(n)
    if n == 0:
        return 0, 1
    f, g = 1, 0  # (F(1), F(0))
    sign = -2  # 2·(−1)^k
    for bit in format(n, "b")[1:]:
        square_f = f * f
        f = None
        square_g = g * g
        g = None
        before = square_f + square_g  # F(2k−1)
        odd = 4 * square_f
        del square_f
        odd = odd - square_g
        del square_g
        odd = odd + sign  # F(2k+1)
        f, g = (odd, odd - before) if bit == "1" else (odd - before, before)
        del before, odd
        sign = -2 if bit == "1" else 2
    return f, f + g


def _iter_fib_range_gen(start, end):
    a, b = (0, 1) if start == 0 else fib_pair(start)
    for k in range(start, end):
        yield k, a
        a, b = b, a + b
    yield end, a


def iter_fib_range(start, end):
    """Générateur (k, F(k)) pour k de start à end inclus en mémoire O(end), avec deux variables roulantes en int pur."""
    _check_index(start)
    _check_index(end)
    if start > end:
        raise ValueError(f"plage invalide : {start} > {end}")
    return _iter_fib_range_gen(start, end)


def fib_list(n):
    """F(0) … F(n) en entiers binaires purs (list[int]), toujours par l'algorithme iterative."""
    _check_index(n)
    terms = [0] * (n + 1)
    a, b = 0, 1
    for i in range(n):
        terms[i] = a
        a, b = b, a + b
    terms[n] = a
    return terms


# --- Format binaire canonique « FIBC » v1 ---

FIBC_MAGIC = b"FIBC"
FIBC_VERSION = 1
FIBC_MAX_BITLEN = 1 << 61
_FIBC_HEADER = struct.Struct("<4sIQQ")
_FIBC_READ_CHUNK = 65_536


def encode_fibc(n, value):
    """Encode (n, value) en trame binaire canonique « FIBC » v1 little-endian."""
    _check_index(n)
    _check_index(value)
    if n >= (1 << 64):
        raise ValueError(f"indice FIBC hors u64 : {n}")
    bitlen = value.bit_length()
    if (n == 0) != (bitlen == 0):
        raise ValueError(f"invariant FIBC bitlen==0 ssi n==0 viole (n={n}, bitlen={bitlen})")
    if bitlen > FIBC_MAX_BITLEN:
        raise ValueError(f"bitlen FIBC hors limite (> 2^61) : {bitlen}")
    limbs = 0 if bitlen == 0 else ((bitlen - 1) >> 6) + 1
    header = _FIBC_HEADER.pack(FIBC_MAGIC, FIBC_VERSION, n, bitlen)
    if limbs == 0:
        return header
    return header + value.to_bytes(limbs << 3, "little")


def _read_exact(stream, size, allow_eof_at_start=False):
    chunks = []
    got = 0
    while got < size:
        part = stream.read(min(_FIBC_READ_CHUNK, size - got))
        if not part:
            if allow_eof_at_start and got == 0:
                return None
            raise ValueError(f"flux FIBC tronque ({got}/{size} o)")
        chunks.append(part)
        got += len(part)
    return chunks[0] if len(chunks) == 1 else b"".join(chunks)


def read_fibc_frame(stream):
    """Lit une trame « FIBC » v1 depuis un flux binaire en lecture incrémentale bornée (anti-OOM).
    Rend None sur EOF propre au début d'une trame, sinon (n, bitlen, value)."""
    hdr = _read_exact(stream, 24, allow_eof_at_start=True)
    if hdr is None:
        return None
    magic, version, n, bitlen = _FIBC_HEADER.unpack(hdr)
    if magic != FIBC_MAGIC:
        raise ValueError(f"magic FIBC invalide : {magic!r}")
    if version != FIBC_VERSION:
        raise ValueError(f"version FIBC non supportee : {version}")
    if (n == 0) != (bitlen == 0):
        raise ValueError(f"invariant FIBC bitlen==0 ssi n==0 viole (n={n}, bitlen={bitlen})")
    if bitlen > FIBC_MAX_BITLEN:
        raise ValueError(f"bitlen FIBC hors limite (> 2^61) : {bitlen}")
    if bitlen == 0:
        return 0, 0, 0
    limbs = ((bitlen - 1) >> 6) + 1
    nbytes = limbs << 3
    payload = _read_exact(stream, nbytes, allow_eof_at_start=False)
    top_limb = int.from_bytes(payload[-8:], "little")
    if top_limb == 0:
        raise ValueError(f"limbe de tete nul interdit pour n={n}")
    actual_bitlen = ((limbs - 1) << 6) + top_limb.bit_length()
    if actual_bitlen != bitlen:
        raise ValueError(f"bitlen FIBC incoherent pour n={n} (en-tete={bitlen}, reel={actual_bitlen})")
    return n, bitlen, int.from_bytes(payload, "little")


def iter_fibc_frames(stream):
    """Générateur O(1) en nombre de trames sur un flux binaire « FIBC » v1."""
    while True:
        frame = read_fibc_frame(stream)
        if frame is None:
            return
        yield frame


# --- Format exponentiel O(1) (arithmétique entière binaire pure, zéro flottant, zéro conversion base 10) ---

DEFAULT_PRECISION = 7
MIN_PRECISION = 1
MAX_PRECISION = 34
# floor(log10(2) * 2^64) = 5553023288523357132 < log10(2) * 2^64
_LOG10_2_Q64 = 0x4D104D427DE7FBCC
# 10^0 .. 10^38 : couvre intégralement bit_length <= 128 (2^128 < 10^39) et P <= 34.
_POW10 = tuple(10**i for i in range(39))
# Table paresseuse de 5^(2^j) en intervalle dirigé à 264 bits (marge > 231 bits après 34 produits, couvre W <= 192).
_POW5_TABLE_BITS = 264
_POW5_TABLE_LEN = 34  # couvre k < 2^34 (~1,7e10, bien au-delà de F(10^10) où e ≈ 2,09e9)
_POW5_TABLE = None
# Cache 1 entrée pour --list --exp : ~5 termes consécutifs partagent le même k (log10(phi) ≈ 0,209).
_POW5_LAST_K = -1
_POW5_LAST_RES = None


def _norm_interval(lo, hi, shift, bits):
    bl = lo.bit_length()
    if bl > bits:
        sh = bl - bits
        return lo >> sh, (hi + ((1 << sh) - 1)) >> sh, shift + sh
    return lo, hi, shift


def _mul_interval(a, b, bits):
    return _norm_interval(a[0] * b[0], a[1] * b[1], a[2] + b[2], bits)


def _get_pow5_table():
    global _POW5_TABLE
    if _POW5_TABLE is None:
        table = [(5, 5, 0)]
        cur = (5, 5, 0)
        for _ in range(1, _POW5_TABLE_LEN):
            cur = _mul_interval(cur, cur, _POW5_TABLE_BITS)
            table.append(cur)
        _POW5_TABLE = table
    return _POW5_TABLE


def _pow5_interval(k, bits):
    """Encadrement dirigé (lo, hi, shift) tel que lo * 2^shift <= 5^k <= hi * 2^shift à au moins `bits` bits."""
    global _POW5_LAST_K, _POW5_LAST_RES
    if bits <= 224 and k < (1 << _POW5_TABLE_LEN):
        if _POW5_LAST_K == k:
            return _POW5_LAST_RES
        table = _get_pow5_table()
        lo = hi = 1
        shift = 0
        j = 0
        rem = k
        while rem:
            if rem & 1:
                t_lo, t_hi, t_sh = table[j]
                lo *= t_lo
                hi *= t_hi
                shift += t_sh
                bl = lo.bit_length()
                if bl > _POW5_TABLE_BITS:
                    sh = bl - _POW5_TABLE_BITS
                    lo >>= sh
                    hi = (hi + ((1 << sh) - 1)) >> sh
                    shift += sh
            rem >>= 1
            j += 1
        res = (lo, hi, shift)
        _POW5_LAST_K = k
        _POW5_LAST_RES = res
        return res
    work_bits = bits + k.bit_length() + 8
    res = (1, 1, 0)
    base = (5, 5, 0)
    rem = k
    while rem:
        if rem & 1:
            res = _mul_interval(res, base, work_bits)
        rem >>= 1
        if rem:
            base = _mul_interval(base, base, work_bits)
    return res


def _rhe_pow2(s, f):
    """Arrondi half-to-even de s / 2^f (f >= 1)."""
    q = s >> f
    half = 1 << (f - 1)
    rem = s & ((1 << f) - 1)
    if rem > half or (rem == half and (q & 1)):
        return q + 1
    return q


def _format_mantissa_exp(q, precision, exp):
    # q < 10^34 : au plus 34 chiffres décimaux (jamais un nombre de Fibonacci).
    digits = f"{q}"
    if precision == 1:
        return f"{digits}e+{exp:02d}"
    return f"{digits[0]}.{digits[1:]}e+{exp:02d}"


def format_exp(x, precision=DEFAULT_PRECISION):
    """Formate un entier binaire >= 0 en notation scientifique ASCII en O(1), arrondi half-to-even.
    Arithmétique entière pure : zéro flottant, zéro conversion base 10 d'un grand entier."""
    _check_index(x)
    if type(precision) is not int:
        raise TypeError(f"precision invalide : {precision!r}")
    if precision < MIN_PRECISION or precision > MAX_PRECISION:
        raise ValueError(f"precision hors borne : {precision}")
    if x == 0:
        return "0"

    b = x.bit_length()
    e0 = ((b - 1) * _LOG10_2_Q64) >> 64
    ten_p = _POW10[precision]

    # Chemin exact O(1) pour bit_length <= 128.
    if b <= 128:
        e = e0
        if e + 1 < 39 and x >= _POW10[e + 1]:
            e += 1
        shift = e - (precision - 1)
        if shift <= 0:
            q = x * _POW10[-shift]
        else:
            d = _POW10[shift]
            q, r = divmod(x, d)
            twice_r = r << 1
            if twice_r > d or (twice_r == d and (q & 1)):
                q += 1
                if q == ten_p:
                    q = _POW10[precision - 1]
                    e += 1
        return _format_mantissa_exp(q, precision, e)

    # Chemin général O(1) pour bit_length > 128 : extraction des W bits de tête + intervalle dirigé sur 5^k.
    k = e0 - (precision - 1)  # toujours >= 38 - 33 = 5 > 0
    w = 128 if precision <= 24 else 192
    f = 16
    while True:
        if w >= b:
            # Cas synthétique exact (p. ex. puissance de 10 exacte ou mi-chemin exact) : division entière exacte.
            d = 10**k
            e = e0
            q, r = divmod(x, d)
            while q >= ten_p:
                d *= 10
                e += 1
                q, r = divmod(x, d)
            twice_r = r << 1
            if twice_r > d or (twice_r == d and (q & 1)):
                q += 1
                if q == ten_p:
                    q = _POW10[precision - 1]
                    e += 1
            return _format_mantissa_exp(q, precision, e)

        shift_x = b - w
        hi = x >> shift_x
        p5_lo, p5_hi, p5_shift = _pow5_interval(k, w + 32)
        net_shift = shift_x + f - p5_shift - k
        if net_shift >= 0:
            s_lo = (hi << net_shift) // p5_hi
            s_hi = (((hi + 1) << net_shift) + p5_lo - 1) // p5_lo
        else:
            neg = -net_shift
            s_lo = hi // (p5_hi << neg)
            den_lo = p5_lo << neg
            s_hi = (hi + den_lo) // den_lo

        e = e0
        threshold = ten_p << f
        while s_lo >= threshold:
            s_lo //= 10
            s_hi = (s_hi + 9) // 10
            e += 1

        if s_hi < threshold:
            q_lo = _rhe_pow2(s_lo, f)
            q_hi = _rhe_pow2(s_hi, f)
            if q_lo == q_hi:
                q = q_lo
                if q == ten_p:
                    q = _POW10[precision - 1]
                    e += 1
                return _format_mantissa_exp(q, precision, e)

        w <<= 1
        f <<= 1


# --- CLI : adaptateur mince ---

USAGE = (
    "usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N\n"
    "       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...\n"
    "       fib --help\n"
)
_USAGE_BYTES = USAGE.encode("ascii")

MAX_TERM, MAX_LIST = 10_000_000_000, 100_000

COMPARISON = ("fast", "iterative", "matrix")
FORMATS = ("bin", "exp", "none")

# Tampon de streaming 64 Kio pour les listes (--list) en O(N) RAM.
STREAM_BUFFER = 65_536
# Découpage 1 Mio pour un très grand terme binaire unique (évite une copie header + payload de 868 Mo à 10 milliards).
WRITE_CHUNK = 1_048_576


class CliError(Exception):
    """Code 2 : erreur d'usage. Code 3 : discordance entre algorithmes."""

    def __init__(self, message, code=2):
        super().__init__(message)
        self.code = code


def _parse_uint(raw, bound, bound_len):
    # avant int() : rejette +5, 1_000, ' 5 ' et les chiffres non ASCII sans importer re.
    if not (raw.isascii() and raw.isdigit()):
        raise CliError("indice invalide : chiffres ASCII seulement")
    # Retirer les zéros de tête et rejeter par longueur évite int() (et _pylong) sur un indice démesuré.
    digits = raw.lstrip("0")
    if len(digits) > bound_len:
        raise CliError(f"indice hors borne ({bound} au plus)")
    val = int(digits) if digits else 0
    if val > bound:
        raise CliError(f"indice hors borne ({bound} au plus)")
    return val


_MAX_TERM_LEN = len(f"{MAX_TERM}")
_MAX_LIST_LEN = len(f"{MAX_LIST}")


def _parse_precision(raw):
    if not (raw.isascii() and raw.isdigit()):
        raise CliError(f"precision invalide : {ascii(raw)}")
    digits = raw.lstrip("0")
    if not digits or len(digits) > 2:
        raise CliError(f"precision hors borne ({MIN_PRECISION} a {MAX_PRECISION})")
    val = int(digits)
    if val < MIN_PRECISION or val > MAX_PRECISION:
        raise CliError(f"precision hors borne ({MIN_PRECISION} a {MAX_PRECISION})")
    return val


def parse(args):
    """Applique la grammaire CLI."""
    algos = None
    fmt = "bin"
    precision = DEFAULT_PRECISION
    as_list = show_time = False
    positional = []
    rest = iter(args)
    for a in rest:
        if a == "--algo" or a.startswith("--algo="):
            value = next(rest, None) if a == "--algo" else a.removeprefix("--algo=")
            if value is None:
                raise CliError("--algo demande une valeur")
            if value == "all":
                algos = list(COMPARISON)
            elif value in COMPARISON:
                algos = [value]
            else:
                raise CliError(f"algorithme inconnu : {ascii(value)}")
        elif a == "--format" or a.startswith("--format="):
            value = next(rest, None) if a == "--format" else a.removeprefix("--format=")
            if value is None:
                raise CliError("--format demande une valeur")
            if value in FORMATS:
                fmt = value
            else:
                raise CliError(f"format inconnu : {ascii(value)}")
        elif a == "--exp":
            fmt = "exp"
        elif a == "--precision" or a.startswith("--precision="):
            value = next(rest, None) if a == "--precision" else a.removeprefix("--precision=")
            if value is None:
                raise CliError("--precision demande une valeur")
            precision = _parse_precision(value)
        elif a == "--list":
            as_list = True
        elif a == "--time":
            show_time = True
        elif a.startswith("-"):
            raise CliError(f"option inconnue : {ascii(a)}")
        else:
            positional.append(a)

    if as_list and algos:
        raise CliError("--list et --algo s'excluent")
    if len(positional) != 1:
        raise CliError("exactement un indice attendu")

    spec = positional[0]
    if not as_list:
        n = _parse_uint(spec, MAX_TERM, _MAX_TERM_LEN)
        return algos or ["fast"], None, fmt, precision, show_time, n

    # Mode --list : n1,n2,... | A..B | N
    if "," in spec:
        parts = spec.split(",")
        if len(parts) > MAX_LIST + 1:
            raise CliError(f"liste hors borne ({MAX_LIST + 1} termes au plus)")
        indices = [_parse_uint(p, MAX_TERM, _MAX_TERM_LEN) for p in parts]
        return ["fast"], ("indices", indices), fmt, precision, show_time, 0
    if ".." in spec:
        parts = spec.split("..")
        if len(parts) != 2:
            raise CliError("plage invalide : format A..B attendu")
        start = _parse_uint(parts[0], MAX_TERM, _MAX_TERM_LEN)
        end = _parse_uint(parts[1], MAX_TERM, _MAX_TERM_LEN)
        if start > end:
            raise CliError("plage invalide : debut superieur a la fin")
        if end - start > MAX_LIST:
            raise CliError(f"plage hors borne ({MAX_LIST} au plus)")
        return ["iterative"], ("range", start, end), fmt, precision, show_time, 0
    end = _parse_uint(spec, MAX_LIST, _MAX_LIST_LEN)
    return ["iterative"], ("range", 0, end), fmt, precision, show_time, 0


def compute_single(algos, n):
    """Calcule F(n) par chaque algorithme de algos et rend (terme, durées).
    Rien n'est écrit ici : une discordance (code 3) laisse stdout vide et sans durée."""
    durations = []
    terms = []
    for a in algos:
        start = time.perf_counter()
        result = fib(n, a)
        durations.append(f"{a} {(time.perf_counter() - start) * 1000:.3f} ms\n")
        terms.append(result)
    first = terms[0]
    if any(t != first for t in terms[1:]):
        raise CliError(f"discordance entre les algorithmes pour l'indice {n}", 3)
    terms.clear()
    return first, durations


def _binary_stream(name):
    """Rend le flux binaire brut de sys.<name> (.buffer si TextIOWrapper, sinon le flux lui-même).
    Si le fd 1 ou 2 était fermé au lancement (stream is None), ouvre os.devnull en 'wb' paresseusement."""
    stream = getattr(sys, name)
    if stream is None:
        import os  # ici seulement : 2,5 ms de démarrage sous -I -S que le chemin normal ne doit pas payer

        stream = open(os.devnull, "wb")
        setattr(sys, name, stream)
        return stream
    buf = getattr(stream, "buffer", None)
    return buf if buf is not None else stream


def _write_bytes_chunked(write, data):
    if len(data) > WRITE_CHUNK:
        view = memoryview(data)
        for pos in range(0, len(data), WRITE_CHUNK):
            write(view[pos : pos + WRITE_CHUNK])
    else:
        write(data)


def _write_fibc_single(write, n, val):
    bitlen = val.bit_length()
    limbs = 0 if bitlen == 0 else ((bitlen - 1) >> 6) + 1
    header = _FIBC_HEADER.pack(FIBC_MAGIC, FIBC_VERSION, n, bitlen)
    if limbs == 0:
        write(header)
        return
    nbytes = limbs << 3
    payload = val.to_bytes(nbytes, "little")
    if 24 + nbytes > WRITE_CHUNK:
        write(header)
        _write_bytes_chunked(write, payload)
    else:
        write(header + payload)


def _stream_list(list_spec, fmt, precision, out_write):
    mode = list_spec[0]
    t0 = time.perf_counter()
    if mode == "range":
        _, start, end = list_spec
        algo_name = "iterative"
        terms_iter = iter_fib_range(start, end)
    else:
        _, indices = list_spec
        algo_name = "fast"
        terms_iter = ((k, fib(k, "fast")) for k in indices)

    if fmt == "none":
        for _ in terms_iter:
            pass
    elif fmt == "bin":
        buf = bytearray()
        pack = _FIBC_HEADER.pack
        magic = FIBC_MAGIC
        ver = FIBC_VERSION
        for k, val in terms_iter:
            bitlen = val.bit_length()
            limbs = 0 if bitlen == 0 else ((bitlen - 1) >> 6) + 1
            nbytes = limbs << 3
            if 24 + nbytes >= STREAM_BUFFER:
                if buf:
                    out_write(bytes(buf))
                    buf.clear()
                out_write(pack(magic, ver, k, bitlen))
                if nbytes:
                    _write_bytes_chunked(out_write, val.to_bytes(nbytes, "little"))
            else:
                buf += pack(magic, ver, k, bitlen)
                if nbytes:
                    buf += val.to_bytes(nbytes, "little")
                if len(buf) >= STREAM_BUFFER:
                    out_write(bytes(buf))
                    buf.clear()
        if buf:
            out_write(bytes(buf))
            buf.clear()
    else:  # fmt == "exp"
        buf = bytearray()
        for _, val in terms_iter:
            buf += (format_exp(val, precision) + "\n").encode("ascii")
            if len(buf) >= STREAM_BUFFER:
                out_write(bytes(buf))
                buf.clear()
        if buf:
            out_write(bytes(buf))
            buf.clear()
    elapsed_ms = (time.perf_counter() - t0) * 1000
    return f"{algo_name} {elapsed_ms:.3f} ms\n"


def main(args):
    # L'aide l'emporte sur tout le reste, y compris à la place de la valeur d'une option.
    if "--help" in args or "-h" in args:
        out = _binary_stream("stdout")
        out.write(_USAGE_BYTES)
        out.flush()
        return 0
    try:
        algos, list_spec, fmt, precision, show_time, n = parse(args)
        if list_spec is None:
            term, durations = compute_single(algos, n)
        else:
            term = durations = None
    except CliError as e:
        err = _binary_stream("stderr")
        err.write(f"fib: {e}\n".encode("ascii"))
        err.flush()
        return e.code

    if list_spec is None:
        if fmt != "none":
            out = _binary_stream("stdout")
            if fmt == "bin":
                _write_fibc_single(out.write, n, term)
            else:
                out.write((format_exp(term, precision) + "\n").encode("ascii"))
            # Les termes avant les durées, même sur un pipe qui fusionne stdout et stderr.
            out.flush()
        if show_time:
            err = _binary_stream("stderr")
            err.write("".join(durations).encode("ascii"))
            err.flush()
        return 0

    out = _binary_stream("stdout") if fmt != "none" else None
    duration_line = _stream_list(list_spec, fmt, precision, None if out is None else out.write)
    if out is not None:
        out.flush()
    if show_time:
        err = _binary_stream("stderr")
        err.write(duration_line.encode("ascii"))
        err.flush()
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
