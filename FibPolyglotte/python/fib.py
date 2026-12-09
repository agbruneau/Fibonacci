"""Fibonacci académique : bibliothèque (fib, fib_list), puis CLI."""
import sys
import time

# Sans cela, str() d'un terme de plus de 4 300 chiffres lève ValueError (parse() rejette déjà par longueur avant int()).
sys.set_int_max_str_digits(0)


def _iterative(n):
    """Applique la définition indice par indice, avec deux termes consécutifs en mémoire."""
    a, b = 0, 1
    # Une addition par tour : deux (a += b; b += a) ne gagnent rien (mesuré : 50 ms dans les deux cas à n = 100 000).
    for _ in range(n):
        a, b = b, a + b
    return a


def _matrix(n, kind=int):
    """[[1,1],[1,0]]^n = [[F(n+1), F(n)], [F(n), F(n-1)]], par carrés successifs, du poids fort au poids faible de n.
    La puissance est symétrique, donc trois coefficients (a, b, c) suffisent : [[a, b], [b, c]]."""
    # kind : le même algorithme tourne sur int ou sur Decimal (voir _fib_decimal)
    if n < 2:
        return kind(n)
    # Le bit de tête (1) est déjà absorbé : Q^1 = [[1, 1], [1, 0]].
    a, b, c = kind(1), kind(1), kind(0)
    bits = format(n, "b")
    for bit in bits[1:-1]:
        # Trois carrés, aucun produit (un carré coûte moins) : le nouveau b = a² − c² = (a − c)(a + c) = b(a + c).
        # Libérer chaque grand temporaire mort au fil du tour coupe le pic mémoire à 10 milliards.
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
    # Dernier bit : un seul produit (3 NTT au lieu de 4 sur bit 1 via Cassini a·c − b² = (−1)^k, k = n >> 1).
    # Sur bit 1, libérer b avant s = a + c évite de le retenir (440 Mo à 10B) pendant l'addition.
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


def _fast(n, kind=int):
    """Doublement rapide : (F(k), F(k−1)) devient celui de 2k, ou de 2k+1 si le bit vaut 1, en suivant les bits de n.
    Formules de GMP, deux carrés par bit; le dernier bit ne calcule que F(n), en un seul produit."""
    if n < 2:
        return kind(n)
    f, g = kind(1), kind(0)
    # le bit de tête est déjà lu : k = 1
    *middle, last = format(n, "b")[1:]
    sign = -2  # 2·(−1)^k
    for bit in middle:
        # Libérer les grands temporaires morts avant l'étape suivante coupe le pic mémoire à 10 milliards.
        square_f = f * f
        f = None
        square_g = g * g
        g = None
        before = square_f + square_g  # F(2k−1)
        # Décomposer F(2k+1) = 4·square_f − square_g + sign libère square_f puis square_g (~880 Mo à 10B).
        odd = 4 * square_f
        del square_f
        odd = odd - square_g
        del square_g
        odd = odd + sign  # F(2k+1)
        f, g = (odd, odd - before) if bit == "1" else (odd - before, before)  # F(2k) = F(2k+1) − F(2k−1)
        del before, odd
        sign = -2 if bit == "1" else 2
    # La différence de deux carrés vaut un produit : F(2k+1) = (2f − g)(2f + g) + sign, et F(2k) = f(f + 2g).
    # f + f calculé une seule fois évite une duplication (440 Mo à 10B) et libère f et g avant le produit final.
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


# Seul aiguillage des algorithmes, en int comme en Decimal : PERF-PY-26, 27 et 28 y substituent un algorithme qui
# discorde ou qui espionne, et PERF-PY-30 en vérifie les couples nom-fonction par identité.
_ALGOS = {"iterative": _iterative, "matrix": _matrix, "fast": _fast}


def _check_index(n):
    # ni float ni bool : sans lui, fast rendrait 1 pour 1.5 et 0 pour 0.0, et True passerait pour 1
    if type(n) is not int:
        raise TypeError(f"indice invalide : {n!r}")
    # Avant tout calcul : sur n < 0, les algorithmes rendraient un terme faux au lieu d'une erreur.
    if n < 0:
        raise ValueError(f"indice invalide : {n}")


def fib(n, algo):
    """Rend F(n) par l'algorithme algo.
    Lève ValueError pour un algorithme inconnu ou un indice négatif, TypeError pour un indice qui n'est pas un int."""
    if algo not in _ALGOS:
        raise ValueError(f"algorithme inconnu : {algo!r}")
    _check_index(n)
    return _ALGOS[algo](n)


def _exact_decimal():
    """Rend (Decimal, contexte) : le contexte exact et local que les chemins en Decimal ouvrent par with."""
    # Importé ici : environ 5 ms que le calcul d'un terme en int n'a pas à payer. Contexte exact : la précision par
    # défaut arrondirait. Local : celui de l'appelant reste intact.
    from decimal import MAX_EMAX, MAX_PREC, Context, Decimal, localcontext

    return Decimal, localcontext(Context(prec=MAX_PREC, Emax=MAX_EMAX))


def _fib_decimal(n, algo):
    """F(n) en Decimal par fast ou matrix, les seuls algorithmes qui acceptent kind; mêmes refus que fib() pour n."""
    # Decimal : son str() est linéaire, et évite la conversion décimale, quadratique, d'un grand int (0,5 ms contre 54).
    if algo not in ("fast", "matrix"):
        raise ValueError(f"pas de chemin Decimal pour l'algorithme {algo!r}")
    _check_index(n)
    Decimal, exact = _exact_decimal()
    with exact:
        return _ALGOS[algo](n, Decimal)


def fib_list(n):
    """F(0) … F(n) en texte décimal, toujours par l'algorithme iterative."""
    _check_index(n)
    Decimal, exact = _exact_decimal()
    # Calculé en décimal : le texte sort sans conversion binaire → décimal, bien plus lente (int : 180 ms, ici 24 ms
    # pour n = 10 000). Liste préallouée et str lié localement pour éviter les réallocations et résolutions de globale.
    with exact:
        terms = [""] * (n + 1)
        to_str = str
        a, b = Decimal(0), Decimal(1)
        for i in range(n):
            terms[i] = to_str(a)
            a, b = b, a + b
        terms[n] = to_str(a)
    return terms


# --- CLI : adaptateur mince (PRD § 4, ADR-0002) ---

USAGE = """usage: fib [--algo iterative|matrix|fast|all] [--time] N
       fib --list [--time] N
       fib --help
"""

MAX_TERM, MAX_LIST = 10_000_000_000, 10_000

COMPARISON = ("fast", "iterative", "matrix")


class CliError(Exception):
    """Code 2 : erreur d'usage. Code 3 : discordance entre algorithmes."""

    def __init__(self, message, code=2):
        super().__init__(message)
        self.code = code


def parse(args):
    """Applique la grammaire du PRD § 4."""
    algos = None
    as_list = show_time = False
    positional = []
    # le for et next() avancent le même itérateur
    rest = iter(args)
    for a in rest:
        # --algo X : X est l'argument suivant, quel qu'il soit; chaque occurrence doit être valide, la dernière gagne.
        if a == "--algo" or a.startswith("--algo="):
            if a == "--algo":
                value = next(rest, None)
            else:
                value = a.removeprefix("--algo=")
            if value is None:
                raise CliError("--algo demande une valeur")
            if value == "all":
                algos = list(COMPARISON)
            elif value in COMPARISON:
                algos = [value]
            else:
                # l'argument fautif est cité, en ASCII
                raise CliError(f"algorithme inconnu : {ascii(value)}")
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
    # avant int() : il accepte +5, 1_000, ' 5 ' et des chiffres non ASCII.
    # isascii() et isdigit() valent [0-9]+, sans payer l'import de re (8 ms).
    if not (positional[0].isascii() and positional[0].isdigit()):
        raise CliError("indice invalide : chiffres ASCII seulement")
    bound = MAX_LIST if as_list else MAX_TERM
    # Retirer les zéros de tête et rejeter par longueur évite int() (et _pylong) sur un indice démesuré.
    digits = positional[0].lstrip("0")
    if len(digits) > len(str(bound)):
        raise CliError(f"indice hors borne ({bound} au plus)")
    n = int(digits) if digits else 0
    if n > bound:
        raise CliError(f"indice hors borne ({bound} au plus)")
    return algos or ["fast"], as_list, show_time, n


# Chiffres par bloc externe de _text : 5**3200 compte 7 431 bits (248 limbes < 300, seuil de _pylong.int_divmod).
CHUNK_DIGITS = 3200
# Feuilles du découpage binaire dans _text : sous 100 chiffres, str() évite le coût quadratique (0,056 ms à 100 000).
LEAF_DIGITS = 100
# 10**1000 compte 3 322 bits; sous ce seuil (< 3 322 bits, soit jusqu'à ~1 000 chiffres), str() suffit sans divmod ni 5**k.
SMALL_BITS = 3322
_POWERS_5 = {}

# Mesuré : au-delà (environ 60 000 chiffres), str() avec _pylong (import de 10 ms) bat les tranches, quadratiques.
STR_FROM_BITS = 200_000


def _powers_5():
    """Construit par carrés les couples (5**w, (1 << w) - 1) à la demande : zéro coût au démarrage."""
    if not _POWERS_5:
        w = LEAF_DIGITS
        p5 = 5**w
        _POWERS_5[w] = (p5, (1 << w) - 1)
        while w < CHUNK_DIGITS:
            p5 *= p5
            w <<= 1
            _POWERS_5[w] = (p5, (1 << w) - 1)
    return _POWERS_5


def _text(x):
    """Texte décimal d'un int ou d'un Decimal. Un Decimal, un int de plus de STR_FROM_BITS bits ou de moins de SMALL_BITS
    bits (3 322, soit jusqu'à ~1 000 chiffres) passe par str(); entre les deux, découpage par 5**k << k (30 % moins de
    limbes que 10**k) et arbre binaire par divmod jusqu'aux feuilles de LEAF_DIGITS chiffres, sans charger _pylong (10 ms)."""
    if type(x) is not int:
        return str(x)
    bits = x.bit_length()
    if bits > STR_FROM_BITS or bits < SMALL_BITS:
        return str(x)
    powers = _powers_5()
    _divmod = divmod
    _str = str

    def leaf(v, w):
        if not v:
            return "0" * w
        if w == LEAF_DIGITS:
            return _str(v).zfill(LEAF_DIGITS)
        h = w >> 1
        p5, mask = powers[h]
        hi, rem = _divmod(v >> h, p5)
        return leaf(hi, h) + leaf((rem << h) | (v & mask), h)

    def top(v, w):
        if w == LEAF_DIGITS:
            return _str(v)
        h = w >> 1
        p5, mask = powers[h]
        vh = v >> h
        if vh >= p5:
            hi, rem = _divmod(vh, p5)
            return top(hi, h) + leaf((rem << h) | (v & mask), h)
        return top(v, h)

    p5, mask = powers[CHUNK_DIGITS]
    parts = []
    append = parts.append
    while (vh := x >> CHUNK_DIGITS) >= p5:
        lo_bits = x & mask
        x, rem = _divmod(vh, p5)
        append(leaf((rem << CHUNK_DIGITS) | lo_bits, CHUNK_DIGITS))
    append(top(x, CHUNK_DIGITS))
    return "".join(reversed(parts))


# Mesuré : à cet indice, l'import de decimal (5 ms) coûte autant que l'écriture par tranches, quadratique au-delà.
# Couplage : F(169 999) compte environ 118 000 bits, donc STR_FROM_BITS ne joue qu'avec iterative et all, dès F(288 086)
DECIMAL_FROM = 170_000


def compute(algos, as_list, n):
    """Rend les lignes à écrire et les lignes de durée; avec all, les trois algorithmes doivent concorder.
    Rien n'est écrit ici : une discordance (F3) laisse stdout vide et sans durée."""
    durations = []

    def timed(name, calc):
        """Une ligne « <algo> <durée> ms » par calcul : le chronomètre ne couvre que le calcul,
        et le format ignore la locale."""
        start = time.perf_counter()
        result = calc()
        durations.append(f"{name} {(time.perf_counter() - start) * 1000:.3f} ms\n")
        return result

    # Dès DECIMAL_FROM, fast et matrix seuls calculent en Decimal, sans conversion à l'écriture. Avec iterative (int),
    # == Decimal/int convertit l'int, quadratique (420 ms à 1 000 000), et le temps est déjà celui d'iterative.
    use_decimal = n >= DECIMAL_FROM and "iterative" not in algos
    if as_list or use_decimal:
        # Import pour son effet : hors du chronomètre (5 ms qui ne sont pas du calcul), fib_list et _fib_decimal le
        # trouvent déjà chargé.
        import decimal
    if as_list:
        return timed("iterative", lambda: fib_list(n)), durations
    terms = [timed(a, lambda: _fib_decimal(n, a) if use_decimal else fib(n, a)) for a in algos]
    if any(t != terms[0] for t in terms[1:]):
        raise CliError(f"discordance entre les algorithmes pour l'indice {n}", 3)
    # Libérer les doublons d'un --algo all avant la mise en forme décimale.
    term = terms.pop(0)
    terms.clear()
    return [_text(term)], durations


# Un seul bloc de 10 Mo (--list 10000) coûte des fautes de page et vide les caches : 7 ms de plus que par 50 lignes.
LINES_PER_WRITE = 50
# Au-delà de 1 Mio sur un terme unique, découper évite la copie line + "\n" (2,09 Go à 10B) et l'encodage en un bloc.
WRITE_CHUNK = 1_048_576


def main(args):
    # L'aide l'emporte sur tout le reste, y compris à la place de la valeur de --algo.
    if "--help" in args or "-h" in args:
        sys.stdout.write(USAGE)
        return 0
    try:
        algos, as_list, show_time, n = parse(args)
        lines, durations = compute(algos, as_list, n)
    except CliError as e:
        sys.stderr.write(f"fib: {e}\n")
        return e.code
    write = sys.stdout.write
    if len(lines) == 1:
        line = lines[0]
        if len(line) > WRITE_CHUNK:
            for pos in range(0, len(line), WRITE_CHUNK):
                write(line[pos : pos + WRITE_CHUNK])
            write("\n")
        else:
            write(line + "\n")
    else:
        for i in range(0, len(lines), LINES_PER_WRITE):
            write("\n".join(lines[i : i + LINES_PER_WRITE]) + "\n")
    # Les termes avant les durées, même sur un pipe qui fusionne stdout et stderr.
    sys.stdout.flush()
    if show_time:
        sys.stderr.write("".join(durations))
    return 0


if __name__ == "__main__":
    # F10 : ASCII et \n quel que soit l'environnement (PYTHONIOENCODING, Windows).
    for name in ("stdout", "stderr"):
        stream = getattr(sys, name)
        if stream is None:
            # Un fd 1 ou 2 fermé au lancement met le flux à None : /dev/null le remplace, et le code ne change pas, comme en Go, Rust et TS.
            import os  # ici seulement : 2,5 ms de démarrage sous -S (mesuré), que le chemin normal ne doit pas payer

            stream = open(os.devnull, "w", encoding="ascii", newline="\n")
            setattr(sys, name, stream)
        else:
            stream.reconfigure(encoding="ascii", newline="\n")
    sys.exit(main(sys.argv[1:]))
