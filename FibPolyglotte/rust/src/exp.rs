//! Formatage en notation scientifique (`--exp`) en `O(1)` directement depuis les limbes binaires `u64`.
//!
//! Propriétés :
//! - **Zéro `f64`**, **zéro conversion base 10 complète** de l'entier.
//! - Arrondi **half-to-even** exact sur toute précision `1 <= P <= 34`, avec report `9.999… → 1.000…e+(e+1)`.
//! - Chemin exact `u128` pour `bit_len <= 128` (table `POW10[0..=38]`, zéro allocation).
//! - Chemin rapide `O(1)` en entiers fixes sur la pile (`U256`, `M = 224` bits, table `5^(2^j)` précalculée une fois)
//!   pour `bit_len > 128`, résolvant tous les nombres de Fibonacci au premier essai avec zéro allocation par terme.
//! - Repli adaptatif (`BigUint`, `W` et `F` doublant) avec terminaison par division exacte si `W >= bit_len`
//!   (cas synthétiques exacts comme `10^50` ou demi-entiers décimaux exacts).
use crate::fibc::trim_limbs;
use num_bigint::BigUint;
use std::sync::OnceLock;

/// Puissances exactes `10^0 .. 10^38` en `u128` (`10^38 < 2^127 < u128::MAX`).
const POW10: [u128; 39] = {
    let mut t = [1u128; 39];
    let mut i = 1;
    while i < 39 {
        t[i] = t[i - 1] * 10;
        i += 1;
    }
    t
};

/// Borne inférieure entière exacte de `log10(2) * 10^18` :
/// `log10(2) = 0.3010299956639811952137... > 301_029_995_663_981_195 / 10^18`.
const LOG10_2_LO: u128 = 301_029_995_663_981_195;
const LOG10_SCALE: u128 = 1_000_000_000_000_000_000;

/// Précision interne de la table `5^(2^j)` sur le chemin rapide : 224 bits (tient dans `[u64; 4]`).
/// Sur 32 carrés (`k < 2^32`), l'erreur relative de `5^k` reste `< 2^(-198)`, laissant > 60 bits de marge même à `P = 34`.
const FAST_M: u32 = 224;
const FAST_W: u64 = 192;
const FAST_F: u32 = 16;
const FAST_TABLE_BITS: usize = 36;

/// Formate un entier représenté par `limbs` (`u64` LE) en notation scientifique exacte à `precision` chiffres (`1..=34`).
pub fn format_exp_limbs(limbs: &[u64], precision: u8) -> String {
    let mut out = String::with_capacity(precision as usize + 16);
    format_exp_into(limbs, precision, &mut out);
    out
}

/// Formate en ajoutant directement dans `out` (zéro allocation par terme si `out` est réutilisé).
pub fn format_exp_into(limbs: &[u64], precision: u8, out: &mut String) {
    assert!((1..=34).contains(&precision), "précision hors plage 1..=34 : {precision}");
    let trimmed = trim_limbs(limbs);
    if trimmed.is_empty() {
        out.push('0');
        return;
    }

    let p = precision as usize;
    let bitlen = ((trimmed.len() as u64 - 1) * 64) + u64::from(u64::BITS - trimmed.last().unwrap().leading_zeros());
    let (mantissa, exp) = if bitlen <= 128 {
        let lo = trimmed[0] as u128;
        let hi = if trimmed.len() == 2 { (trimmed[1] as u128) << 64 } else { 0 };
        exp_u128(lo | hi, p)
    } else {
        exp_large(trimmed, bitlen, p)
    };
    write_sci(mantissa, exp, p, out);
}

/// Chemin exact `u128` (`1 <= x <= u128::MAX`).
fn exp_u128(x: u128, p: usize) -> (u128, u64) {
    let mut e = x.ilog10() as usize;
    if e < p - 1 {
        return (x * POW10[p - 1 - e], e as u64);
    }
    let shift = e - (p - 1);
    let d = POW10[shift];
    let mut q = x / d;
    let r = x % d;
    if shift > 0 {
        let half = d >> 1;
        if r > half || (r == half && (q & 1) == 1) {
            q += 1;
        }
    }
    if q == POW10[p] {
        q = POW10[p - 1];
        e += 1;
    }
    (q, e as u64)
}

/// Écrit `mantissa` (exactement `p` chiffres décimaux : `10^(p-1) <= mantissa < 10^p`) et `exp` dans `out`.
fn write_sci(mut mantissa: u128, mut exp: u64, p: usize, out: &mut String) {
    debug_assert!(mantissa >= POW10[p - 1] && mantissa < POW10[p]);
    let mut digits = [0u8; 34];
    for i in (0..p).rev() {
        digits[i] = b'0' + (mantissa % 10) as u8;
        mantissa /= 10;
    }
    out.push(digits[0] as char);
    if p > 1 {
        out.push('.');
        // Invariant : tous les octets de `digits[1..p]` sont compris entre `b'0'` et `b'9'`.
        out.push_str(std::str::from_utf8(&digits[1..p]).expect("chiffres ASCII"));
    }
    out.push_str("e+");
    if exp < 10 {
        out.push('0');
        out.push((b'0' + exp as u8) as char);
    } else {
        let mut ebuf = [0u8; 20];
        let mut pos = ebuf.len();
        while exp > 0 {
            pos -= 1;
            ebuf[pos] = b'0' + (exp % 10) as u8;
            exp /= 10;
        }
        out.push_str(std::str::from_utf8(&ebuf[pos..]).expect("chiffres ASCII"));
    }
}

// ---------------------------------------------------------------------------
// Arithmétique d'intervalle dyadique sur la pile (`U256`, `M = 224` bits)
// ---------------------------------------------------------------------------

/// Intervalle dyadique `[lo * 2^exp, hi * 2^exp]` avec `2^(FAST_M-1) <= lo <= hi < 2^226`.
#[derive(Clone, Copy)]
struct Dyadic256 {
    lo: [u64; 4],
    hi: [u64; 4],
    exp: i64,
}

#[inline]
fn mul_u256(a: [u64; 4], b: [u64; 4]) -> [u64; 8] {
    let mut out = [0u64; 8];
    for i in 0..4 {
        let ai = a[i] as u128;
        if ai == 0 {
            continue;
        }
        let mut carry = 0u128;
        for j in 0..4 {
            let prod = (out[i + j] as u128) + ai * (b[j] as u128) + carry;
            out[i + j] = prod as u64;
            carry = prod >> 64;
        }
        out[i + 4] = carry as u64;
    }
    out
}

#[inline]
fn bit_len_u512(x: &[u64; 8]) -> u32 {
    for i in (0..8).rev() {
        if x[i] != 0 {
            return (i as u32) * 64 + (u64::BITS - x[i].leading_zeros());
        }
    }
    0
}

#[inline]
fn shr_u512_to_u256(x: &[u64; 8], shift: u32, round_up: bool) -> [u64; 4] {
    let word_shift = (shift / 64) as usize;
    let bit_shift = shift % 64;
    let mut out = [0u64; 4];
    for (j, slot) in out.iter_mut().enumerate() {
        let idx = word_shift + j;
        let lo = if idx < 8 { x[idx] } else { 0 };
        *slot = if bit_shift == 0 {
            lo
        } else {
            let hi = if idx + 1 < 8 { x[idx + 1] } else { 0 };
            (lo >> bit_shift) | (hi << (64 - bit_shift))
        };
    }
    if round_up {
        let mut dropped = false;
        for &w in &x[..word_shift.min(8)] {
            if w != 0 {
                dropped = true;
                break;
            }
        }
        if !dropped && bit_shift > 0 && word_shift < 8 && (x[word_shift] & ((1u64 << bit_shift) - 1)) != 0 {
            dropped = true;
        }
        if dropped {
            let mut carry = 1u64;
            for slot in &mut out {
                let (s, c) = slot.overflowing_add(carry);
                *slot = s;
                carry = u64::from(c);
                if carry == 0 {
                    break;
                }
            }
            debug_assert_eq!(carry, 0);
        }
    }
    out
}

#[inline]
fn mul_dyadic256(a: Dyadic256, b: Dyadic256) -> Dyadic256 {
    let p_lo = mul_u256(a.lo, b.lo);
    let p_hi = mul_u256(a.hi, b.hi);
    let bits_lo = bit_len_u512(&p_lo);
    let s = bits_lo - FAST_M;
    Dyadic256 {
        lo: shr_u512_to_u256(&p_lo, s, false),
        hi: shr_u512_to_u256(&p_hi, s, true),
        exp: a.exp + b.exp + (s as i64),
    }
}

/// Table précalculée paresseusement de `5^(2^j)` à `224` bits pour `j = 0..36` (2,6 Kio en cache L1).
fn pow5_table() -> &'static [Dyadic256; FAST_TABLE_BITS] {
    static TABLE: OnceLock<[Dyadic256; FAST_TABLE_BITS]> = OnceLock::new();
    TABLE.get_or_init(|| {
        // 5 = 0b101 (3 bits) -> 5 << (224 - 3) = 5 << 221 = [0, 0, 0, 5 << 29], exp = 3 - 224 = -221.
        let five = [0u64, 0, 0, 5u64 << 29];
        let mut t = [Dyadic256 { lo: five, hi: five, exp: 3 - FAST_M as i64 }; FAST_TABLE_BITS];
        for j in 1..FAST_TABLE_BITS {
            t[j] = mul_dyadic256(t[j - 1], t[j - 1]);
        }
        t
    })
}

/// Calcule l'encadrement `224` bits de `5^k` (`1 <= k < 2^36`) par lecture de la table `5^(2^j)`.
fn pow5_dyadic256(mut k: u64) -> Dyadic256 {
    debug_assert!(k > 0 && k < (1u64 << FAST_TABLE_BITS));
    let table = pow5_table();
    let tz = k.trailing_zeros() as usize;
    let mut acc = table[tz];
    k >>= tz + 1;
    let mut idx = tz + 1;
    while k != 0 {
        if (k & 1) != 0 {
            acc = mul_dyadic256(acc, table[idx]);
        }
        k >>= 1;
        idx += 1;
    }
    acc
}

/// Extrait les `FAST_W = 192` bits de tête de `limbs` (ou la valeur exacte si `bitlen <= 192`).
/// Rend `(x_lo, x_hi, exp_x)` tels que `x_lo * 2^exp_x <= x <= x_hi * 2^exp_x`.
#[inline]
fn top_192(limbs: &[u64], bitlen: u64) -> ([u64; 4], [u64; 4], i64) {
    if bitlen <= FAST_W {
        let mut x = [0u64; 4];
        for (dst, &src) in x.iter_mut().zip(limbs) {
            *dst = src;
        }
        return (x, x, 0);
    }
    let shift = bitlen - FAST_W;
    let word_shift = (shift / 64) as usize;
    let bit_shift = (shift % 64) as u32;
    let mut lo = [0u64; 4];
    for (j, slot) in lo.iter_mut().take(3).enumerate() {
        let w_lo = limbs.get(word_shift + j).copied().unwrap_or(0);
        *slot = if bit_shift == 0 {
            w_lo
        } else {
            let w_hi = limbs.get(word_shift + j + 1).copied().unwrap_or(0);
            (w_lo >> bit_shift) | (w_hi << (64 - bit_shift))
        };
    }
    let mut hi = lo;
    let mut carry = 1u64;
    for slot in &mut hi {
        let (s, c) = slot.overflowing_add(carry);
        *slot = s;
        carry = u64::from(c);
        if carry == 0 {
            break;
        }
    }
    (lo, hi, shift as i64)
}

/// Division exacte sur la pile `floor/ceil((num << shift) / den)` rendant un quotient `[u64; 3]` (`< 2^192`).
/// Précondition : `den[3] != 0` (vrai pour tout `p5_lo`/`p5_hi` car `>= 2^223`).
/// Rend `None` si `shift` ou le quotient dépasse la capacité fixe (bascule sur le repli `BigUint`).
fn div_shifted_u256(num: [u64; 4], shift: i64, den: [u64; 4], round_up: bool) -> Option<[u64; 3]> {
    debug_assert_ne!(den[3], 0);
    if !(0..=256).contains(&shift) {
        return None;
    }
    let shift = shift as u32;

    // Normalise `den` pour que `v[3] >= 2^63` (algorithme D de Knuth).
    let lz = den[3].leading_zeros();
    let total_shift = shift + lz;
    let v = shl_u256(den, lz);

    // Construit `u = num << total_shift` dans `[u64; 9]`.
    let mut u = [0u64; 9];
    let ws = (total_shift / 64) as usize;
    let bs = total_shift % 64;
    for (i, &w) in num.iter().enumerate() {
        if w == 0 {
            continue;
        }
        let idx = i + ws;
        if bs == 0 {
            if idx >= 9 {
                return None;
            }
            u[idx] |= w;
        } else {
            if idx >= 9 {
                return None;
            }
            u[idx] |= w << bs;
            let hi = w >> (64 - bs);
            if hi != 0 {
                if idx + 1 >= 9 {
                    return None;
                }
                u[idx + 1] |= hi;
            }
        }
    }
    // Le quotient tient sur 3 mots (`q[0..3]`) ssi `u[7..9] == 0` et `u[6..3] < v[3..0]`.
    if u[7] != 0 || u[8] != 0 || cmp_u256([u[3], u[4], u[5], u[6]], v).is_ge() {
        return None;
    }

    let mut q = [0u64; 3];
    let v3 = v[3] as u128;
    for j in (0..3).rev() {
        let num_hi = u[j + 4];
        let mut q_hat =
            if num_hi >= v[3] { u64::MAX } else { ((((num_hi as u128) << 64) | (u[j + 3] as u128)) / v3) as u64 };

        // Soustrait `q_hat * v[0..4]` de `u[j..j+5]`.
        let mut mul_carry = 0u128;
        let mut borrow = 0u128;
        for i in 0..4 {
            let p = (q_hat as u128) * (v[i] as u128) + mul_carry;
            mul_carry = p >> 64;
            let sub = (p as u64) as u128 + borrow;
            let ui = u[j + i] as u128;
            if ui >= sub {
                u[j + i] = (ui - sub) as u64;
                borrow = 0;
            } else {
                u[j + i] = ((1u128 << 64) + ui - sub) as u64;
                borrow = 1;
            }
        }
        let sub_top = mul_carry + borrow;
        let u_top = u[j + 4] as u128;
        if u_top >= sub_top {
            u[j + 4] = (u_top - sub_top) as u64;
        } else {
            // `q_hat` trop grand (d'au plus 2 par le théorème de Knuth) : ajuste en réadditionnant `v`.
            let mut neg = sub_top - u_top;
            while neg > 0 {
                q_hat -= 1;
                let mut add_carry = 0u128;
                for i in 0..4 {
                    let s = (u[j + i] as u128) + (v[i] as u128) + add_carry;
                    u[j + i] = s as u64;
                    add_carry = s >> 64;
                }
                if add_carry >= neg {
                    u[j + 4] = (add_carry - neg) as u64;
                    neg = 0;
                } else {
                    neg -= add_carry;
                }
            }
        }
        q[j] = q_hat;
    }

    if round_up && (u[0] | u[1] | u[2] | u[3]) != 0 {
        let mut carry = 1u64;
        for slot in &mut q {
            let (s, c) = slot.overflowing_add(carry);
            *slot = s;
            carry = u64::from(c);
            if carry == 0 {
                break;
            }
        }
        if carry != 0 {
            return None;
        }
    }
    Some(q)
}

#[inline]
fn shl_u256(a: [u64; 4], shift: u32) -> [u64; 4] {
    if shift == 0 {
        return a;
    }
    [
        a[0] << shift,
        (a[1] << shift) | (a[0] >> (64 - shift)),
        (a[2] << shift) | (a[1] >> (64 - shift)),
        (a[3] << shift) | (a[2] >> (64 - shift)),
    ]
}

#[inline]
fn cmp_u256(a: [u64; 4], b: [u64; 4]) -> std::cmp::Ordering {
    for i in (0..4).rev() {
        if a[i] != b[i] {
            return a[i].cmp(&b[i]);
        }
    }
    std::cmp::Ordering::Equal
}

#[inline]
fn cmp_u192(a: [u64; 3], b: [u64; 3]) -> std::cmp::Ordering {
    for i in (0..3).rev() {
        if a[i] != b[i] {
            return a[i].cmp(&b[i]);
        }
    }
    std::cmp::Ordering::Equal
}

/// Construit `val << f` en `[u64; 3]` pour `val: u128` et `0 <= f <= 64`.
#[inline]
fn shl_u128_to_u192(val: u128, f: u32) -> [u64; 3] {
    let lo = val as u64;
    let hi = (val >> 64) as u64;
    if f == 0 {
        [lo, hi, 0]
    } else if f < 64 {
        [lo << f, (hi << f) | (lo >> (64 - f)), hi >> (64 - f)]
    } else {
        [0, lo, hi]
    }
}

/// Division par 10 d'un `[u64; 3]` avec arrondi dirigé (`round_up = false` -> `floor`, `true` -> `ceil`).
#[inline]
fn div10_u192(a: [u64; 3], round_up: bool) -> [u64; 3] {
    let mut q = [0u64; 3];
    let mut rem = 0u128;
    for i in (0..3).rev() {
        let cur = (rem << 64) | (a[i] as u128);
        q[i] = (cur / 10) as u64;
        rem = cur % 10;
    }
    if round_up && rem != 0 {
        let mut carry = 1u64;
        for slot in &mut q {
            let (s, c) = slot.overflowing_add(carry);
            *slot = s;
            carry = u64::from(c);
            if carry == 0 {
                break;
            }
        }
    }
    q
}

/// Arrondi half-to-even de `s / 2^f` (`1 <= f < 64`), où le quotient tient dans `u128`.
#[inline]
fn rhe_u192(s: [u64; 3], f: u32) -> u128 {
    debug_assert!((1..64).contains(&f));
    let q_lo = (s[0] >> f) | (s[1] << (64 - f));
    let q_hi = (s[1] >> f) | (s[2] << (64 - f));
    let mut q = (q_lo as u128) | ((q_hi as u128) << 64);
    let mask = (1u64 << f) - 1;
    let rem = s[0] & mask;
    let half = 1u64 << (f - 1);
    if rem > half || (rem == half && (q & 1) == 1) {
        q += 1;
    }
    q
}

/// Chemin rapide `O(1)` sur la pile (zéro allocation) pour `bitlen > 128`.
fn try_exp_fast(limbs: &[u64], bitlen: u64, p: usize, e0: u64, k0: u64) -> Option<(u128, u64)> {
    if k0 >= (1u64 << FAST_TABLE_BITS) {
        return None;
    }
    let (x_lo, x_hi, exp_x) = top_192(limbs, bitlen);
    let p5 = pow5_dyadic256(k0);
    let shift = exp_x - p5.exp + (FAST_F as i64) - (k0 as i64);

    let s_lo = div_shifted_u256(x_lo, shift, p5.hi, false)?;
    let s_hi = div_shifted_u256(x_hi, shift, p5.lo, true)?;
    let limit = shl_u128_to_u192(POW10[p], FAST_F);

    if cmp_u192(s_lo, limit).is_ge() {
        // Certainement dans la décade supérieure : `e = e0 + 1`, divise l'intervalle par 10.
        let d_lo = div10_u192(s_lo, false);
        let d_hi = div10_u192(s_hi, true);
        let r_lo = rhe_u192(d_lo, FAST_F);
        let r_hi = rhe_u192(d_hi, FAST_F);
        if r_lo == r_hi {
            if r_lo == POW10[p] {
                return Some((POW10[p - 1], e0 + 2));
            }
            return Some((r_lo, e0 + 1));
        }
        return None;
    }

    if cmp_u192(s_hi, limit).is_lt() {
        // Certainement dans la décade `e0`.
        let r_lo = rhe_u192(s_lo, FAST_F);
        let r_hi = rhe_u192(s_hi, FAST_F);
        if r_lo == r_hi {
            if r_lo == POW10[p] {
                return Some((POW10[p - 1], e0 + 1));
            }
            return Some((r_lo, e0));
        }
        return None;
    }

    // L'intervalle enjambe `10^P * 2^F` : bascule sur le repli adaptatif.
    None
}

// ---------------------------------------------------------------------------
// Repli adaptatif (`BigUint`, `W` et `F` doublant) + division exacte si `W >= bitlen`
// ---------------------------------------------------------------------------

struct DyadicBig {
    lo: BigUint,
    hi: BigUint,
    exp: i64,
}

fn shr_ceil_big(x: &BigUint, shift: u64) -> BigUint {
    if shift == 0 {
        return x.clone();
    }
    let mut q = x >> shift;
    if &(&q << shift) != x {
        q += 1u8;
    }
    q
}

fn mul_dyadic_big(a: &DyadicBig, b: &DyadicBig, m_bits: u64) -> DyadicBig {
    let p_lo = &a.lo * &b.lo;
    let p_hi = &a.hi * &b.hi;
    let bits_lo = p_lo.bits();
    let s = bits_lo.saturating_sub(m_bits);
    DyadicBig { lo: &p_lo >> s, hi: shr_ceil_big(&p_hi, s), exp: a.exp + b.exp + (s as i64) }
}

fn pow5_dyadic_big(mut k: u64, m_bits: u64) -> DyadicBig {
    let mut base = DyadicBig { lo: BigUint::from(5u8), hi: BigUint::from(5u8), exp: 0 };
    // Normalise base à m_bits pour garder des facteurs homogènes.
    if m_bits > 3 {
        let s = m_bits - 3;
        base = DyadicBig { lo: &base.lo << s, hi: &base.hi << s, exp: -(s as i64) };
    }
    let mut acc: Option<DyadicBig> = None;
    while k > 0 {
        if (k & 1) != 0 {
            acc = Some(match acc {
                None => DyadicBig { lo: base.lo.clone(), hi: base.hi.clone(), exp: base.exp },
                Some(cur) => mul_dyadic_big(&cur, &base, m_bits),
            });
        }
        k >>= 1;
        if k > 0 {
            base = mul_dyadic_big(&base, &base, m_bits);
        }
    }
    acc.expect("k >= 1")
}

fn extract_top_big(limbs: &[u64], bitlen: u64, w: u64) -> (BigUint, BigUint, i64) {
    let shift = bitlen - w;
    let word_shift = (shift / 64) as usize;
    let bit_shift = (shift % 64) as u32;
    let count = limbs.len() - word_shift;
    let mut words = Vec::with_capacity(count);
    for i in 0..count {
        let lo = limbs[word_shift + i];
        let val = if bit_shift == 0 {
            lo
        } else {
            let hi = limbs.get(word_shift + i + 1).copied().unwrap_or(0);
            (lo >> bit_shift) | (hi << (64 - bit_shift))
        };
        words.push(val);
    }
    let lo = limbs_u64_to_biguint(&words);
    let hi = &lo + 1u8;
    (lo, hi, shift as i64)
}

fn limbs_u64_to_biguint(limbs: &[u64]) -> BigUint {
    let mut digits = Vec::with_capacity(limbs.len() * 2);
    for &w in limbs {
        digits.push(w as u32);
        digits.push((w >> 32) as u32);
    }
    BigUint::new(digits)
}

fn div_ceil_big(a: &BigUint, b: &BigUint) -> BigUint {
    let q = a / b;
    let r = a % b;
    if r == BigUint::ZERO { q } else { q + 1u8 }
}

fn rhe_big(s: &BigUint, f: u64) -> u128 {
    let q_big = s >> f;
    let mut q = u128::try_from(&q_big).expect("mantisse tient dans u128");
    let shifted = &q_big << f;
    let rem = s - shifted;
    let half = BigUint::ONE << (f - 1);
    if rem > half || (rem == half && (q & 1) == 1) {
        q += 1;
    }
    q
}

fn pow10_big(mut k: u64) -> BigUint {
    let mut base = BigUint::from(10u8);
    let mut res = BigUint::ONE;
    while k > 0 {
        if (k & 1) != 0 {
            res *= &base;
        }
        k >>= 1;
        if k > 0 {
            base = &base * &base;
        }
    }
    res
}

/// Division exacte finale en `BigUint` lorsque `W >= bitlen` (cas synthétiques exacts comme `10^50`).
fn exp_exact_big(limbs: &[u64], p: usize, e0: u64, k0: u64) -> (u128, u64) {
    let x = limbs_u64_to_biguint(limbs);
    let d = pow10_big(k0);
    let q_big = &x / &d;
    let r_big = &x % &d;
    let limit = BigUint::from(POW10[p]);

    if q_big >= limit {
        // Décade supérieure : divise `(q_big, r_big)` par 10 sans recalculer `10^(k0+1)`.
        let q2_big = &q_big / 10u8;
        let digit = u8::try_from(&q_big % 10u8).expect("chiffre 0..9");
        let mut m = u128::try_from(&q2_big).expect("mantisse tient dans u128");
        let inc = match digit.cmp(&5) {
            std::cmp::Ordering::Greater => true,
            std::cmp::Ordering::Less => false,
            std::cmp::Ordering::Equal => r_big != BigUint::ZERO || (m & 1) == 1,
        };
        if inc {
            m += 1;
        }
        if m == POW10[p] {
            return (POW10[p - 1], e0 + 2);
        }
        return (m, e0 + 1);
    }

    let mut m = u128::try_from(&q_big).expect("mantisse tient dans u128");
    let half = &d >> 1u32;
    if r_big > half || (r_big == half && (m & 1) == 1) {
        m += 1;
    }
    if m == POW10[p] {
        return (POW10[p - 1], e0 + 1);
    }
    (m, e0)
}

fn exp_large(limbs: &[u64], bitlen: u64, p: usize) -> (u128, u64) {
    // e0 <= floor(log10(x)) <= e0 + 1 garanti mathématiquement pour tout bitlen <= 10^15.
    let e0 = (((bitlen - 1) as u128) * LOG10_2_LO / LOG10_SCALE) as u64;
    let k0 = e0 - (p as u64 - 1);

    // 1. Chemin rapide O(1) en entiers fixes sur la pile (zéro allocation).
    if let Some(res) = try_exp_fast(limbs, bitlen, p, e0, k0) {
        return res;
    }

    // 2. Repli adaptatif : double W et F jusqu'à lever toute ambiguïté ou atteindre bitlen.
    let mut w: u64 = 384;
    let mut f: u64 = 32;
    let ten = BigUint::from(10u8);
    loop {
        if w >= bitlen {
            return exp_exact_big(limbs, p, e0, k0);
        }
        let m_bits = w + 64;
        let (x_lo, x_hi, exp_x) = extract_top_big(limbs, bitlen, w);
        let p5 = pow5_dyadic_big(k0, m_bits);
        let shift = exp_x - p5.exp + (f as i64) - (k0 as i64);
        let (s_lo, s_hi) = if shift >= 0 {
            let sh = shift as u64;
            ((&x_lo << sh) / &p5.hi, div_ceil_big(&(&x_hi << sh), &p5.lo))
        } else {
            let sh = (-shift) as u64;
            (&x_lo / (&p5.hi << sh), div_ceil_big(&x_hi, &(&p5.lo << sh)))
        };

        let limit = BigUint::from(POW10[p]) << f;
        if s_lo >= limit {
            let d_lo = &s_lo / &ten;
            let d_hi = div_ceil_big(&s_hi, &ten);
            let r_lo = rhe_big(&d_lo, f);
            let r_hi = rhe_big(&d_hi, f);
            if r_lo == r_hi {
                if r_lo == POW10[p] {
                    return (POW10[p - 1], e0 + 2);
                }
                return (r_lo, e0 + 1);
            }
        } else if s_hi < limit {
            let r_lo = rhe_big(&s_lo, f);
            let r_hi = rhe_big(&s_hi, f);
            if r_lo == r_hi {
                if r_lo == POW10[p] {
                    return (POW10[p - 1], e0 + 1);
                }
                return (r_lo, e0);
            }
        }

        w = w.saturating_mul(2);
        f = f.saturating_mul(2);
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::{Algo, fib_term};

    /// Référence indépendante par division exacte `x / 10^k` (zéro `BigUint::to_string()`), pour tester le chemin rapide.
    fn reference_exp(x: &BigUint, precision: u8) -> String {
        if *x == BigUint::ZERO {
            return String::from("0");
        }
        let p = precision as usize;
        // Trouve l'exposant exact `e` tel que `10^e <= x < 10^(e+1)` par bornes binaires + ajustement.
        let b = x.bits();
        let mut e = if b <= 1 { 0u64 } else { (((b - 1) as u128) * LOG10_2_LO / LOG10_SCALE) as u64 };
        while pow10_big(e + 1) <= *x {
            e += 1;
        }
        let (mut m, final_e) = if e < (p as u64 - 1) {
            let scaled = x * pow10_big((p as u64 - 1) - e);
            (u128::try_from(&scaled).expect("mantisse u128"), e)
        } else {
            let k = e - (p as u64 - 1);
            let d = pow10_big(k);
            let q = x / &d;
            let r = x % &d;
            let mut m = u128::try_from(&q).expect("mantisse u128");
            if k > 0 {
                let half = &d >> 1u32;
                if r > half || (r == half && (m & 1) == 1) {
                    m += 1;
                }
            }
            if m == POW10[p] { (POW10[p - 1], e + 1) } else { (m, e) }
        };
        let mut digits = [0u8; 34];
        for i in (0..p).rev() {
            digits[i] = b'0' + (m % 10) as u8;
            m /= 10;
        }
        let mut out = String::new();
        out.push(digits[0] as char);
        if p > 1 {
            out.push('.');
            out.push_str(std::str::from_utf8(&digits[1..p]).unwrap());
        }
        out.push_str("e+");
        if final_e < 10 {
            out.push('0');
            out.push((b'0' + final_e as u8) as char);
        } else {
            out.push_str(&final_e.to_string());
        }
        out
    }

    #[test]
    fn exp_petits_et_cas_limites_arrondi_half_to_even_et_report() {
        assert_eq!(format_exp_limbs(&[], 7), "0");
        assert_eq!(format_exp_limbs(&[0, 0], 1), "0");
        assert_eq!(format_exp_limbs(&[1], 1), "1e+00");
        assert_eq!(format_exp_limbs(&[1], 7), "1.000000e+00");
        assert_eq!(format_exp_limbs(&[55], 7), "5.500000e+01");
        assert_eq!(format_exp_limbs(&[9_999_995], 6), "1.00000e+07"); // report 9.999995 -> 1.00000e+07
        assert_eq!(format_exp_limbs(&[9_999_985], 6), "9.99998e+06"); // half-to-even (8 pair)
        assert_eq!(format_exp_limbs(&[9_999_975], 6), "9.99998e+06"); // half-to-even (7 impair)

        // Cas synthétiques au-delà de 128 bits : puissances exactes de 10, ±1, demi-entiers exacts, reports.
        let ten50 = pow10_big(50);
        let ten42 = pow10_big(42);
        let synthetic = [
            ten50.clone(),
            &ten50 - 1u8,
            &ten50 + 1u8,
            &ten50 - &ten42 * 5u8,        // 9.9999995e+49 -> 1.000000e+50 (P=7)
            &ten50 - &ten42 * 15u8,       // 9.9999985e+49 -> 9.999998e+49 (P=7, half-to-even pair)
            &ten50 - &ten42 * 25u8,       // 9.9999975e+49 -> 9.999998e+49 (P=7, half-to-even impair)
            &ten50 - &ten42 * 15u8 + 1u8, // juste au-dessus de 9.9999985e+49 -> 9.999999e+49
            pow10_big(120),
            pow10_big(120) - 1u8,
            pow10_big(120) - pow10_big(86) * 5u8, // report exact à P=34
            (BigUint::ONE << 256u32) - 1u8,
            BigUint::ONE << 256u32,
        ];
        for x in &synthetic {
            let limbs = x.to_u64_digits();
            for p in [1u8, 2, 7, 17, 24, 34] {
                assert_eq!(format_exp_limbs(&limbs, p), reference_exp(x, p), "p={p}, x={x}");
            }
        }
    }

    #[test]
    fn exp_concorde_avec_reference_sur_fibonacci_et_grands_termes() {
        for n in [0u64, 1, 2, 10, 50, 92, 93, 94, 185, 186, 187, 200, 278, 279, 500, 1000, 2000, 10_000] {
            let term = fib_term(n, Algo::Fast);
            let big = term.to_biguint();
            for p in [1u8, 7, 17, 34] {
                assert_eq!(format_exp_limbs(term.limbs(), p), reference_exp(&big, p), "n={n}, p={p}");
            }
        }
        // F(1 000 000) : top20 = 19532821287077577316, 208 988 chiffres -> exp = 208987.
        let f1m = fib_term(1_000_000, Algo::Fast);
        assert_eq!(format_exp_limbs(f1m.limbs(), 7), "1.953282e+208987");
        assert_eq!(format_exp_limbs(f1m.limbs(), 17), "1.9532821287077577e+208987");
        assert_eq!(format_exp_limbs(f1m.limbs(), 1), "2e+208987");
    }

    #[test]
    fn div_shifted_u256_egale_biguint_sur_cas_varies() {
        let mut seed = 0x1234_5678_9abc_def0u64;
        let mut next = || {
            seed = seed.wrapping_mul(6364136223846793005).wrapping_add(1442695040888963407);
            seed
        };
        for _ in 0..500 {
            let num = [next(), next(), next() | (1 << 63), 0];
            let den = [next(), next(), next(), (next() & ((1 << 32) - 1)) | (1 << 31)];
            let shift = (next() % 140) as i64;
            let num_big = limbs_u64_to_biguint(&num) << (shift as u64);
            let den_big = limbs_u64_to_biguint(&den);
            let want_floor = &num_big / &den_big;
            let want_ceil = div_ceil_big(&num_big, &den_big);
            if want_ceil.bits() <= 192 {
                let got_f = div_shifted_u256(num, shift, den, false).expect("floor");
                let got_c = div_shifted_u256(num, shift, den, true).expect("ceil");
                assert_eq!(limbs_u64_to_biguint(&got_f), want_floor);
                assert_eq!(limbs_u64_to_biguint(&got_c), want_ceil);
            }
        }
    }
}
