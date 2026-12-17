"""Seam 1 : la bibliothèque binaire pure et les gardes PERF-PY-*.
Les attendus viennent de l'oracle binaire canonique (contracts/oracle.fibc) ou de faits mathématiques.
Zéro decimal, zéro conversion base 10 d'un nombre de Fibonacci.
Chaque test porte son identifiant en tête de sa docstring : grep BIB-05 python/."""
import ast
import io
import os
import struct
import subprocess
import sys
import time
import types
import unittest
from functools import cache
from pathlib import Path
from unittest import mock

from fib import (
    _ALGOS,
    COMPARISON,
    DEFAULT_PRECISION,
    FIBC_MAGIC,
    FIBC_MAX_BITLEN,
    FIBC_VERSION,
    FORMATS,
    MAX_LIST,
    MAX_PRECISION,
    MAX_TERM,
    MIN_PRECISION,
    STREAM_BUFFER,
    USAGE,
    WRITE_CHUNK,
    _fast,
    _iterative,
    _matrix,
    compute_single,
    encode_fibc,
    fib,
    fib_list,
    fib_pair,
    format_exp,
    iter_fib_range,
    iter_fibc_frames,
    main,
    parse,
    read_fibc_frame,
)

ALGOS = ("iterative", "matrix", "fast")
HERE = Path(__file__).resolve().parent
ORACLE = HERE.parent / "contracts" / "oracle.fibc"
FIB = HERE / "fib.py"
_FIBC_HEADER = struct.Struct("<4sIQQ")
# True : bool hérite d'int, donc le type de l'indice l'admet, et `isinstance(n, int)` le laisserait passer.
REFUSED = ((-1, ValueError), (1.5, TypeError), (float("nan"), TypeError), (0.0, TypeError), (True, TypeError))
# PERF-PY-27 : (arguments après --time, algorithmes exécutés dans l'ordre).
EXECUTED = (
    (["10"], ["fast"]),
    (["--algo", "iterative", "10"], ["iterative"]),
    (["--algo", "matrix", "10"], ["matrix"]),
    (["--algo", "all", "10"], ["fast", "iterative", "matrix"]),
    (["--exp", "10"], ["fast"]),
    (["--format", "none", "--algo", "matrix", "10"], ["matrix"]),
)
# PERF-PY-27, volet des bornes : sous espions silencieux (0 coût à MAX_TERM = 10 milliards).
BOUNDS = (
    (["--algo", "all", "0"], ["fast", "iterative", "matrix"]),
    (["--algo", "all", str(MAX_TERM)], ["fast", "iterative", "matrix"]),
    (["--algo", "matrix", str(MAX_TERM - 1)], ["matrix"]),
    ([str(MAX_TERM - 1)], ["fast"]),
    (["--algo", "matrix", str(MAX_TERM)], ["matrix"]),
    ([str(MAX_TERM)], ["fast"]),
)
# PERF-PY-30 : indices aux bords de la plage et points intérieurs pour vérifier le routage _ALGOS.
ROUTED = (0, 1, 11, 100_000, 500_000, 5_000_000_000, MAX_TERM - 1, MAX_TERM)
# PERF-PY-31 : sommeil de l'espion (s), et écart maximal d'arrondi %.3f (ms).
SLEEP = 0.020
ROUND = 0.0005


def decode_fibc_all(data: bytes):
    """Décode un flux concaténé de trames « FIBC » v1 en liste de (n, bitlen, value, raw)."""
    frames = []
    offset = 0
    total = len(data)
    while offset < total:
        if offset + 24 > total:
            raise AssertionError(f"trame FIBC tronquée à l'octet {offset}")
        magic, version, n, bitlen = _FIBC_HEADER.unpack_from(data, offset)
        if magic != FIBC_MAGIC:
            raise AssertionError(f"magic FIBC invalide à {offset} : {magic!r}")
        if version != FIBC_VERSION:
            raise AssertionError(f"version FIBC invalide : {version}")
        if (bitlen == 0) != (n == 0):
            raise AssertionError(f"invariant bitlen==0 ssi n==0 violé (n={n}, bitlen={bitlen})")
        if bitlen > FIBC_MAX_BITLEN:
            raise AssertionError(f"bitlen FIBC hors limite (> 2^61) : {bitlen}")
        limbs = 0 if bitlen == 0 else ((bitlen - 1) >> 6) + 1
        nbytes = limbs << 3
        end = offset + 24 + nbytes
        if end > total:
            raise AssertionError(f"payload FIBC tronqué pour n={n}")
        payload = data[offset + 24 : end]
        if limbs > 0:
            top_limb = int.from_bytes(payload[-8:], "little")
            if top_limb == 0:
                raise AssertionError(f"limbe de tête nul interdit pour n={n}")
            val = int.from_bytes(payload, "little")
        else:
            val = 0
        if val.bit_length() != bitlen:
            raise AssertionError(f"bitlen incohérent pour n={n} : en-tête={bitlen}, réel={val.bit_length()}")
        frames.append((n, bitlen, val, data[offset:end]))
        offset = end
    return frames


@cache
def oracle_raw():
    """Octets bruts de contracts/oracle.fibc."""
    return ORACLE.read_bytes()


@cache
def oracle_frames():
    """F(0) … F(2000) décodés depuis contracts/oracle.fibc avec validation stricte."""
    frames = decode_fibc_all(oracle_raw())
    if len(frames) != 2001:
        raise AssertionError(f"oracle invalide : 2 001 trames attendues, {len(frames)} lues")
    for i, (n, _, _, _) in enumerate(frames):
        if n != i:
            raise AssertionError(f"oracle invalide : indice {n} à la place de {i}")
    return tuple(frames)


@cache
def oracle():
    """F(0) … F(2000) en entiers binaires purs."""
    return tuple(val for _, _, val, _ in oracle_frames())


def exact_exp_ref(x: int, precision: int) -> str:
    """Référence exacte indépendante pour format_exp(x, precision) par division entière pure sur 10**k.
    Zéro float, zéro decimal, zéro str(x) sur x."""
    if x == 0:
        return "0"
    # Trouve e exact tel que 10^e <= x < 10^(e+1) par recherche exponentielle + dichotomie entière.
    lo, hi = 0, 1
    p_hi = 10
    while p_hi <= x:
        lo = hi
        hi <<= 1
        p_hi *= p_hi
    while lo + 1 < hi:
        mid = (lo + hi) >> 1
        if 10**mid <= x:
            lo = mid
        else:
            hi = mid
    e = lo
    shift = e - (precision - 1)
    ten_p = 10**precision
    if shift <= 0:
        q = x * (10 ** (-shift))
    else:
        d = 10**shift
        q, r = divmod(x, d)
        twice_r = r << 1
        if twice_r > d or (twice_r == d and (q & 1)):
            q += 1
            if q == ten_p:
                q = 10 ** (precision - 1)
                e += 1
    digits = f"{q}"
    if precision == 1:
        return f"{digits}e+{e:02d}"
    return f"{digits[0]}.{digits[1:]}e+{e:02d}"


class BytesCounter:
    """Un faux flux binaire (sans .buffer) : compte ses appels à write et garde les octets reçus."""

    def __init__(self):
        self.calls = 0
        self.chunks = []

    def write(self, data):
        self.calls += 1
        chunk = bytes(data)
        self.chunks.append(chunk)
        return len(chunk)

    def flush(self):
        pass

    @property
    def data(self):
        return b"".join(self.chunks)


def algorithms(wrap):
    """Un with qui substitue chaque entrée de _ALGOS par wrap(nom, calcul)."""
    return mock.patch.dict(_ALGOS, {name: wrap(name, calc) for name, calc in _ALGOS.items()})


def main_captured(args):
    """main(args) avec deux BytesCounter à la place de sys.stdout et sys.stderr; rend (code, out, err)."""
    out, err = BytesCounter(), BytesCounter()
    with mock.patch("sys.stdout", out), mock.patch("sys.stderr", err):
        return main(args), out, err


def one_more(bad):
    """Le wrap de PERF-PY-26 : l'algorithme bad rend le vrai terme plus 1, les deux autres le vrai terme."""
    return lambda name, calc: lambda n: calc(n) + int(name == bad)


def spying(noted):
    """Le wrap de PERF-PY-27 : chaque entrée note son nom dans noted, puis délègue au vrai calcul."""

    def wrap(name, calc):
        def call(n):
            noted.append(name)
            return calc(n)

        return call

    return wrap


def silent(noted):
    """Le wrap de PERF-PY-27 (volet des bornes) et de PERF-PY-30 : note son nom et rend 0 si n==0 sinon 1
    (respectant l'invariant FIBC bitlen==0 ssi n==0 sans rien calculer)."""

    def wrap(name, calc):
        def call(n):
            noted.append(name)
            return 1 if n > 0 else 0

        return call

    return wrap


def code_names(code):
    """Les noms de globales et d'attributs que lit cet objet code, ceux des objets code de ses constantes compris."""
    names = set(code.co_names)
    for const in code.co_consts:
        if isinstance(const, types.CodeType):
            names |= code_names(const)
    return names


def sleep_timed(slept):
    """Dort SLEEP secondes, et note dans slept la durée de ce sommeil en ms, lue par time.perf_counter."""
    before = time.perf_counter()
    time.sleep(SLEEP)
    slept.append((time.perf_counter() - before) * 1000)


def sleeping(slow, slept):
    """Le wrap de PERF-PY-31 : l'entrée slow dort SLEEP (sleep_timed) avant de déléguer au vrai calcul."""

    def wrap(name, calc):
        def call(n):
            if name == slow:
                sleep_timed(slept)
            return calc(n)

        return call

    return wrap


# Flux hostiles : UTF-16 + CRLF sur les TextIOWrapper standards. fib.py écrit sur .buffer (octets bruts) et contourne
# totalement l'encodage et la traduction de fin de ligne. `kept` garde les wrappers vivants quand un test met
# sys.<flux> à None pour éviter que le finaliseur ferme le BufferedWriter sous-jacent.
HOSTILE = (
    "import io, sys\n"
    + "".join(
        f"sys.{name} = io.TextIOWrapper(sys.{name}.buffer, 'utf-16', newline='\\r\\n')\n" for name in ("stdout", "stderr")
    )
    + "kept = sys.stdout, sys.stderr\n"
)


def run_main_block(args, absent=()):
    """Exécute le bloc __main__ de fib.py dans python -I -S -c sur des flux hostiles (HOSTILE)."""
    code = "".join(
        [
            HOSTILE,
            *(f"sys.{name} = None\n" for name in absent),
            f"path = {str(FIB)!r}\n",
            "try:\n",
            "    exec(compile(open(path, 'rb').read(), path, 'exec'), {'__name__': '__main__', '__file__': path})\n",
            "except Exception:\n",
            "    import traceback; traceback.print_exc(file=sys.__stderr__); sys.exit(1)\n",
        ]
    )
    return subprocess.run([sys.executable, "-I", "-S", "-c", code, *args], capture_output=True)


def importtime_modules(*argv):
    """Lance python -I -S -X importtime avec argv; rend le processus et l'ensemble des modules importés."""
    run = subprocess.run([sys.executable, "-I", "-S", "-X", "importtime", *argv], capture_output=True)
    rows = (line for line in run.stderr.splitlines() if line.startswith(b"import time:"))
    return run, {row.rpartition(b"|")[2].strip().decode("ascii") for row in rows}


def run_fib(code, *args):
    """Lance `import fib` puis `code` dans python -I -S -c; stdout va au puits, stderr revient en texte ASCII."""
    prelude = "import sys; sys.path.insert(0, sys.argv[1]); import fib\n"
    command = [sys.executable, "-I", "-S", "-c", prelude + code, str(HERE), *args]
    return subprocess.run(
        command, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, encoding="ascii", errors="replace", timeout=60
    )


class TestFib(unittest.TestCase):
    def assert_no_heavy_import(self, args):
        """Vérifie que fib.main(args) dans un processus neuf ne charge ni re, ni decimal, ni _pylong, ni math."""
        code = (
            "assert fib.main(sys.argv[2:]) == 0\n"
            "assert not {'re', 'decimal', '_pylong', 'math'} & set(sys.modules), sorted(sys.modules)"
        )
        run = run_fib(code, *args)
        self.assertEqual(run.returncode, 0, run.stderr)

    # --- Bibliothèque (BIB-01 à BIB-18) ---

    def test_BIB_01_fib_0_iterative_vaut_0(self):
        """BIB-01 : fib(0, "iterative") vaut 0."""
        self.assertEqual(fib(0, "iterative"), oracle()[0])

    def test_BIB_02_fib_1_iterative_vaut_1(self):
        """BIB-02 : fib(1, "iterative") vaut 1."""
        self.assertEqual(fib(1, "iterative"), oracle()[1])

    def test_BIB_03_fib_2_iterative_vaut_1(self):
        """BIB-03 : fib(2, "iterative") vaut 1."""
        self.assertEqual(fib(2, "iterative"), oracle()[2])

    def test_BIB_04_fib_10_iterative_vaut_55(self):
        """BIB-04 : fib(10, "iterative") vaut 55."""
        self.assertEqual(fib(10, "iterative"), oracle()[10])

    def test_BIB_05_iterative_suit_l_oracle_de_0_a_2000(self):
        """BIB-05 : iterative suit l'oracle binaire de F(0) à F(2000)."""
        for n, want in enumerate(oracle()):
            with self.subTest(n=n):
                self.assertEqual(fib(n, "iterative"), want)

    def test_BIB_06_fast_suit_l_oracle_de_0_a_2000(self):
        """BIB-06 : fast suit l'oracle binaire de F(0) à F(2000)."""
        for n, want in enumerate(oracle()):
            with self.subTest(n=n):
                self.assertEqual(fib(n, "fast"), want)

    def test_BIB_07_matrix_suit_l_oracle_de_0_a_2000(self):
        """BIB-07 : matrix suit l'oracle binaire de F(0) à F(2000)."""
        for n, want in enumerate(oracle()):
            with self.subTest(n=n):
                self.assertEqual(fib(n, "matrix"), want)

    def test_BIB_08_les_trois_algorithmes_concordent_a_100000(self):
        """BIB-08 : les trois algorithmes concordent à 100 000, sur un terme de 69 424 bits."""
        want = fib(100000, "fast")
        for algo in ("iterative", "matrix"):
            with self.subTest(algo=algo):
                self.assertEqual(fib(100000, algo), want)
        self.assertEqual(want.bit_length(), 69424)
        self.assertEqual(format_exp(want), "2.597407e+20898")

    def test_BIB_09_cassini_a_100000(self):
        """BIB-09 : l'identité de Cassini tient à 100 000 pour les trois algorithmes."""
        for algo in ALGOS:
            with self.subTest(algo=algo):
                before, at, after = (fib(n, algo) for n in (99999, 100000, 100001))
                self.assertEqual(before * after - at**2, 1)

    def test_BIB_10_fib_list_0_ne_contient_que_f0(self):
        """BIB-10 : fib_list(0) ne contient que F(0) en int pur."""
        self.assertEqual(fib_list(0), list(oracle()[:1]))

    def test_BIB_11_fib_list_1_contient_f0_et_f1(self):
        """BIB-11 : fib_list(1) contient F(0) et F(1) en int pur."""
        self.assertEqual(fib_list(1), list(oracle()[:2]))

    def test_BIB_12_fib_list_2000_suit_l_oracle(self):
        """BIB-12 : fib_list(2000) suit l'oracle binaire en int pur."""
        self.assertEqual(fib_list(2000), list(oracle()))

    def test_BIB_13_un_algorithme_inconnu_est_refuse(self):
        """BIB-13 : un algorithme inconnu est refusé."""
        for algo in ("all", "bogus", "", "FAST"):
            with self.subTest(algo=algo), self.assertRaises(ValueError):
                fib(5, algo)

    def test_BIB_14_un_indice_negatif_ou_non_entier_est_refuse(self):
        """BIB-14 : un indice négatif ou non entier est refusé par toute l'API bibliothèque."""
        for n, error in REFUSED:
            for algo in ALGOS:
                with self.subTest(n=n, algo=algo), self.assertRaises(error):
                    fib(n, algo)
            with self.subTest(n=n, api="fib_list"), self.assertRaises(error):
                fib_list(n)
            with self.subTest(n=n, api="fib_pair"), self.assertRaises(error):
                fib_pair(n)
            with self.subTest(n=n, api="iter_fib_range_start"), self.assertRaises(error):
                iter_fib_range(n, 5)
            with self.subTest(n=n, api="iter_fib_range_end"), self.assertRaises(error):
                iter_fib_range(0, n)
            with self.subTest(n=n, api="format_exp"), self.assertRaises(error):
                format_exp(n)
        with self.assertRaises(ValueError):
            iter_fib_range(10, 5)

    def test_BIB_15_fib_pair_suit_l_oracle_et_cassini_1m(self):
        """BIB-15 : fib_pair(n) rend (F(n), F(n+1)) sur 0..1999, les puissances de 2 et 1 000 000."""
        ora = oracle()
        for n in range(2000):
            with self.subTest(n=n):
                self.assertEqual(fib_pair(n), (ora[n], ora[n + 1]))
        f_prev, f_at = fib_pair(999_999)
        f_at2, f_next = fib_pair(1_000_000)
        self.assertEqual(f_at, f_at2)
        self.assertEqual(f_at, fib(1_000_000, "fast"))
        self.assertEqual(f_prev * f_next - f_at * f_at, 1)

    def test_BIB_16_iter_fib_range_streaming_plages(self):
        """BIB-16 : iter_fib_range(start, end) génère exactement (k, F(k)) sur 0..N, A..B et A..A."""
        ora = oracle()
        for start, end in ((0, 0), (0, 1), (0, 2000), (1, 1), (10, 10), (17, 250), (1990, 2000)):
            with self.subTest(start=start, end=end):
                got = list(iter_fib_range(start, end))
                want = [(k, ora[k]) for k in range(start, end + 1)]
                self.assertEqual(got, want)

    def test_BIB_17_encode_fibc_correspond_octet_pour_octet_a_l_oracle(self):
        """BIB-17 : encode_fibc(n, F(n)) produit exactement les 2 001 trames de contracts/oracle.fibc."""
        for n, bitlen, val, raw in oracle_frames():
            with self.subTest(n=n):
                encoded = encode_fibc(n, val)
                self.assertEqual(encoded, raw)
                self.assertEqual(len(encoded), 24 + (0 if bitlen == 0 else (((bitlen - 1) >> 6) + 1) * 8))

    def test_BIB_18_format_exp_contrat_arrondi_reports_et_oracle(self):
        """BIB-18 : format_exp(x, P) respecte le contrat exact (0, P=1..34, half-to-even, report 9.999->1.000, O(1))."""
        for p in (1, 2, 7, 17, 24, 25, 34):
            self.assertEqual(format_exp(0, p), "0")
        for bad_p, exc in ((0, ValueError), (35, ValueError), (-1, ValueError), (True, TypeError), (7.0, TypeError)):
            with self.subTest(bad_p=bad_p), self.assertRaises(exc):
                format_exp(10, bad_p)

        # Cas limites explicites : petits, <= 128 bits, > 128 bits, demi-entiers pairs/impairs, reports 9.999...
        explicit = (
            (1, 1, "1e+00"),
            (1, 7, "1.000000e+00"),
            (9, 1, "9e+00"),
            (10, 1, "1e+01"),
            (55, 7, "5.500000e+01"),
            (85, 1, "8e+01"),  # half-to-even pair
            (95, 1, "1e+02"),  # half-to-even impair + report
            (999, 2, "1.0e+03"),
            (9_999_995, 7, "9.999995e+06"),
            (99_999_995, 7, "1.000000e+08"),  # 9.9999995 -> impair -> report
            (99_999_985, 7, "9.999998e+07"),  # 9.9999985 -> pair
            (10**50, 7, "1.000000e+50"),
            (10**50 - 1, 7, "1.000000e+50"),
            (10**50 + 1, 7, "1.000000e+50"),
            (10**50 - 5 * 10**42, 7, "1.000000e+50"),  # 9.9999995e+49 -> impair -> report
            (10**50 - 15 * 10**42, 7, "9.999998e+49"),  # 9.9999985e+49 -> pair
            (10**50 - 15 * 10**42 + 1, 7, "9.999999e+49"),
            (10**50 - 15 * 10**42 - 1, 7, "9.999998e+49"),
            (95 * 10**48, 1, "1e+50"),
            (85 * 10**48, 1, "8e+49"),
            (10**500 + 1, 7, "1.000000e+500"),
            (10**500 - 1, 34, "1." + "0" * 33 + "e+500"),
            # Force un retry w=128 -> w=256 (< b) pour éprouver _pow5_interval hors table (bits > 224).
            (10**1500 - 5 * 10**1492 + (1 << 4750), 7, "1.000000e+1500"),
            (10**1500 - 5 * 10**1492 - (1 << 4750), 7, "9.999999e+1499"),
            (10**1500 - 15 * 10**1492 + (1 << 4750), 7, "9.999999e+1499"),
            (10**1500 - 15 * 10**1492 - (1 << 4750), 7, "9.999998e+1499"),
        )
        for x, p, want in explicit:
            with self.subTest(bits=x.bit_length(), p=p, want=want):
                self.assertEqual(format_exp(x, p), want)
                self.assertEqual(exact_exp_ref(x, p), want)

        # Frontières 64, 128 et 192 bits (notamment net_shift < 0 à 193 bits, P = 34).
        boundary_vals = (
            (1 << 64) - 1,
            1 << 64,
            (1 << 128) - 1,
            1 << 128,
            (1 << 192) - 1,
            1 << 192,
            (1 << 192) + 1,
            (1 << 256) - 1,
            1 << 256,
        )
        for x in boundary_vals:
            for p in (1, 7, 17, 24, 25, 34):
                with self.subTest(bits=x.bit_length(), p=p):
                    self.assertEqual(format_exp(x, p), exact_exp_ref(x, p))

        # Validation exhaustive sur tout l'oracle F(0)..F(2000) pour P = 1, 7, 17, 34.
        for n, val in enumerate(oracle()):
            for p in (1, 7, 17, 34):
                with self.subTest(oracle_n=n, p=p):
                    self.assertEqual(format_exp(val, p), exact_exp_ref(val, p))

        # Grands termes Fibonacci connus (zéro conversion base 10).
        self.assertEqual(format_exp(fib(10_000, "fast"), 7), "3.364476e+2089")
        self.assertEqual(format_exp(fib(100_000, "fast"), 7), "2.597407e+20898")
        self.assertEqual(format_exp(fib(1_000_000, "fast"), 7), "1.953282e+208987")

    # --- CLI et contrats (CLI-*) ---

    def test_CLI_help_exact_partout(self):
        """CLI-HELP : --help et -h partout écrivent USAGE exact en ASCII LF et sortent en 0."""
        expected_usage = (
            b"usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N\n"
            b"       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...\n"
            b"       fib --help\n"
        )
        self.assertEqual(USAGE.encode("ascii"), expected_usage)
        for args in (["--help"], ["-h"], ["--algo", "--help"], ["--format", "-h"], ["--precision", "--help"], ["--bogus", "-h"]):
            with self.subTest(args=args):
                code, out, err = main_captured(args)
                self.assertEqual((code, out.data, err.calls), (0, expected_usage, 0))

    def test_CLI_formats_exp_precision_et_precedence(self):
        """CLI-FMT : --format bin|exp|none, --exp (dernier gagne) et --precision 1..34."""
        code, out, err = main_captured(["10"])
        self.assertEqual((code, out.data, err.calls), (0, oracle_frames()[10][3], 0))

        code, out, err = main_captured(["--exp", "10"])
        self.assertEqual((code, out.data, err.calls), (0, b"5.500000e+01\n", 0))

        code, out, err = main_captured(["--format", "bin", "--exp", "--precision", "3", "10"])
        self.assertEqual((code, out.data, err.calls), (0, b"5.50e+01\n", 0))

        code, out, err = main_captured(["--exp", "--format=bin", "10"])
        self.assertEqual((code, out.data, err.calls), (0, oracle_frames()[10][3], 0))

        code, out, err = main_captured(["--exp", "--format", "none", "--time", "10"])
        self.assertEqual((code, out.calls), (0, 0))
        self.assertRegex(err.data, rb"\Afast \d+\.\d{3} ms\n\Z")

        code, out, err = main_captured(["--format=exp", "--precision=00001", "10"])
        self.assertEqual((code, out.data, err.calls), (0, b"6e+01\n", 0))

        # Erreurs de format et de précision (code 2, stdout vide, 1 ligne ASCII fib: ...\n).
        bad_cases = (
            ["--format"],
            ["--format="],
            ["--format", "dec", "10"],
            ["--exp=1", "10"],
            ["--list=10"],
            ["--time=1", "10"],
            ["--precision"],
            ["--precision="],
            ["--precision", "0", "10"],
            ["--precision", "000", "10"],
            ["--precision", "35", "10"],
            ["--precision", "-1", "10"],
            ["--precision", "+7", "10"],
            ["--precision", "7.0", "10"],
            ["--precision", "99", "--precision", "7", "10"],
            ["--list", "--algo", "fast", "10"],
            ["--algo", "fast", "--list", "10"],
        )
        for args in bad_cases:
            with self.subTest(args=args):
                code, out, err = main_captured(args)
                self.assertEqual((code, out.calls), (2, 0))
                self.assertRegex(err.data, rb"\Afib: [ -~]*\n\Z")

    def test_CLI_list_modes_N_range_et_indices(self):
        """CLI-LIST : --list N (0..N), A..B et n1,n2,... en bin, exp et none, plus rejets."""
        # --list 2000 en bin égale contracts/oracle.fibc octet pour octet !
        code, out, err = main_captured(["--list", "2000"])
        self.assertEqual((code, err.calls), (0, 0))
        self.assertEqual(out.data, oracle_raw())

        # --list A..B en bin avec --time -> rapporte iterative
        code, out, err = main_captured(["--list", "--time", "10..15"])
        self.assertEqual(code, 0)
        self.assertEqual(out.data, b"".join(oracle_frames()[k][3] for k in range(10, 16)))
        self.assertRegex(err.data, rb"\Aiterative \d+\.\d{3} ms\n\Z")

        # --list A..A (un seul terme) et --list A..B avec --exp
        code, out, err = main_captured(["--list", "--exp", "--precision", "4", "10..12"])
        self.assertEqual(code, 0)
        self.assertEqual(out.data, b"5.500e+01\n8.900e+01\n1.440e+02\n")

        code, out, err = main_captured(["--list", "5..5"])
        self.assertEqual((code, out.data, err.calls), (0, oracle_frames()[5][3], 0))

        # --list n1,n2,... (doublons et non trié autorisés) avec --time -> rapporte fast
        code, out, err = main_captured(["--list", "--time", "10,0,5,10"])
        self.assertEqual(code, 0)
        want = b"".join(oracle_frames()[k][3] for k in (10, 0, 5, 10))
        self.assertEqual(out.data, want)
        self.assertRegex(err.data, rb"\Afast \d+\.\d{3} ms\n\Z")

        # --list --format none -> stdout vide, --time présent
        code, out, err = main_captured(["--list", "--format", "none", "--time", "0..50"])
        self.assertEqual((code, out.calls), (0, 0))
        self.assertRegex(err.data, rb"\Aiterative \d+\.\d{3} ms\n\Z")

        # Bornes de parse() pour --list A..B et n1,n2,...
        _, spec, _, _, _, _ = parse(["--list", f"{MAX_TERM - MAX_LIST}..{MAX_TERM}"])
        self.assertEqual(spec, ("range", MAX_TERM - MAX_LIST, MAX_TERM))
        _, spec, _, _, _, _ = parse(["--list", ",".join(["0"] * (MAX_LIST + 1))])
        self.assertEqual(spec[0], "indices")
        self.assertEqual(len(spec[1]), MAX_LIST + 1)

        bad_lists = (
            ["--list", str(MAX_LIST + 1)],
            ["--list", f"0..{MAX_LIST + 1}"],
            ["--list", "10..5"],
            ["--list", "1..2..3"],
            ["--list", "1.."],
            ["--list", "..5"],
            ["--list", ".."],
            ["--list", "1,"],
            ["--list", ",1"],
            ["--list", "1,,2"],
            ["--list", ","],
            ["--list", "1..2,3"],
            ["--list", f"{MAX_TERM + 1},1"],
            ["--list", f"0..{MAX_TERM + 1}"],
            ["--list", ",".join(["0"] * (MAX_LIST + 2))],
        )
        for args in bad_lists:
            with self.subTest(args=args):
                code, out, err = main_captured(args)
                self.assertEqual((code, out.calls), (2, 0))
                self.assertRegex(err.data, rb"\Afib: [ -~]*\n\Z")

    # --- Gardes de performance et d'invariants (PERF-PY-*) ---

    def test_PERF_PY_01_aucune_fuite_decimal_ni_base10_dans_fib_py(self):
        """PERF-PY-01 : garde statique (source + AST) anti-base-10 et anti-decimal sur python/fib.py."""
        src = FIB.read_text(encoding="utf-8")
        forbidden = (
            "decimal",
            "Decimal",
            "set_int_max_str_digits",
            "DECIMAL_FROM",
            "_fib_decimal",
            "_exact_decimal",
            "_text(",
            "STR_FROM_BITS",
            "CHUNK_DIGITS",
            "LEAF_DIGITS",
            "SMALL_BITS",
            "import math",
            "float(",
            "str(",
        )
        for token in forbidden:
            with self.subTest(token=token):
                self.assertNotIn(token, src)
        tree = ast.parse(src, filename=str(FIB))
        for node in ast.walk(tree):
            if isinstance(node, ast.Import):
                for alias in node.names:
                    self.assertNotIn(alias.name, {"decimal", "math", "re"})
            elif isinstance(node, ast.ImportFrom):
                self.assertNotIn(node.module, {"decimal", "math", "re"})
            elif isinstance(node, ast.Call) and isinstance(node.func, ast.Name):
                self.assertNotIn(node.func.id, {"str", "float", "Decimal"})

    def test_PERF_PY_08_demarrage_et_calculs_sans_import_lourd(self):
        """PERF-PY-08 : ni re, ni decimal, ni _pylong, ni math ne sont chargés (terme, --algo all, --exp, --list)."""
        for args in (
            ["100000"],
            ["--algo", "all", "100000"],
            ["--exp", "--precision", "34", "100000"],
            ["--list", "2000"],
            ["--list", "--exp", "2000"],
            ["--list", "100..200"],
            ["--list", "10,100,1000,10000"],
        ):
            with self.subTest(args=args):
                self.assert_no_heavy_import(args)

    def test_PERF_PY_20_pythonioencoding_ne_corrompt_ni_fibc_ni_ascii(self):
        """PERF-PY-20 : hors -I et avec PYTHONIOENCODING=utf-16, la sortie binaire FIBC et ASCII (--exp, --time,
        --help, erreur) reste intacte en octets bruts et \\n."""
        env = {name: value for name, value in os.environ.items() if not name.startswith("PYTHON")}
        env["PYTHONIOENCODING"] = "utf-16"
        run = subprocess.run([sys.executable, "-S", str(FIB), "--time", "50"], capture_output=True, env=env)
        self.assertEqual((run.returncode, run.stdout), (0, oracle_frames()[50][3]), run.stderr)
        self.assertRegex(run.stderr, rb"\Afast \d+\.\d{3} ms\n\Z")

        run_exp = subprocess.run([sys.executable, "-S", str(FIB), "--exp", "--time", "50"], capture_output=True, env=env)
        self.assertEqual((run_exp.returncode, run_exp.stdout), (0, b"1.258627e+10\n"), run_exp.stderr)
        self.assertRegex(run_exp.stderr, rb"\Afast \d+\.\d{3} ms\n\Z")

    def test_PERF_PY_22_la_liste_streame_par_tampon_de_64_kio(self):
        """PERF-PY-22 : --list 10000 en bin et en exp écrit par tampon STREAM_BUFFER (64 Kio) en streaming O(N) RAM."""
        self.assertEqual(STREAM_BUFFER, 65_536)

        # --list 10000 en bin (~4,5 Mo -> ~70 appels à write au lieu de 10 001).
        code, out, err = main_captured(["--list", "10000"])
        self.assertEqual((code, err.calls), (0, 0))
        self.assertLessEqual(out.calls, 120)
        frames = decode_fibc_all(out.data)
        self.assertEqual(len(frames), 10001)
        self.assertEqual([v for _, _, v, _ in frames[:2001]], list(oracle()))
        for i in range(2, len(frames)):
            if frames[i][2] != frames[i - 1][2] + frames[i - 2][2]:
                self.fail(f"récurrence rompue à i={i}")

        # --list 10000 en exp (~140 Kio -> ~3 appels à write au lieu de 10 001).
        code, out, err = main_captured(["--list", "--exp", "10000"])
        self.assertEqual((code, err.calls), (0, 0))
        self.assertLessEqual(out.calls, 10)
        lines = out.data.decode("ascii").split("\n")
        self.assertEqual(len(lines), 10002)
        self.assertEqual(lines[-1], "")
        self.assertEqual(lines[0], "0")
        self.assertEqual(lines[10], "5.500000e+01")
        self.assertEqual(lines[10000], "3.364476e+2089")

    def test_PERF_PY_23_un_flux_standard_absent_au_lancement_ne_change_pas_le_code(self):
        """PERF-PY-23 : un flux standard à None (fd 1 ou 2 fermé) reçoit os.devnull en 'wb' paresseusement."""
        for args, out, code in ((["10"], oracle_frames()[10][3], 0), (["--exp", "10"], b"5.500000e+01\n", 0), (["--bogus", "5"], b"", 2)):
            with self.subTest(absent="stderr", args=args):
                run = run_main_block(args, ["stderr"])
                self.assertEqual((run.stdout, run.returncode), (out, code), run.stderr)
        with self.subTest(absent="stdout", args=["--bogus", "5"]):
            run = run_main_block(["--bogus", "5"], ["stdout"])
            self.assertEqual(run.returncode, 2, run.stderr)
            self.assertRegex(run.stderr, rb"\Afib: [ -~]*\n\Z")
        with self.subTest(absent="stdout", args=["10"]):
            run = run_main_block(["10"], ["stdout"])
            self.assertEqual((run.returncode, run.stderr), (0, b""))

    def test_PERF_PY_24_le_lancement_normal_de_la_cli_n_ajoute_pas_os_au_demarrage_nu(self):
        """PERF-PY-24 : l'import os reste paresseux (absent d'un lancement normal python -I -S fib.py)."""
        _, witness = importtime_modules("-c", "import os")
        self.assertIn("os", witness)
        _, bare = importtime_modules("-c", "pass")
        if "os" in bare:
            self.skipTest("os est chargé au démarrage nu sous -I -S")
        run, names = importtime_modules(str(FIB), "10")
        self.assertEqual(run.stdout, oracle_frames()[10][3])
        self.assertNotIn("os", names - bare)
        self.assertNotIn("decimal", names)

    def test_PERF_PY_26_si_un_algorithme_discorde_all_rend_3_sans_stdout_ni_duree(self):
        """PERF-PY-26 : code 3, stdout vide, une seule ligne fib: ASCII sans durée sur discordance --algo all."""
        for fmt in FORMATS:
            for bad in COMPARISON:
                with self.subTest(fmt=fmt, bad=bad), algorithms(one_more(bad)):
                    code, out, err = main_captured(["--time", "--format", fmt, "--algo", "all", "10"])
                    self.assertEqual(code, 3)
                    self.assertEqual(out.calls, 0, f"stdout a reçu {out.chunks!r}")
                    self.assertEqual(err.calls, 1, f"stderr a reçu {err.chunks!r}")
                    self.assertRegex(err.data, rb"\Afib: [ -~]*\n\Z")
                    self.assertNotRegex(err.data, rb"\d\.\d{3} ms")

    def duration_pairs(self, code, err):
        """Analyse les lignes `<algo> <ms> ms\\n` sur stderr binaire et rend les couples (nom, ms)."""
        text = err.data.decode("ascii")
        self.assertEqual(code, 0, f"stderr a reçu {err.chunks!r}")
        self.assertRegex(text, r"\A(?:\w+ \d+\.\d{3} ms\n)+\Z")
        return [(name, float(ms)) for name, ms, _ in map(str.split, text.splitlines())]

    def assert_executed(self, args, algos, noted):
        code, out, err = main_captured(["--time", *args])
        names = [name for name, _ in self.duration_pairs(code, err)]
        self.assertEqual(names, algos, "les lignes de durée")
        self.assertEqual(noted, names, "les algorithmes exécutés")
        return out

    def test_PERF_PY_27_l_algorithme_nomme_s_execute_et_porte_sa_ligne_de_duree(self):
        """PERF-PY-27 : l'algorithme nommé s'exécute et porte sa ligne de durée, jusqu'aux bornes MAX_TERM."""
        for args, algos in EXECUTED:
            noted = []
            with self.subTest(args=args), algorithms(spying(noted)):
                self.assert_executed(args, algos, noted)
        for args, algos in BOUNDS:
            noted = []
            with self.subTest(args=args, bornes=True), algorithms(silent(noted)):
                out = self.assert_executed(args, algos, noted)
                n_val = int(args[-1])
                self.assertEqual(out.data, encode_fibc(n_val, 1 if n_val > 0 else 0))

    def test_PERF_PY_29_des_flux_utf_16_en_crlf_sortent_en_binaire_et_ascii_lf(self):
        """PERF-PY-29 : sur des flux hostiles UTF-16 + CRLF, le bloc __main__ sort FIBC brut et ASCII LF."""
        probe = HOSTILE + "sys.stdout.write('a\\n'); sys.stderr.write('b\\n')\n"
        witness = subprocess.run([sys.executable, "-I", "-S", "-c", probe], capture_output=True)
        self.assertEqual((witness.stdout.decode("utf-16"), witness.stderr.decode("utf-16")), ("a\r\n", "b\r\n"))

        cases = (
            (["--list", "3"], b"".join(oracle_frames()[k][3] for k in range(4)), rb"\A\Z", 0),
            (["--time", "50"], oracle_frames()[50][3], rb"\Afast \d+\.\d{3} ms\n\Z", 0),
            (["--exp", "--time", "50"], b"1.258627e+10\n", rb"\Afast \d+\.\d{3} ms\n\Z", 0),
            (["--bogus", "5"], b"", rb"\Afib: [ -~]*\n\Z", 2),
        )
        for args, out, err, code in cases:
            with self.subTest(args=args):
                run = run_main_block(args)
                self.assertEqual((run.stdout, run.returncode), (out, code), run.stderr)
                self.assertRegex(run.stderr, err)

    def test_PERF_PY_30_chaque_nom_d_algorithme_aiguille_vers_sa_propre_fonction(self):
        """PERF-PY-30 : _ALGOS aiguille par identité vers _iterative, _matrix et _fast, isolés entre eux."""
        routes = {"_iterative", "_matrix", "_fast", "fib", "fib_pair", "iter_fib_range", "fib_list", "_ALGOS"}
        for name, function in {"iterative": _iterative, "matrix": _matrix, "fast": _fast}.items():
            with self.subTest(algo=name):
                self.assertIs(_ALGOS.get(name), function)
                self.assertEqual(function.__name__, f"_{name}")
            with self.subTest(algo=name, corps=True):
                self.assertEqual(code_names(function.__code__) & (routes - {function.__name__}), set())
        for n in ROUTED:
            for algo in COMPARISON:
                noted = []
                with self.subTest(n=n, algo=algo), algorithms(silent(noted)):
                    fib(n, algo)
                    self.assertEqual(noted, [algo])

    def assert_measured(self, args, slept, slow, names):
        before = time.perf_counter()
        code, _, err = main_captured(["--time", *args])
        wall = (time.perf_counter() - before) * 1000
        pairs = self.duration_pairs(code, err)
        self.assertEqual([name for name, _ in pairs], names)
        durations = [ms for _, ms in pairs]
        slow_ms = durations[names.index(slow)]
        self.assertEqual(len(slept), 1, "un seul sommeil")
        self.assertGreaterEqual(slept[0], SLEEP * 1000 / 2, "témoin : le sommeil chronométré")
        self.assertGreaterEqual(slow_ms + ROUND, slept[0], f"la ligne {slow} est plus courte que son sommeil")
        self.assertLessEqual(sum(durations), wall + len(durations) * ROUND, "les lignes dépassent l'appel")

    def test_PERF_PY_31_la_duree_de_chaque_ligne_couvre_son_calcul_et_tient_dans_l_appel(self):
        """PERF-PY-31 : chaque ligne --time mesure réellement son calcul (terme unique, --list N, A..B, n1,n2,...)."""
        for slow in COMPARISON:
            slept = []
            with self.subTest(slow=slow), algorithms(sleeping(slow, slept)):
                self.assert_measured(["--algo", "all", "10"], slept, slow, list(COMPARISON))

        for list_arg in ("10", "5..10"):
            slept = []

            def slow_range(start, end, _slept=slept):
                sleep_timed(_slept)
                return iter_fib_range(start, end)

            with self.subTest(list_arg=list_arg), mock.patch("fib.iter_fib_range", slow_range):
                self.assert_measured(["--list", list_arg], slept, "iterative", ["iterative"])

        slept = []
        called = [False]

        def slow_fast_once(name, calc):
            def call(n):
                if name == "fast" and not called[0]:
                    called[0] = True
                    sleep_timed(slept)
                return calc(n)

            return call

        with self.subTest(list_arg="5,10"), algorithms(slow_fast_once):
            self.assert_measured(["--list", "5,10"], slept, "fast", ["fast"])

    def test_PERF_PY_32_un_grand_terme_binaire_unique_s_ecrit_par_tranches_sans_copier_header_plus_payload(self):
        """PERF-PY-32 : au-delà de WRITE_CHUNK (1 Mio), un terme binaire unique écrit l'en-tête 24 o puis découpe
        le payload par tranches <= WRITE_CHUNK."""
        self.assertEqual(WRITE_CHUNK, 1_048_576)
        # Sous le seuil : 1 seul write (header + payload).
        small_val = 1 << 100
        with mock.patch("fib.compute_single", return_value=(small_val, [])):
            code, out, err = main_captured(["10"])
        self.assertEqual((code, err.calls, out.calls), (0, 0, 1))
        self.assertEqual(out.data, encode_fibc(10, small_val))

        # Au-delà de WRITE_CHUNK : payload de 2 Mio + 8 octets -> 1 header + 3 tranches payload = 4 writes.
        nbytes = 2 * WRITE_CHUNK + 8
        big_val = 1 << (nbytes * 8 - 1)
        with mock.patch("fib.compute_single", return_value=(big_val, ["fast 1.000 ms\n"])):
            code, out, err = main_captured(["--time", "10"])
        self.assertEqual(code, 0)
        self.assertEqual(out.calls, 4)
        self.assertEqual(len(out.chunks[0]), 24)
        self.assertTrue(all(len(c) <= WRITE_CHUNK for c in out.chunks[1:]))
        self.assertEqual(out.data, encode_fibc(10, big_val))
        self.assertEqual(err.data, b"fast 1.000 ms\n")

    def test_PERF_PY_34_bornes_10_milliards_et_100000_sans_pylong_sur_indice_demesure(self):
        """PERF-PY-34 : MAX_TERM = 10 000 000 000, MAX_LIST = 100 000 et rejet par longueur avant int() sans _pylong."""
        self.assertEqual((MAX_TERM, MAX_LIST), (10_000_000_000, 100_000))
        for label, args in (
            ("term_max+1", ["10000000001"]),
            ("term_zeros_max+1", ["0" * 5000 + "10000000001"]),
            ("list_max+1", ["--list", "100001"]),
            ("list_zeros_max+1", ["--list", "0" * 5000 + "100001"]),
        ):
            with self.subTest(refuse=label):
                code, out, err = main_captured(args)
                self.assertEqual((code, out.calls), (2, 0))
                self.assertRegex(err.data, rb"\Afib: [ -~]*\n\Z")
        for label, arg, want in (
            ("zeros_5", "0" * 5000 + "5", oracle_frames()[5][3]),
            ("zeros_only", "0" * 5000, oracle_frames()[0][3]),
        ):
            with self.subTest(valide=label):
                code, out, err = main_captured([arg])
                self.assertEqual((code, out.data, err.calls), (0, want, 0))
        run = run_fib(
            "assert fib.main(['9' * 100_000]) == 2\n"
            "assert fib.main(['0' * 5000]) == 0\n"
            "assert fib.main(['--precision', '9' * 100_000, '5']) == 2\n"
            "assert '_pylong' not in sys.modules, sorted(sys.modules)\n"
        )
        self.assertEqual(run.returncode, 0, run.stderr)

    def test_PERF_PY_35_fast_et_matrix_concordent_sur_parites_puissances_de_2_et_cassini_1m(self):
        """PERF-PY-35 : concordance exacte en int pur aux parités, puissances de 2 et Cassini à 1 000 000,
        avec congruences de Pisano mod 2048 et mod 1000."""
        for n in (*range(33), 63, 64, 65, 127, 128, 129, 1023, 1024, 1025, 100_000, 100_001):
            with self.subTest(n=n):
                self.assertEqual(_matrix(n), _fast(n))
        f_prev = fib(999_999, "fast")
        f_at = fib(1_000_000, "fast")
        f_next = fib(1_000_001, "fast")
        self.assertEqual(fib(999_999, "matrix"), f_prev)
        self.assertEqual(fib(1_000_000, "matrix"), f_at)
        self.assertEqual(fib(1_000_001, "matrix"), f_next)
        self.assertEqual(f_prev * f_next - f_at * f_at, 1)
        # Pisano : période de 2048 = 3072, période de 1000 = 1500.
        ora = oracle()
        self.assertEqual(f_at % 2048, ora[1_000_000 % 3072] % 2048)
        self.assertEqual(f_at % 1000, ora[1_000_000 % 1500] % 1000)

    def test_PERF_PY_36_invariants_fibc_encodeur_decodeur_streaming_et_anti_oom(self):
        """PERF-PY-36 (AUDIT-FIBPOLY-001) : encode_fibc, read_fibc_frame et iter_fibc_frames rejettent toute trame
        non canonique (bijection n==0 <=> bitlen==0, bitlen > 2^61, normalisation, troncature) sans OOM."""
        # Aller-retour streaming O(1) sur l'oracle complet (2 001 trames).
        stream = io.BytesIO(oracle_raw())
        decoded = list(iter_fibc_frames(stream))
        self.assertEqual(len(decoded), 2001)
        for i, (n, bitlen, val) in enumerate(decoded):
            self.assertEqual((n, bitlen, val), (i, oracle_frames()[i][1], oracle_frames()[i][2]))
        self.assertIsNone(read_fibc_frame(io.BytesIO(b"")))

        # Encodeur rejette bijection invalide et indice >= 2^64.
        for bad_n, bad_val in ((5, 0), (0, 1), (1 << 64, 1)):
            with self.subTest(encode=(bad_n, bad_val)), self.assertRaises(ValueError):
                encode_fibc(bad_n, bad_val)

        # Décodeur rejette tous les vecteurs négatifs ARC-03 sans pré-allocation OOM.
        good = encode_fibc(10, 55)
        make_hdr = lambda n, bl, ver=FIBC_VERSION, magic=FIBC_MAGIC: _FIBC_HEADER.pack(magic, ver, n, bl)
        bad_frames = (
            ("en-tête tronqué", good[:12]),
            ("payload absent", good[:24]),
            ("payload tronqué", good[:28]),
            ("magic invalide", b"NOPE" + good[4:]),
            ("version invalide", make_hdr(10, 6, ver=2) + good[24:]),
            ("n != 0 avec bitlen == 0", make_hdr(5, 0)),
            ("n == 0 avec bitlen != 0", make_hdr(0, 1) + (1).to_bytes(8, "little")),
            ("bitlen > 2^61", make_hdr(1, FIBC_MAX_BITLEN + 1)),
            ("bitlen == 2^61 tronqué sans OOM", make_hdr(1, FIBC_MAX_BITLEN)),
            ("bitlen == 2^64 - 1", make_hdr(1, (1 << 64) - 1)),
            ("limbe de tête nul", make_hdr(10, 65) + (55).to_bytes(8, "little") + (0).to_bytes(8, "little")),
            ("bits excédentaires au-dessus de bitlen", make_hdr(10, 5) + (55).to_bytes(8, "little")),
            ("bitlen surestimé", make_hdr(10, 64) + (55).to_bytes(8, "little")),
        )
        for label, raw in bad_frames:
            with self.subTest(decode=label), self.assertRaises(ValueError):
                read_fibc_frame(io.BytesIO(raw))
            with self.subTest(iter=label), self.assertRaises(ValueError):
                list(iter_fibc_frames(io.BytesIO(raw)))


if __name__ == "__main__":
    unittest.main()
