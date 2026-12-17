//! Calcul exact en binaire pur des termes et plages de la suite de Fibonacci.
pub mod exp;
pub mod fibc;
mod ntt;

pub use exp::{format_exp_into, format_exp_limbs};
pub use fibc::{
    BinaryTerm, FIBC_HEADER_LEN, FIBC_MAGIC, FIBC_MAX_BITLEN, FIBC_VERSION, bit_len_limbs, decode_fibc_stream,
    read_fibc_frame, write_fibc_limbs,
};

use num_bigint::BigUint;
use std::{fmt, str::FromStr};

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

/// Seuil à partir duquel `fast` et `matrix` basculent vers la NTT binaire base 2^32 en O(N log N)
/// plutôt que Toom-3 de `num-bigint`.
pub const BINARY_NTT_FROM: u64 = 500_000;

/// Rend F(n) sous forme binaire normalisée (`BinaryTerm`) par l'algorithme `algo`.
pub fn fib_term(n: u64, algo: Algo) -> BinaryTerm {
    term_algorithm(algo)(n)
}

/// Rend F(n) sous forme `BigUint` par l'algorithme `algo` (utile pour les tests algébriques).
pub fn fib(n: u64, algo: Algo) -> BigUint {
    algorithm(algo)(n)
}

/// Aiguillage séparé pour `fib_term` afin que PERF-RS-13 compare directement les adresses de fonctions.
fn term_algorithm(algo: Algo) -> fn(u64) -> BinaryTerm {
    match algo {
        Algo::Iterative => iterative_term,
        Algo::Matrix => matrix_term,
        Algo::Fast => fast_term,
    }
}

/// Aiguillage séparé pour `fib` (`BigUint`).
fn algorithm(algo: Algo) -> fn(u64) -> BigUint {
    match algo {
        Algo::Iterative => iterative,
        Algo::Matrix => matrix,
        Algo::Fast => fast,
    }
}

/// a += b en base 2^64 sur place, avec `a.len() <= b.len()` et `b.len() <= a.len() + 1`.
/// Utilise `_addcarry_u64` (sûr depuis Rust 1.93) sur x86_64 pour émettre une chaîne `adc`,
/// avec repli portable `carrying_add` sur les autres architectures.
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

/// Applique la définition indice par indice directement en limbes `u64` (2 allocations fixes, zéro `BigUint`).
fn iterative_term(n: u64) -> BinaryTerm {
    if n == 0 {
        return BinaryTerm::zero();
    }
    if n <= 93 {
        let (mut a, mut b) = (0u64, 1u64);
        for _ in 1..n {
            let next = a + b;
            a = b;
            b = next;
        }
        return BinaryTerm::from_u64(b);
    }
    // 64 / log2(φ) ≈ 92,19 : capacité exacte de limbes u64 pour F(n) sans aucune réallocation dans la boucle.
    let cap = usize::try_from(n / 92 + 2).unwrap_or(2);
    let mut a = Vec::with_capacity(cap);
    let mut b = Vec::with_capacity(cap);
    a.push(0u64);
    b.push(1u64);
    let mut k = 1;
    while k + 1 < n {
        add_u64(&mut a, &b);
        add_u64(&mut b, &a);
        k += 2;
    }
    if k < n {
        add_u64(&mut a, &b);
        BinaryTerm::from_limbs(a)
    } else {
        BinaryTerm::from_limbs(b)
    }
}

fn iterative(n: u64) -> BigUint {
    iterative_term(n).to_biguint()
}

/// Q^k = [[F(k+1), F(k)], [F(k), F(k−1)]] est symétrique : trois coefficients (p, q, r) suffisent.
struct QPower {
    p: BigUint,
    q: BigUint,
    r: BigUint,
}

fn matrix_biguint(n: u64) -> BigUint {
    let bits = u64::BITS - n.leading_zeros();
    if bits < 2 {
        return BigUint::from(n);
    }
    let mut m = QPower { p: BigUint::ONE, q: BigUint::ONE, r: BigUint::ZERO };
    for i in (1..bits - 1).rev() {
        let (p2, q2, r2) = (&m.p * &m.p, &m.q * &m.q, &m.r * &m.r);
        if (n >> i) & 1 == 1 {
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

fn matrix(n: u64) -> BigUint {
    if n >= BINARY_NTT_FROM {
        return BigUint::new(ntt::matrix_binary_limbs(n));
    }
    matrix_biguint(n)
}

fn matrix_term(n: u64) -> BinaryTerm {
    if n >= BINARY_NTT_FROM {
        return BinaryTerm::from_u32_limbs(ntt::matrix_binary_limbs(n));
    }
    BinaryTerm::from_biguint(&matrix_biguint(n))
}

/// x ← x + 2(−1)^k, pour k de parité donnée : +2 si k est pair, −2 s'il est impair.
fn add_alternating_two(x: &mut BigUint, k_odd: bool) {
    if k_odd {
        *x -= 2u8;
    } else {
        *x += 2u8;
    }
}

fn fast_biguint(n: u64) -> BigUint {
    let bits = u64::BITS - n.leading_zeros();
    if bits < 2 {
        return BigUint::from(n);
    }
    let (mut a, mut b) = (BigUint::ONE, BigUint::ZERO);
    for i in (1..bits - 1).rev() {
        let (mut a2, mut b2) = (&a * &a, &b * &b);
        b2 += &a2;
        a2 *= 5u32;
        a2 -= &b2;
        add_alternating_two(&mut a2, (n >> (i + 1)) & 1 == 1);
        a2 -= &b2;
        if (n >> i) & 1 == 1 {
            b2 += &a2;
            (a, b) = (b2, a2);
        } else {
            (a, b) = (a2, b2);
        }
    }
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

fn fast(n: u64) -> BigUint {
    if n >= BINARY_NTT_FROM {
        return BigUint::new(ntt::fast_binary_limbs(n));
    }
    fast_biguint(n)
}

fn fast_term(n: u64) -> BinaryTerm {
    if n >= BINARY_NTT_FROM {
        return BinaryTerm::from_u32_limbs(ntt::fast_binary_limbs(n));
    }
    BinaryTerm::from_biguint(&fast_biguint(n))
}

/// Doublement rapide rendant la paire `(F(n), F(n+1))` en `O(log n)` (point de départ des plages `A..B` avec `A > 0`).
pub fn fib_pair(n: u64) -> (BinaryTerm, BinaryTerm) {
    if n == 0 {
        return (BinaryTerm::zero(), BinaryTerm::from_u64(1));
    }
    if n == 1 {
        return (BinaryTerm::from_u64(1), BinaryTerm::from_u64(1));
    }
    if n >= BINARY_NTT_FROM {
        let (a, b) = ntt::fast_pair_binary_limbs(n);
        return (BinaryTerm::from_u32_limbs(a), BinaryTerm::from_u32_limbs(b));
    }
    let bits = u64::BITS - n.leading_zeros();
    let (mut a, mut b) = (BigUint::ONE, BigUint::ZERO);
    for i in (0..bits - 1).rev() {
        let (mut a2, mut b2) = (&a * &a, &b * &b);
        b2 += &a2;
        a2 *= 5u32;
        a2 -= &b2;
        add_alternating_two(&mut a2, (n >> (i + 1)) & 1 == 1);
        a2 -= &b2;
        if (n >> i) & 1 == 1 {
            b2 += &a2;
            (a, b) = (b2, a2);
        } else {
            (a, b) = (a2, b2);
        }
    }
    // (a, b) = (F(n), F(n-1)) → b += a donne F(n+1).
    b += &a;
    (BinaryTerm::from_biguint(&a), BinaryTerm::from_biguint(&b))
}

/// Parcourt `F(start) … F(end)` en streaming binaire pur (`O(N)` RAM, additions sur place dans deux tampons roulants
/// `Vec<u64>` préalloués une seule fois : 2 allocations fixes sur `0..=end`).
/// Si `start > 0`, démarre par `fib_pair(start)` en `O(log start)`.
pub fn stream_fib_range<E>(
    start: u64,
    end: u64,
    mut on_term: impl FnMut(u64, &[u64]) -> Result<(), E>,
) -> Result<(), E> {
    if start > end {
        return Ok(());
    }
    if start == 0 {
        on_term(0, &[])?;
        if end == 0 {
            return Ok(());
        }
        let cap = usize::try_from(end / 92 + 2).unwrap_or(2);
        let mut a = Vec::with_capacity(cap);
        let mut b = Vec::with_capacity(cap);
        b.push(1u64);
        on_term(1, &b)?;
        let mut k = 1u64;
        while k + 1 < end {
            add_u64(&mut a, &b);
            on_term(k + 1, &a)?;
            add_u64(&mut b, &a);
            on_term(k + 2, &b)?;
            k += 2;
        }
        if k < end {
            add_u64(&mut a, &b);
            on_term(end, &a)?;
        }
        return Ok(());
    }

    let (t0, t1) = fib_pair(start);
    on_term(start, t0.limbs())?;
    if start == end {
        return Ok(());
    }
    on_term(start + 1, t1.limbs())?;
    if start + 1 == end {
        return Ok(());
    }

    let cap = usize::try_from(end / 92 + 2).unwrap_or(2);
    let mut a = t0.into_limbs();
    let mut b = t1.into_limbs();
    if cap > a.len() {
        a.reserve(cap - a.len());
    }
    if cap > b.len() {
        b.reserve(cap - b.len());
    }

    let mut k = start + 1;
    while k + 1 < end {
        add_u64(&mut a, &b);
        on_term(k + 1, &a)?;
        add_u64(&mut b, &a);
        on_term(k + 2, &b)?;
        k += 2;
    }
    if k < end {
        add_u64(&mut a, &b);
        on_term(end, &a)?;
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sum_u64(a: &[u64], b: &[u64]) -> Vec<u64> {
        let mut a = a.to_vec();
        add_u64(&mut a, b);
        a
    }

    // PERF-RS-4, hors catalogue : garde de l'additionneur binaire `add_u64` (propagation exacte à 2^64).
    #[test]
    fn perf_rs_4_une_somme_de_limbes_egale_a_2_puissance_64_propage_sa_retenue() {
        let half = 1u64 << 63;
        assert_eq!(sum_u64(&[half, 3], &[half, 4]), [0, 8]);
    }

    // PERF-RS-5, hors catalogue : la retenue binaire franchit plusieurs limbes pleins (u64::MAX).
    #[test]
    fn perf_rs_5_la_retenue_binaire_franchit_les_limbes_pleins() {
        assert_eq!(sum_u64(&[1, 0, 7], &[u64::MAX, u64::MAX, 0]), [0, 0, 8]);
    }

    // PERF-RS-6, hors catalogue : une retenue hors du dernier limbe u64 en crée un nouveau.
    #[test]
    fn perf_rs_6_une_retenue_hors_du_dernier_limbe_en_cree_un_nouveau() {
        assert_eq!(sum_u64(&[u64::MAX, u64::MAX], &[1, 0]), [0, 0, 1]);
    }

    // PERF-RS-7, hors catalogue : une somme au-delà de 2^64 conserve son reste exact.
    #[test]
    fn perf_rs_7_une_somme_au_dessus_de_2_puissance_64_garde_son_reste() {
        assert_eq!(sum_u64(&[u64::MAX], &[u64::MAX]), [u64::MAX - 1, 1]);
    }

    // PERF-RS-13 (F2 et F6), hors catalogue : chaque algorithme est aiguillé vers sa propre fonction distincte,
    // pour `fib` et pour `fib_term`.
    #[test]
    fn perf_rs_13_chaque_algorithme_est_aiguille_vers_sa_propre_fonction() {
        type BigFn = fn(u64) -> BigUint;
        let big_routes: [(Algo, BigFn); 3] = [(Algo::Iterative, iterative), (Algo::Matrix, matrix), (Algo::Fast, fast)];
        for (i, (a, own_a)) in big_routes.iter().enumerate() {
            for (b, own_b) in &big_routes[i + 1..] {
                assert!(!std::ptr::fn_addr_eq(*own_a, *own_b), "{} et {} ont la même adresse", a.name(), b.name());
            }
        }
        for (algo, own) in big_routes {
            assert!(
                std::ptr::fn_addr_eq(algorithm(algo), own),
                "{} n'est pas aiguillé vers sa propre fonction (fib)",
                algo.name()
            );
        }

        type TermFn = fn(u64) -> BinaryTerm;
        let term_routes: [(Algo, TermFn); 3] =
            [(Algo::Iterative, iterative_term), (Algo::Matrix, matrix_term), (Algo::Fast, fast_term)];
        for (i, (a, own_a)) in term_routes.iter().enumerate() {
            for (b, own_b) in &term_routes[i + 1..] {
                assert!(!std::ptr::fn_addr_eq(*own_a, *own_b), "{} et {} ont la même adresse", a.name(), b.name());
            }
        }
        for (algo, own) in term_routes {
            assert!(
                std::ptr::fn_addr_eq(term_algorithm(algo), own),
                "{} n'est pas aiguillé vers sa propre fonction (fib_term)",
                algo.name()
            );
        }
    }

    // PERF-RS-17, hors catalogue : `fast_binary_limbs`, `matrix_binary_limbs` et `fast_pair_binary_limbs` concordent
    // avec `iterative_term` autour des puissances de 2 et au-delà du seuil NTT binaire (`BINARY_NTT_FROM`).
    #[test]
    fn perf_rs_17_chemins_ntt_binaires_et_fib_pair_concordent_autour_des_puissances_de_2_et_des_seuils() {
        for n in [0u64, 1, 2, 3, 4, 5, 6, 7, 92, 93, 94, 255, 256, 257, 1023, 1024, 1025, 4095, 4096, 4097] {
            let want = iterative_term(n);
            let want_next = iterative_term(n + 1);
            assert_eq!(BinaryTerm::from_u32_limbs(ntt::fast_binary_limbs(n)), want, "fast_binary_limbs({n})");
            assert_eq!(BinaryTerm::from_u32_limbs(ntt::matrix_binary_limbs(n)), want, "matrix_binary_limbs({n})");
            let (p0, p1) = ntt::fast_pair_binary_limbs(n);
            assert_eq!(BinaryTerm::from_u32_limbs(p0), want, "fast_pair_binary_limbs({n}).0");
            assert_eq!(BinaryTerm::from_u32_limbs(p1), want_next, "fast_pair_binary_limbs({n}).1");
            assert_eq!(fib_pair(n), (want, want_next), "fib_pair({n})");
        }
        // Au-dessus du seuil NTT binaire : concordance `fast` vs `matrix` vs `fib_pair` sur indices pair et impair.
        for n in [BINARY_NTT_FROM - 1, BINARY_NTT_FROM] {
            let f = fib_term(n, Algo::Fast);
            let m = fib_term(n, Algo::Matrix);
            assert!(f == m, "fast vs matrix à n = {n}");
            let (p0, p1) = fib_pair(n);
            assert!(p0 == f, "fib_pair({n}).0 != fast");
            assert!(p1 == fib_term(n + 1, Algo::Fast), "fib_pair({n}).1 != fast(n+1)");
        }
    }
}
