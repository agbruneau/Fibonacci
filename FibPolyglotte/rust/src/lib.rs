//! Calcul exact des termes de la suite de Fibonacci.
mod ntt;

use num_bigint::BigUint;
use std::{fmt, io::Write, str::FromStr};

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Algo {
    Iterative,
    Matrix,
    Fast,
}

impl Algo {
    pub const ALL: [Algo; 3] = [Algo::Iterative, Algo::Matrix, Algo::Fast];

    pub fn name(self) -> &'static str {
        match self {
            Algo::Iterative => "iterative",
            Algo::Matrix => "matrix",
            Algo::Fast => "fast",
        }
    }
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct UnknownAlgo;

impl fmt::Display for UnknownAlgo {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str("algorithme inconnu")
    }
}

impl std::error::Error for UnknownAlgo {}

/// Le nom doit être exactement `iterative`, `matrix` ou `fast`, casse comprise.
impl FromStr for Algo {
    type Err = UnknownAlgo;

    fn from_str(s: &str) -> Result<Self, UnknownAlgo> {
        match s {
            "iterative" => Ok(Algo::Iterative),
            "matrix" => Ok(Algo::Matrix),
            "fast" => Ok(Algo::Fast),
            _ => Err(UnknownAlgo),
        }
    }
}

/// Seuil CLI à partir duquel `fast` et `matrix` calculent directement en limbes décimaux 10^18 (NTT 3 premiers)
/// pour éliminer la conversion binaire → décimal et écrire en streaming sans `String` géante
/// (croisement mesuré à ~20 000 : 0,052 ms vs 0,054 ms; à 50 000 : 0,120 ms vs 0,218 ms, gain 1,8×).
pub const DECIMAL_NTT_FROM: u64 = 50_000;

/// Seuil seam 1 (`fib` → `BigUint`) à partir duquel `fast` et `matrix` basculent vers la NTT binaire base 2^32
/// en O(N log N) plutôt que Toom-3 de `num-bigint` (croisement mesuré à 500 000 : 2,27 ms vs 2,29 ms;
/// 4,44 ms vs 5,86 ms à 1M; 9,99 ms vs 17,60 ms à 2M).
pub const BINARY_NTT_FROM: u64 = 500_000;

/// Rend F(n) par l'algorithme algo; l'enum et le u64 excluent un nom inconnu et n < 0 (refus dans FromStr).
pub fn fib(n: u64, algo: Algo) -> BigUint {
    algorithm(algo)(n)
}

/// L'aiguillage seul, séparé de `fib` pour qu'un test compare les adresses (PERF-RS-13) : les trois fonctions rendent
/// les mêmes valeurs, et aucun test de valeur ne trahit une coquille ici.
fn algorithm(algo: Algo) -> fn(u64) -> BigUint {
    match algo {
        Algo::Iterative => iterative,
        Algo::Matrix => matrix,
        Algo::Fast => fast,
    }
}

/// Terme de Fibonacci exact en limbes décimaux base 10^18 (poids faible d'abord, normalisé, jamais vide).
/// Permet d'écrire directement sur `Write` par blocs ASCII sans allouer de `String` (2,09 Go épargnés à N = 10^10).
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct DecimalTerm {
    limbs: Vec<u64>,
}

impl DecimalTerm {
    /// Construit un `DecimalTerm` à partir de limbes base 10^18 (usage interne et tests).
    pub(crate) fn from_limbs(limbs: Vec<u64>) -> Self {
        debug_assert!(!limbs.is_empty());
        Self { limbs }
    }

    /// Nombre exact de chiffres décimaux du terme (sans zéro de tête; 1 pour F(0) = 0).
    pub fn digit_count(&self) -> usize {
        let (&top, rest) = self.limbs.split_last().expect("au moins un limbe");
        let top_len = top.checked_ilog10().map_or(1, |d| d as usize + 1);
        top_len + rest.len() * LIMB_DIGITS
    }

    /// Diffuse les chiffres ASCII du terme directement dans `w` via un tampon de pile de 4 608 octets :
    /// zéro `String`, zéro validation `from_utf8`, zéro allocation sur le tas.
    pub fn write_to<W: Write>(&self, w: &mut W) -> std::io::Result<()> {
        const CHUNK_LIMBS: usize = 256;
        let (&top, rest) = self.limbs.split_last().expect("au moins un limbe");
        let top_len = top.checked_ilog10().map_or(1, |d| d as usize + 1);
        let mut head = [0u8; LIMB_DIGITS];
        put_limb(top, &mut head);
        w.write_all(&head[LIMB_DIGITS - top_len..])?;

        // Tampon de pile de 256 × 18 = 4 608 octets (chaud en L1) pour amortir les appels à `write_all`.
        let mut buf = [0u8; CHUNK_LIMBS * LIMB_DIGITS];
        let mut pos = 0;
        for &limb in rest.iter().rev() {
            let slot: &mut [u8; LIMB_DIGITS] = (&mut buf[pos..pos + LIMB_DIGITS]).try_into().expect("tranche de 18");
            put_limb(limb, slot);
            pos += LIMB_DIGITS;
            if pos == buf.len() {
                w.write_all(&buf)?;
                pos = 0;
            }
        }
        if pos > 0 {
            w.write_all(&buf[..pos])?;
        }
        Ok(())
    }

    /// Convertit en `String` décimale (pratique pour les petits tests).
    pub fn to_decimal_string(&self) -> String {
        decimal(&self.limbs)
    }

    /// Compare la valeur exacte à un `BigUint` sans allouer de `String` pour `self` : court-circuit O(1) sur la
    /// longueur en bits (`log2(10) ∈ [3,321928 ; 3,321929]`), puis comparaison streaming octet par octet via `write_to`.
    pub fn equals_biguint(&self, other: &BigUint) -> bool {
        let bits = other.bits();
        if bits == 0 {
            return self.limbs == [0];
        }
        if self.limbs == [0] {
            return false;
        }
        let d = self.digit_count() as u128;
        let min_bits = ((d - 1) * 3_321_928 / 1_000_000 + 1) as u64;
        let max_bits = (d * 3_321_929).div_ceil(1_000_000) as u64;
        if bits < min_bits || bits > max_bits {
            return false;
        }
        struct ByteMatcher<'a> {
            expected: &'a [u8],
            pos: usize,
            ok: bool,
        }
        impl Write for ByteMatcher<'_> {
            fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
                if self.ok {
                    let end = self.pos.saturating_add(buf.len());
                    if end <= self.expected.len() && &self.expected[self.pos..end] == buf {
                        self.pos = end;
                    } else {
                        self.ok = false;
                    }
                }
                Ok(buf.len())
            }
            fn flush(&mut self) -> std::io::Result<()> {
                Ok(())
            }
        }
        let other_str = other.to_string();
        let mut matcher = ByteMatcher { expected: other_str.as_bytes(), pos: 0, ok: true };
        self.write_to(&mut matcher).is_ok() && matcher.ok && matcher.pos == other_str.len()
    }
}

/// Calcule F(n) directement en limbes base 10^18 pour `fast` et `matrix` (None pour `iterative`).
/// Chaque algorithme conserve sa propre méthode mathématique (F2, ADR-0004).
pub fn fib_decimal(n: u64, algo: Algo) -> Option<DecimalTerm> {
    match algo {
        Algo::Fast => Some(DecimalTerm::from_limbs(ntt::fast_decimal(n))),
        Algo::Matrix => Some(DecimalTerm::from_limbs(ntt::matrix_decimal(n))),
        Algo::Iterative => None,
    }
}

/// Un limbe décimal vaut 10^18 : deux limbes et une retenue tiennent dans un u64 (10^19 y déborderait).
const BASE: u64 = ntt::BASE;
const LIMB_DIGITS: usize = 18;

/// F(0) … F(n) en décimal, par l'algorithme iterative sur des limbes décimaux (poids faible d'abord) :
/// l'addition y est directement en base 10, sans conversion binaire → décimal des n + 1 termes.
pub fn fib_list(n: u64) -> Vec<String> {
    if n == 0 {
        return vec![String::from("0")];
    }
    // Préallocation exacte du vecteur de termes et des deux additionneurs (18 / log10(φ) ≈ 86,13) :
    // élimine les ~28 réallocations par doublement à n = 10 000.
    let term_cap = usize::try_from(n).ok().and_then(|k| k.checked_add(1)).unwrap_or(0);
    let limb_cap = usize::try_from(n / 86 + 2).unwrap_or(2);
    let mut terms = Vec::with_capacity(term_cap);
    terms.push(String::from("0"));
    terms.push(String::from("1"));
    let mut a = Vec::with_capacity(limb_cap);
    let mut b = Vec::with_capacity(limb_cap);
    a.push(0);
    b.push(1);
    // Boucle 1..n : calcule F(2) … F(n) sans calculer le terme superflu F(n+1) au dernier pas.
    for _ in 1..n {
        add(&mut a, &b); // a ← F(k−1) + F(k) = F(k+1), sur place : aucune allocation par pas
        terms.push(decimal(&a));
        std::mem::swap(&mut a, &mut b);
    }
    terms
}

/// a += b en base 10^18, avec a.len() <= b.len() (F(k) n'a pas plus de limbes que F(k+1)).
fn add(a: &mut Vec<u64>, b: &[u64]) {
    a.resize(b.len(), 0);
    let mut carry = 0;
    for (x, &y) in a.iter_mut().zip(b) {
        let sum = *x + y + carry;
        carry = u64::from(sum >= BASE); // sans branche : la retenue est imprévisible
        *x = sum - carry * BASE;
    }
    if carry != 0 {
        a.push(carry);
    }
}

/// Les 10 000 groupes de 4 chiffres "0000" … "9999" : une lecture par groupe plutôt qu'une division par 10 par chiffre.
static QUADS: [[u8; 4]; 10_000] = {
    let mut t = [[0; 4]; 10_000];
    let mut i = 0;
    while i < 10_000 {
        t[i] =
            [b'0' + (i / 1000) as u8, b'0' + (i / 100 % 10) as u8, b'0' + (i / 10 % 10) as u8, b'0' + (i % 10) as u8];
        i += 1;
    }
    t
};

/// Écrit x (< 10^18) sur 18 chiffres, zéros de tête compris : découpe en 2 + 8 + 8 chiffres pour faire les quatre
/// divisions par 10 000 en u32 (parallélisme d'instructions sans boucle).
#[inline]
fn put_limb(x: u64, out: &mut [u8; LIMB_DIGITS]) {
    let hi = x / 100_000_000;
    let lo = (x - hi * 100_000_000) as u32;
    let top = (hi / 100_000_000) as usize;
    let mid = (hi - (top as u64) * 100_000_000) as u32;
    out[..2].copy_from_slice(&QUADS[top][2..]);
    out[2..6].copy_from_slice(&QUADS[(mid / 10_000) as usize]);
    out[6..10].copy_from_slice(&QUADS[(mid % 10_000) as usize]);
    out[10..14].copy_from_slice(&QUADS[(lo / 10_000) as usize]);
    out[14..18].copy_from_slice(&QUADS[(lo % 10_000) as usize]);
}

/// Les limbes (poids faible d'abord, jamais vide) en décimal : le limbe de tête sans zéros de tête, les autres sur 18.
fn decimal(limbs: &[u64]) -> String {
    let (&top, rest) = limbs.split_last().expect("au moins un limbe");
    let top_len = top.checked_ilog10().map_or(1, |d| d as usize + 1); // F(0) s'écrit « 0 »
    // Écriture en place dans un tampon de taille exacte : ni réallocation ni copie par limbe.
    let mut out = vec![0; top_len + rest.len() * LIMB_DIGITS];
    let (head, tail) = out.split_at_mut(top_len);
    let mut buf = [0; LIMB_DIGITS];
    put_limb(top, &mut buf);
    head.copy_from_slice(&buf[LIMB_DIGITS - top_len..]);
    let (chunks, _) = tail.as_chunks_mut::<LIMB_DIGITS>(); // tail compte rest.len() × 18 octets : aucun reste
    for (chunk, &limb) in chunks.iter_mut().zip(rest.iter().rev()) {
        put_limb(limb, chunk);
    }
    String::from_utf8(out).expect("chiffres ASCII")
}

/// a += b en base 2^64 sur place, avec a.len() <= b.len().
/// Utilise `_addcarry_u64` (sûr depuis Rust 1.93) sur x86_64 pour émettre une chaîne `adc` (mesuré 37 % plus rapide
/// que `carrying_add`), avec repli portable `carrying_add` sur les autres architectures.
#[inline]
fn add_u64(a: &mut Vec<u64>, b: &[u64]) {
    let len = b.len();
    debug_assert!(len <= a.len() + 1);
    if a.len() < len {
        a.push(0);
    }
    let dst = &mut a[..len];
    #[cfg(target_arch = "x86_64")]
    {
        let mut carry = 0u8;
        for i in 0..len {
            carry = core::arch::x86_64::_addcarry_u64(carry, dst[i], b[i], &mut dst[i]);
        }
        if carry != 0 {
            a.push(1);
        }
    }
    #[cfg(not(target_arch = "x86_64"))]
    {
        let mut carry = false;
        for (x, &y) in dst.iter_mut().zip(b) {
            (*x, carry) = x.carrying_add(y, carry);
        }
        if carry {
            a.push(1);
        }
    }
}

/// Applique la définition indice par indice, avec deux termes consécutifs préalloués en limbes u64.
/// Élimine les réallocations par doublement de `BigUint` (4 allocations fixes au lieu de 16 à n = 20 000).
fn iterative(n: u64) -> BigUint {
    if n == 0 {
        return BigUint::ZERO;
    }
    if n <= 93 {
        // F(1) … F(93) tiennent dans un seul u64 (boucle 1..n pour ne pas calculer F(94) qui déborde u64).
        let (mut a, mut b) = (0u64, 1u64);
        for _ in 1..n {
            let next = a + b;
            a = b;
            b = next;
        }
        return BigUint::from(b);
    }
    // 64 / log2(φ) ≈ 92,19 : capacité exacte de limbes u64 pour F(n) sans aucune réallocation dans la boucle.
    let cap = usize::try_from(n / 92 + 2).unwrap_or(2);
    let mut a = Vec::with_capacity(cap);
    let mut b = Vec::with_capacity(cap);
    a.push(0u64);
    b.push(1u64);
    // Déroulement par paires (`a += b` puis `b += a`) : supprime l'échange `mem::swap` à chaque pas.
    let mut k = 1;
    while k + 1 < n {
        add_u64(&mut a, &b);
        add_u64(&mut b, &a);
        k += 2;
    }
    let result = if k < n {
        add_u64(&mut a, &b);
        &a
    } else {
        &b
    };
    // Conversion en O(N) vers `BigUint::new` (sans copie sur 32 bits, équivalent à `from_slice` sur 64 bits).
    let mut digits = Vec::with_capacity(result.len() * 2);
    for &w in result {
        digits.push(w as u32);
        digits.push((w >> 32) as u32);
    }
    BigUint::new(digits)
}

/// Q^k = [[F(k+1), F(k)], [F(k), F(k−1)]] est symétrique : trois coefficients (p, q, r) suffisent.
struct QPower {
    p: BigUint,
    q: BigUint,
    r: BigUint,
}

/// Q^n, Q = [[1,1],[1,0]], par carrés successifs du poids fort au poids faible de n.
/// Un bit à 1 multiplie par Q, ce qui ne coûte que des additions : Q^k·Q = [[p+q, p], [q+r, q]], et q+r = p.
fn matrix(n: u64) -> BigUint {
    if n >= BINARY_NTT_FROM {
        return ntt::matrix_binary(n);
    }
    let bits = u64::BITS - n.leading_zeros();
    if bits < 2 {
        return BigUint::from(n); // F(0) = 0 et F(1) = 1
    }
    // Départ à Q^1 = [[1,1],[1,0]] : consomme le bit de poids fort sans élever Q^0 au carré pour rien.
    let mut m = QPower { p: BigUint::ONE, q: BigUint::ONE, r: BigUint::ZERO };
    for i in (1..bits - 1).rev() {
        // (Q^k)² : trois carrés, puis combinaisons en réutilisant les 3 tampons `p2`, `q2`, `r2` sur place.
        let (p2, q2, r2) = (&m.p * &m.p, &m.q * &m.q, &m.r * &m.r);
        if (n >> i) & 1 == 1 {
            // (Q^k)²·Q : p' = p² + q², q' = p² − r², puis (p' + q', p', q') en réutilisant `r2`.
            let p_prime = q2 + &p2;
            let q_prime = p2 - &r2;
            let mut new_p = r2;
            new_p.clone_from(&p_prime);
            new_p += &q_prime;
            m = QPower { p: new_p, q: p_prime, r: q_prime };
        } else {
            let p_prime = p2 + &q2;
            let r_prime = q2 + &r2;
            let mut q_prime = r2;
            q_prime.clone_from(&p_prime);
            q_prime -= &r_prime;
            m = QPower { p: p_prime, q: q_prime, r: r_prime };
        }
    }
    // Dernier bit : seul F(n) compte, en un seul produit dans les deux parités :
    // pair : q·(p + r) sur place dans `p`; impair : par det(Q^k) = p·r − q² = (−1)^k, F(2k+1) = p·(p + r) − (−1)^k.
    if n & 1 == 0 {
        m.p += &m.r;
        m.q * m.p
    } else {
        drop(m.q);
        m.r += &m.p;
        let mut odd = m.p * m.r;
        if (n >> 1) & 1 == 1 {
            odd += 1u8;
        } else {
            odd -= 1u8;
        }
        odd
    }
}

/// x ← x + 2(−1)^k, pour k de parité donnée : +2 si k est pair, −2 s'il est impair.
fn add_alternating_two(x: &mut BigUint, k_odd: bool) {
    if k_odd {
        *x -= 2u8;
    } else {
        *x += 2u8;
    }
}

/// Doublement rapide : (F(k), F(k−1)) devient (F(2k), F(2k−1)) ou (F(2k+1), F(2k)) à chaque bit de n, du poids fort
/// au poids faible, avec deux carrés par bit (formules de GMP); la dernière étape ne calcule que F(n).
fn fast(n: u64) -> BigUint {
    if n >= BINARY_NTT_FROM {
        return ntt::fast_binary(n);
    }
    let bits = u64::BITS - n.leading_zeros();
    if bits < 2 {
        return BigUint::from(n); // F(0) = 0 et F(1) = 1
    }
    let (mut a, mut b) = (BigUint::ONE, BigUint::ZERO); // k = 1 : le bit de poids fort est consommé
    for i in (1..bits - 1).rev() {
        let (mut a2, mut b2) = (&a * &a, &b * &b);
        // Combinaisons linéaires entièrement sur place dans `a2` et `b2` : aucune allocation hors les deux carrés.
        b2 += &a2; // F(2k−1) = F(k)² + F(k−1)²
        a2 *= 5u32;
        a2 -= &b2; // 4F(k)² − F(k−1)²
        add_alternating_two(&mut a2, (n >> (i + 1)) & 1 == 1); // F(2k+1)
        a2 -= &b2; // F(2k) = F(2k+1) − F(2k−1)
        if (n >> i) & 1 == 1 {
            b2 += &a2; // F(2k+1) = F(2k−1) + F(2k)
            (a, b) = (b2, a2);
        } else {
            (a, b) = (a2, b2);
        }
    }
    // Dernier bit, avec une seule multiplication au lieu de deux carrés : F(2k) = F(k)·(F(k) + 2F(k−1)),
    // F(2k+1) = (2F(k) − F(k−1))·(2F(k) + F(k−1)) + 2(−1)^k.
    if n & 1 == 0 {
        b <<= 1u32;
        b += &a;
        return a * b;
    }
    a <<= 1u32;
    let diff = &a - &b;
    a += &b;
    let mut odd = diff * a;
    add_alternating_two(&mut odd, (n >> 1) & 1 == 1);
    odd
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sum(a: &[u64], b: &[u64]) -> Vec<u64> {
        let mut a = a.to_vec();
        add(&mut a, b);
        a
    }

    // PERF-RS-4, hors catalogue : garde de l'optimisation « additionneur décimal en limbes ».
    #[test]
    fn perf_rs_4_une_somme_de_limbes_egale_a_10_puissance_18_propage_sa_retenue() {
        assert_eq!(sum(&[BASE / 2, 3], &[BASE / 2, 4]), [0, 8]);
    }

    // PERF-RS-5, hors catalogue : garde de l'optimisation « additionneur décimal en limbes ».
    #[test]
    fn perf_rs_5_la_retenue_franchit_les_limbes_pleins() {
        assert_eq!(sum(&[1, 0, 7], &[BASE - 1, BASE - 1, 0]), [0, 0, 8]);
    }

    // PERF-RS-6, hors catalogue : garde de l'optimisation « additionneur décimal en limbes ».
    #[test]
    fn perf_rs_6_une_retenue_hors_du_dernier_limbe_en_cree_un_nouveau() {
        assert_eq!(sum(&[BASE - 1, BASE - 1], &[1, 0]), [0, 0, 1]);
    }

    // PERF-RS-7, hors catalogue : garde de l'optimisation « additionneur décimal en limbes ».
    #[test]
    fn perf_rs_7_une_somme_de_limbes_au_dessus_de_10_puissance_18_garde_son_reste() {
        assert_eq!(sum(&[BASE - 1], &[BASE - 1]), [BASE - 2, 1]);
    }

    // PERF-RS-13 (F2 et F6), hors catalogue : chaque algorithme est aiguillé vers sa propre fonction. Les trois rendent
    // les mêmes valeurs, et PERF-RS-12 espionne le nom demandé, non la fonction qui calcule derrière : seule l'adresse
    // de la fonction distingue une coquille d'aiguillage. La garde ne compare donc ni valeur calculée ni durée, et
    // vérifie d'abord que les trois adresses diffèrent, sans quoi l'égalité passerait à vide. Rouge sous les six
    // échanges d'une branche de `algorithm` : chacun des trois noms vers l'une des deux autres fonctions, dont
    // `Algo::Matrix => fast`. `fib` qui contourne `algorithm` (`iterative(n)` en dur) ne rougit aucun test, mais clippy
    // `-D warnings` le refuse (`algo` inutilisé ; `algorithm`, `matrix` et `fast` morts) ; `matrix(n)` ou `fast(n)` en
    // dur rougissent en plus PERF-RS-9, qui compte les allocations d'`iterative`.
    #[test]
    fn perf_rs_13_chaque_algorithme_est_aiguille_vers_sa_propre_fonction() {
        type Term = fn(u64) -> BigUint;
        let routes: [(Algo, Term); 3] = [(Algo::Iterative, iterative), (Algo::Matrix, matrix), (Algo::Fast, fast)];
        for (i, (a, own_a)) in routes.iter().enumerate() {
            for (b, own_b) in &routes[i + 1..] {
                assert!(!std::ptr::fn_addr_eq(*own_a, *own_b), "{} et {} ont la même adresse", a.name(), b.name());
            }
        }
        for (algo, own) in routes {
            assert!(
                std::ptr::fn_addr_eq(algorithm(algo), own),
                "{} n'est pas aiguillé vers sa propre fonction",
                algo.name()
            );
        }
    }

    // PERF-RS-17, hors catalogue : `fast_decimal`, `matrix_decimal`, `fast_binary` et `matrix_binary` concordent avec
    // `iterative` aux puissances de 2 et leurs voisins (pairs et impairs) et sur le chemin NTT au-delà des seuils.
    #[test]
    fn perf_rs_17_chemins_ntt_decimal_et_binaire_concordent_autour_des_puissances_de_2_et_des_seuils() {
        for n in [0u64, 1, 2, 3, 4, 5, 6, 7, 92, 93, 94, 255, 256, 257, 1023, 1024, 1025, 4095, 4096, 4097] {
            let want = iterative(n);
            let want_s = want.to_string();
            assert_eq!(ntt::fast_binary(n), want, "fast_binary({n})");
            assert_eq!(ntt::matrix_binary(n), want, "matrix_binary({n})");
            let fd = fib_decimal(n, Algo::Fast).expect("fast decimal");
            let md = fib_decimal(n, Algo::Matrix).expect("matrix decimal");
            assert_eq!(fd, md, "fast_decimal vs matrix_decimal à n = {n}");
            assert_eq!(fd.to_decimal_string(), want_s, "fast_decimal({n})");
            assert_eq!(fd.digit_count(), want_s.len(), "digit_count({n})");
            assert!(fd.equals_biguint(&want), "equals_biguint({n})");
            assert!(!fd.equals_biguint(&(&want + 1u8)), "equals_biguint(+1) à n = {n}");
            if n > 0 {
                assert!(!fd.equals_biguint(&(&want - 1u8)), "equals_biguint(-1) à n = {n}");
            }
        }
        // Cas limites d'ordres de grandeur (puissances de 10 et zéro) pour `equals_biguint`.
        for val in [0u64, 1, 9, 10, 99, 100, 999, 1000, BASE - 1] {
            let dec = DecimalTerm::from_limbs(vec![val]);
            let big = BigUint::from(val);
            assert!(dec.equals_biguint(&big), "equals_biguint({val})");
            assert!(!dec.equals_biguint(&(&big + 1u8)));
            assert!(!dec.equals_biguint(&(&big * 10u8 + 1u8)));
        }
        assert!(fib_decimal(10, Algo::Iterative).is_none());
        // Au-dessus des seuils NTT : vérifie la concordance entre binaire NTT et décimal NTT sur indices pair et impair.
        for n in [BINARY_NTT_FROM - 1, BINARY_NTT_FROM] {
            let fast_bin = ntt::fast_binary(n);
            let matrix_bin = ntt::matrix_binary(n);
            assert!(fast_bin == matrix_bin, "fast_binary vs matrix_binary à n = {n}");
            let fast_dec = fib_decimal(n, Algo::Fast).expect("fast decimal");
            let matrix_dec = fib_decimal(n, Algo::Matrix).expect("matrix decimal");
            assert!(fast_dec == matrix_dec, "fast_decimal vs matrix_decimal à n = {n}");
            assert!(fast_dec.equals_biguint(&fast_bin), "decimal vs binary NTT à n = {n}");
        }
    }
}
