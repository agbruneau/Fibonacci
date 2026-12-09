//! Moteur NTT Montgomery 64 bits exact (stdlib pure, parallélisme `std::thread::scope`) pour grands termes.
//! Base 10^18 sur 3 premiers (CRT de Garner incrémental, pic RAM < 6 Gio à N = 10^10) et base 2^32 sur 2 premiers.
use num_bigint::BigUint;
use std::sync::{Mutex, OnceLock};

/// Base décimale partagée avec `lib.rs` : 10^18 < P3 < P2 < P1, donc chaque limbe est déjà réduit modulo chaque premier.
pub(crate) const BASE: u64 = 1_000_000_000_000_000_000;
const BASE_128: u128 = BASE as u128;

/// Seuil de longueur NTT à partir duquel les cœurs sont mobilisés par `std::thread::scope`.
const PARALLEL_NTT_FROM: usize = 16_384;

/// Taille maximale d'un bloc NTT exécuté entièrement en cache L2 (32 768 × 8 octets = 256 Kio).
const CACHE_BLOCK: usize = 32_768;

/// Au-dessous de ce seuil (16 384..=262 144 : ≤ 6 Mio par carré, ≤ 12 Mio par produit pour 3 premiers), paralléliser
/// les 3 premiers dans un seul `std::thread::scope` évite la surcharge de création de fils par étage externe;
/// au-delà (≥ 524 288), le CRT reste strictement incrémental premier par premier sur tous les cœurs pour plafonner
/// la RAM pic (< 6 Gio à N = 10^10).
const SMALL_PARALLEL_MAX: usize = 262_144;

/// Seuil en limbes (base 10^18 ou 2^32) au-dessous duquel la multiplication scolaire bat la NTT.
const SCHOOLBOOK_MAX_DEC: usize = 64;
const SCHOOLBOOK_MAX_BIN: usize = 96;

/// Paramètres d'un premier NTT 64 bits (< 2^62) pour l'arithmétique de Montgomery (R = 2^64).
#[derive(Clone, Copy)]
struct Prime {
    p: u64,
    two_p: u64,
    /// −P⁻¹ mod 2^64.
    ninv: u64,
    /// R² mod P = 2^128 mod P.
    r2: u64,
    /// Racine primitive modulo P.
    g: u64,
}

impl Prime {
    const fn new(p: u64, g: u64, ninv: u64, r2: u64) -> Self {
        Self { p, two_p: p * 2, ninv, r2, g }
    }

    /// Produit de Montgomery paresseux : rend a·b·R⁻¹ mod P dans [0, 2P) sans branche, pour a·b < 4P² (4P_i < 2^64).
    #[inline(always)]
    const fn mont_mul_lazy(self, a: u64, b: u64) -> u64 {
        let t = (a as u128) * (b as u128);
        let m = (t as u64).wrapping_mul(self.ninv);
        ((t + (m as u128) * (self.p as u128)) >> 64) as u64
    }

    /// Produit de Montgomery exact : rend a·b·R⁻¹ mod P dans [0, P), pour a·b < 4P².
    #[inline(always)]
    const fn mont_mul(self, a: u64, b: u64) -> u64 {
        let u = self.mont_mul_lazy(a, b);
        if u >= self.p { u - self.p } else { u }
    }

    /// Convertit x (< P) en forme de Montgomery x·R mod P.
    #[inline(always)]
    const fn to_mont(self, x: u64) -> u64 {
        self.mont_mul(x, self.r2)
    }

    /// Exponentiation modulaire en forme de Montgomery : rend (base^exp)·R mod P.
    const fn pow_mont(self, mut base_mont: u64, mut exp: u64) -> u64 {
        let mut res = self.to_mont(1);
        while exp > 0 {
            if exp & 1 == 1 {
                res = self.mont_mul(res, base_mont);
            }
            base_mont = self.mont_mul(base_mont, base_mont);
            exp >>= 1;
        }
        res
    }

    /// Facteur final N⁻¹·R² mod P : multiplié en Montgomery par N·c_k·R⁻¹, il rend directement c_k mod P dans [0, P).
    const fn inv_n_r2(self, n: usize) -> u64 {
        let n_mont = self.to_mont(n as u64);
        let inv_n_mont = self.pow_mont(n_mont, self.p - 2);
        self.mont_mul(inv_n_mont, self.r2)
    }

    /// Racine primitive de longueur `len` (puissance de 2), en forme de Montgomery; `inv` choisit son inverse.
    const fn stage_root(self, len: usize, inv: bool) -> u64 {
        let g_mont = self.to_mont(self.g);
        let root = self.pow_mont(g_mont, (self.p - 1) / len as u64);
        if inv { self.pow_mont(root, self.p - 2) } else { root }
    }
}

/// Trois premiers NTT exacts < 2^62 (2-adicité 57, 56 et 51); P1·P2·P3 ≈ 1,027·10^55 ≫ 5,81·10^43 à N = 10^10.
const P1: Prime = Prime::new(4_179_340_454_199_820_289, 3, 4_179_340_454_199_820_287, 1_878_466_934_230_121_386);
const P2: Prime = Prime::new(1_945_555_039_024_054_273, 5, 1_945_555_039_024_054_271, 269_548_777_697_434_221);
const P3: Prime = Prime::new(1_263_259_695_477_424_129, 29, 1_263_259_695_477_424_127, 811_450_713_608_930_224);

/// Constantes du CRT de Garner en forme de Montgomery : aucune division matérielle pour reconstruire (v1, v2, v3).
const INV_P1_MOD_P2_MONT: u64 = 627_598_399_685_178_806;
const P1_MOD_P3_MONT: u64 = 1_102_860_101_262_315_080;
const INV_P1P2_MOD_P3_MONT: u64 = 497_171_574_482_173_500;

/// Décomposition exacte P1·P2 = Q12·10^18 + R12 : la réduction 192 bits en base 10^18 tient entièrement en u128.
const Q12: u64 = 8_131_136_880_465_540_072;
const R12: u64 = 403_652_744_782_544_897;

/// Tables de racines en cache L1/L2 : un premier palier léger (`4 096` éléments, ~0,03 ms) couvre les tailles
/// jusqu'à 4 096 (p. ex. F(100 000)) sans payer la construction des 32 768 racines; le palier L2 (`32 768` éléments)
/// n'est construit paresseusement que lorsque `ntt_len > 4 096`.
const TIER1_BLOCK: usize = 4_096;

struct SmallTwiddles {
    /// Pour chaque `half` puissance de 2 ≤ len/2, `fwd[half + j] = ω_{2·half}^j · R mod P`.
    fwd: Vec<u64>,
    inv: Vec<u64>,
}

impl SmallTwiddles {
    fn build(prime: Prime, max_len: usize) -> Self {
        let mut fwd = vec![0u64; max_len];
        let mut inv = vec![0u64; max_len];
        let one = prime.to_mont(1);
        let mut half = 1;
        while half < max_len {
            let wf = prime.stage_root(half * 2, false);
            let wi = prime.stage_root(half * 2, true);
            let (mut cf, mut ci) = (one, one);
            for j in 0..half {
                fwd[half + j] = cf;
                inv[half + j] = ci;
                cf = prime.mont_mul(cf, wf);
                ci = prime.mont_mul(ci, wi);
            }
            half <<= 1;
        }
        Self { fwd, inv }
    }
}

fn twiddles(prime_idx: usize, ntt_len: usize) -> &'static SmallTwiddles {
    static TIER1: [OnceLock<SmallTwiddles>; 3] = [OnceLock::new(), OnceLock::new(), OnceLock::new()];
    static TIER2: [OnceLock<SmallTwiddles>; 3] = [OnceLock::new(), OnceLock::new(), OnceLock::new()];
    const PRIMES: [Prime; 3] = [P1, P2, P3];
    if ntt_len <= TIER1_BLOCK {
        TIER1[prime_idx].get_or_init(|| SmallTwiddles::build(PRIMES[prime_idx], TIER1_BLOCK))
    } else {
        TIER2[prime_idx].get_or_init(|| SmallTwiddles::build(PRIMES[prime_idx], CACHE_BLOCK))
    }
}

/// Nombre de fils matériels disponibles, lu une seule fois paresseusement (zéro coût au démarrage hors NTT).
fn num_threads() -> usize {
    static THREADS: OnceLock<usize> = OnceLock::new();
    *THREADS.get_or_init(|| std::thread::available_parallelism().map_or(1, |n| n.get()))
}

/// Tire le prochain élément d'un itérateur protégé par `Mutex` en libérant le `MutexGuard` avant de revenir :
/// évite le piège Rust où `while let Some(x) = q.lock().unwrap().next()` garde le verrou pendant tout le corps.
#[inline]
fn next_locked<I: Iterator>(queue: &Mutex<I>) -> Option<I::Item> {
    queue.lock().expect("verrou NTT").next()
}

/// Étage DIF unique sur un sous-bloc `(lo, hi)` avec racines avancées en registre par 4 voies indépendantes (ILP, zéro
/// table géante en RAM pour les grands étages).
#[inline]
fn dif_slice_step(lo: &mut [u64], hi: &mut [u64], prime: Prime, w_step: u64, j_start: usize) {
    debug_assert_eq!(lo.len(), hi.len());
    let two_p = prime.two_p;
    let mut w0 = prime.pow_mont(w_step, j_start as u64);
    let mut w1 = prime.mont_mul(w0, w_step);
    let mut w2 = prime.mont_mul(w1, w_step);
    let mut w3 = prime.mont_mul(w2, w_step);
    let w_step2 = prime.mont_mul(w_step, w_step);
    let w_step4 = prime.mont_mul(w_step2, w_step2);

    let (lo_chunks, lo_rem) = lo.as_chunks_mut::<4>();
    let (hi_chunks, hi_rem) = hi.as_chunks_mut::<4>();
    for (lc, hc) in lo_chunks.iter_mut().zip(hi_chunks.iter_mut()) {
        let ws = [w0, w1, w2, w3];
        for k in 0..4 {
            let u = lc[k];
            let v = hc[k];
            let mut s = u + v;
            if s >= two_p {
                s -= two_p;
            }
            let d = u + two_p - v;
            lc[k] = s;
            hc[k] = prime.mont_mul_lazy(d, ws[k]);
        }
        w0 = prime.mont_mul(w0, w_step4);
        w1 = prime.mont_mul(w1, w_step4);
        w2 = prime.mont_mul(w2, w_step4);
        w3 = prime.mont_mul(w3, w_step4);
    }
    let mut w = w0;
    for (u, v) in lo_rem.iter_mut().zip(hi_rem.iter_mut()) {
        let a = *u;
        let b = *v;
        let mut s = a + b;
        if s >= two_p {
            s -= two_p;
        }
        let d = a + two_p - b;
        *u = s;
        *v = prime.mont_mul_lazy(d, w);
        w = prime.mont_mul(w, w_step);
    }
}

/// Étage DIT inverse unique sur `(lo, hi)` avec racines avancées en registre par 4 voies indépendantes.
#[inline]
fn dit_slice_step(lo: &mut [u64], hi: &mut [u64], prime: Prime, w_step: u64, j_start: usize) {
    debug_assert_eq!(lo.len(), hi.len());
    let two_p = prime.two_p;
    let mut w0 = prime.pow_mont(w_step, j_start as u64);
    let mut w1 = prime.mont_mul(w0, w_step);
    let mut w2 = prime.mont_mul(w1, w_step);
    let mut w3 = prime.mont_mul(w2, w_step);
    let w_step2 = prime.mont_mul(w_step, w_step);
    let w_step4 = prime.mont_mul(w_step2, w_step2);

    let (lo_chunks, lo_rem) = lo.as_chunks_mut::<4>();
    let (hi_chunks, hi_rem) = hi.as_chunks_mut::<4>();
    for (lc, hc) in lo_chunks.iter_mut().zip(hi_chunks.iter_mut()) {
        let ws = [w0, w1, w2, w3];
        for k in 0..4 {
            let u = lc[k];
            let v = prime.mont_mul_lazy(hc[k], ws[k]);
            let mut s = u + v;
            if s >= two_p {
                s -= two_p;
            }
            let mut d = u + two_p - v;
            if d >= two_p {
                d -= two_p;
            }
            lc[k] = s;
            hc[k] = d;
        }
        w0 = prime.mont_mul(w0, w_step4);
        w1 = prime.mont_mul(w1, w_step4);
        w2 = prime.mont_mul(w2, w_step4);
        w3 = prime.mont_mul(w3, w_step4);
    }
    let mut w = w0;
    for (u, v) in lo_rem.iter_mut().zip(hi_rem.iter_mut()) {
        let a = *u;
        let b = prime.mont_mul_lazy(*v, w);
        let mut s = a + b;
        if s >= two_p {
            s -= two_p;
        }
        let mut d = a + two_p - b;
        if d >= two_p {
            d -= two_p;
        }
        *u = s;
        *v = d;
        w = prime.mont_mul(w, w_step);
    }
}

/// DIF en place dans le cache L2 (`a.len() <= CACHE_BLOCK`, puissance de 2).
/// Les étages `half = 2` et `half = 1` sont spécialisés : aucune multiplication pour les racines égales à 1.
fn ntt_dif_small(a: &mut [u64], prime: Prime, tw: &[u64]) {
    let n = a.len();
    debug_assert!(n.is_power_of_two() && n <= CACHE_BLOCK);
    let two_p = prime.two_p;
    let mut half = n >> 1;
    while half >= 4 {
        let len = half << 1;
        let roots = &tw[half..len];
        for block in a.chunks_exact_mut(len) {
            let (lo, hi) = block.split_at_mut(half);
            for ((u, v), &w) in lo.iter_mut().zip(hi.iter_mut()).zip(roots) {
                let x = *u;
                let y = *v;
                let mut s = x + y;
                if s >= two_p {
                    s -= two_p;
                }
                let d = x + two_p - y;
                *u = s;
                *v = prime.mont_mul_lazy(d, w);
            }
        }
        half >>= 1;
    }
    if n >= 4 {
        let img = tw[3]; // ω_4 · R mod P
        for b in a.as_chunks_mut::<4>().0 {
            let (x0, x1, x2, x3) = (b[0], b[1], b[2], b[3]);
            let mut s0 = x0 + x2;
            if s0 >= two_p {
                s0 -= two_p;
            }
            let mut d0 = x0 + two_p - x2;
            if d0 >= two_p {
                d0 -= two_p;
            }
            let mut s1 = x1 + x3;
            if s1 >= two_p {
                s1 -= two_p;
            }
            let d1 = prime.mont_mul_lazy(x1 + two_p - x3, img);
            // Fusion avec l'étage half = 1 (zéro multiplication).
            let mut r0 = s0 + s1;
            if r0 >= two_p {
                r0 -= two_p;
            }
            let mut r1 = s0 + two_p - s1;
            if r1 >= two_p {
                r1 -= two_p;
            }
            let mut r2 = d0 + d1;
            if r2 >= two_p {
                r2 -= two_p;
            }
            let mut r3 = d0 + two_p - d1;
            if r3 >= two_p {
                r3 -= two_p;
            }
            b[0] = r0;
            b[1] = r1;
            b[2] = r2;
            b[3] = r3;
        }
    } else if n == 2 {
        let (x0, x1) = (a[0], a[1]);
        let mut s = x0 + x1;
        if s >= two_p {
            s -= two_p;
        }
        let mut d = x0 + two_p - x1;
        if d >= two_p {
            d -= two_p;
        }
        a[0] = s;
        a[1] = d;
    }
}

/// DIT inverse en place dans le cache L2 (`a.len() <= CACHE_BLOCK`, puissance de 2).
/// Symétrique exact de `ntt_dif_small` : aucune permutation bit-reverse nécessaire.
fn intt_dit_small(a: &mut [u64], prime: Prime, tw: &[u64]) {
    let n = a.len();
    debug_assert!(n.is_power_of_two() && n <= CACHE_BLOCK);
    let two_p = prime.two_p;
    if n >= 4 {
        let img = tw[3]; // ω_4⁻¹ · R mod P
        for b in a.as_chunks_mut::<4>().0 {
            let (r0, r1, r2, r3) = (b[0], b[1], b[2], b[3]);
            // Fusion des étages half = 1 et half = 2.
            let mut s0 = r0 + r1;
            if s0 >= two_p {
                s0 -= two_p;
            }
            let mut s1 = r0 + two_p - r1;
            if s1 >= two_p {
                s1 -= two_p;
            }
            let mut d0 = r2 + r3;
            if d0 >= two_p {
                d0 -= two_p;
            }
            let d1 = prime.mont_mul_lazy(r2 + two_p - r3, img);
            let mut x0 = s0 + d0;
            if x0 >= two_p {
                x0 -= two_p;
            }
            let mut x2 = s0 + two_p - d0;
            if x2 >= two_p {
                x2 -= two_p;
            }
            let mut x1 = s1 + d1;
            if x1 >= two_p {
                x1 -= two_p;
            }
            let mut x3 = s1 + two_p - d1;
            if x3 >= two_p {
                x3 -= two_p;
            }
            b[0] = x0;
            b[1] = x1;
            b[2] = x2;
            b[3] = x3;
        }
    } else if n == 2 {
        let (x0, x1) = (a[0], a[1]);
        let mut s = x0 + x1;
        if s >= two_p {
            s -= two_p;
        }
        let mut d = x0 + two_p - x1;
        if d >= two_p {
            d -= two_p;
        }
        a[0] = s;
        a[1] = d;
    }
    let mut half = 4;
    while half < n {
        let len = half << 1;
        let roots = &tw[half..len];
        for block in a.chunks_exact_mut(len) {
            let (lo, hi) = block.split_at_mut(half);
            for ((u, v), &w) in lo.iter_mut().zip(hi.iter_mut()).zip(roots) {
                let x = *u;
                let y = prime.mont_mul_lazy(*v, w);
                let mut s = x + y;
                if s >= two_p {
                    s -= two_p;
                }
                let mut d = x + two_p - y;
                if d >= two_p {
                    d -= two_p;
                }
                *u = s;
                *v = d;
            }
        }
        half <<= 1;
    }
}

/// DIF séquentielle avec blocage cache L2 à `CACHE_BLOCK`.
fn ntt_dif_seq(a: &mut [u64], prime: Prime, tw: &[u64]) {
    let n = a.len();
    let mut len = n;
    while len > CACHE_BLOCK {
        let half = len >> 1;
        let w_step = prime.stage_root(len, false);
        for block in a.chunks_exact_mut(len) {
            let (lo, hi) = block.split_at_mut(half);
            dif_slice_step(lo, hi, prime, w_step, 0);
        }
        len = half;
    }
    for block in a.chunks_exact_mut(len) {
        ntt_dif_small(block, prime, tw);
    }
}

/// DIT inverse séquentielle avec blocage cache L2 à `CACHE_BLOCK`.
fn intt_dit_seq(a: &mut [u64], prime: Prime, tw: &[u64]) {
    let n = a.len();
    let block_len = n.min(CACHE_BLOCK);
    for block in a.chunks_exact_mut(block_len) {
        intt_dit_small(block, prime, tw);
    }
    let mut len = block_len << 1;
    while len <= n {
        let half = len >> 1;
        let w_step = prime.stage_root(len, true);
        for block in a.chunks_exact_mut(len) {
            let (lo, hi) = block.split_at_mut(half);
            dit_slice_step(lo, hi, prime, w_step, 0);
        }
        len <<= 1;
    }
}

/// Un étage externe DIF ou DIT parallélisé sur `threads` fils (y compris le fil principal : `threads - 1` spawns).
fn parallel_outer_stage(a: &mut [u64], len: usize, prime: Prime, inv: bool, threads: usize) {
    let half = len >> 1;
    let w_step = prime.stage_root(len, inv);
    let num_blocks = a.len() / len;
    if num_blocks >= threads {
        let blocks_per = num_blocks.div_ceil(threads);
        let chunk_elems = blocks_per * len;
        let run_chunk = move |chunk: &mut [u64]| {
            for block in chunk.chunks_exact_mut(len) {
                let (lo, hi) = block.split_at_mut(half);
                if inv {
                    dit_slice_step(lo, hi, prime, w_step, 0);
                } else {
                    dif_slice_step(lo, hi, prime, w_step, 0);
                }
            }
        };
        std::thread::scope(|s| {
            let mut chunks = a.chunks_mut(chunk_elems);
            let first = chunks.next();
            for chunk in chunks {
                s.spawn(move || run_chunk(chunk));
            }
            if let Some(chunk) = first {
                run_chunk(chunk);
            }
        });
    } else {
        // Découpe chaque demi-bloc en sous-tranches de taille `step` pour saturer tous les cœurs dès le 1er étage.
        let parts_per_block = threads.div_ceil(num_blocks);
        let step = half.div_ceil(parts_per_block).max(1024);
        let mut tasks: Vec<(&mut [u64], &mut [u64], usize)> = Vec::with_capacity(num_blocks * parts_per_block);
        for block in a.chunks_exact_mut(len) {
            let (lo, hi) = block.split_at_mut(half);
            let mut j = 0;
            for (lc, hc) in lo.chunks_mut(step).zip(hi.chunks_mut(step)) {
                let len_c = lc.len();
                tasks.push((lc, hc, j));
                j += len_c;
            }
        }
        let workers = threads.min(tasks.len());
        let queue = Mutex::new(tasks.into_iter());
        let worker = || {
            while let Some((lc, hc, j_start)) = next_locked(&queue) {
                if inv {
                    dit_slice_step(lc, hc, prime, w_step, j_start);
                } else {
                    dif_slice_step(lc, hc, prime, w_step, j_start);
                }
            }
        };
        std::thread::scope(|s| {
            for _ in 1..workers {
                s.spawn(worker);
            }
            worker();
        });
    }
}

/// Étage externe DIF sur deux tampons (`buf_a` et `buf_b`) dans un seul `std::thread::scope` (divise par 2 les spawns).
fn parallel_outer_stage_pair(a: &mut [u64], b: &mut [u64], len: usize, prime: Prime, threads: usize) {
    let half = len >> 1;
    let w_step = prime.stage_root(len, false);
    let num_blocks = a.len() / len;
    let parts_per_block = threads.div_ceil(num_blocks * 2).max(1);
    let step = half.div_ceil(parts_per_block).max(1024);
    let mut tasks: Vec<(&mut [u64], &mut [u64], usize)> = Vec::with_capacity(num_blocks * 2 * parts_per_block);
    for buf in [a, b] {
        for block in buf.chunks_exact_mut(len) {
            let (lo, hi) = block.split_at_mut(half);
            let mut j = 0;
            for (lc, hc) in lo.chunks_mut(step).zip(hi.chunks_mut(step)) {
                let len_c = lc.len();
                tasks.push((lc, hc, j));
                j += len_c;
            }
        }
    }
    let workers = threads.min(tasks.len());
    let queue = Mutex::new(tasks.into_iter());
    let worker = || {
        while let Some((lc, hc, j_start)) = next_locked(&queue) {
            dif_slice_step(lc, hc, prime, w_step, j_start);
        }
    };
    std::thread::scope(|s| {
        for _ in 1..workers {
            s.spawn(worker);
        }
        worker();
    });
}

/// Convolution cyclique séquentielle d'un carré modulo `prime`, mise à l'échelle dans [0, P) sur `out_len` éléments.
fn convolve_square_seq_scaled(a: &[u64], out_len: usize, ntt_len: usize, prime_idx: usize, prime: Prime) -> Vec<u64> {
    let tables = twiddles(prime_idx, ntt_len);
    let mut buf = vec![0u64; ntt_len];
    buf[..a.len()].copy_from_slice(a);
    ntt_dif_seq(&mut buf, prime, &tables.fwd);
    for x in buf.iter_mut() {
        let v = *x;
        *x = prime.mont_mul_lazy(v, v);
    }
    intt_dit_seq(&mut buf, prime, &tables.inv);
    let scale = prime.inv_n_r2(ntt_len);
    buf.truncate(out_len);
    for x in buf.iter_mut() {
        *x = prime.mont_mul(*x, scale);
    }
    buf
}

/// Convolution cyclique séquentielle d'un produit modulo `prime`, mise à l'échelle dans [0, P) sur `out_len` éléments.
fn convolve_mul_seq_scaled(
    a: &[u64],
    b: &[u64],
    out_len: usize,
    ntt_len: usize,
    prime_idx: usize,
    prime: Prime,
) -> Vec<u64> {
    let tables = twiddles(prime_idx, ntt_len);
    let mut buf_a = vec![0u64; ntt_len];
    let mut buf_b = vec![0u64; ntt_len];
    buf_a[..a.len()].copy_from_slice(a);
    buf_b[..b.len()].copy_from_slice(b);
    ntt_dif_seq(&mut buf_a, prime, &tables.fwd);
    ntt_dif_seq(&mut buf_b, prime, &tables.fwd);
    for (x, &y) in buf_a.iter_mut().zip(buf_b.iter()) {
        *x = prime.mont_mul_lazy(*x, y);
    }
    intt_dit_seq(&mut buf_a, prime, &tables.inv);
    let scale = prime.inv_n_r2(ntt_len);
    buf_a.truncate(out_len);
    for x in buf_a.iter_mut() {
        *x = prime.mont_mul(*x, scale);
    }
    buf_a
}

/// Choisit la taille de sous-bloc indépendant `sub` pour fusionner DIF interne + produit point-à-point + DIT interne
/// dans un seul `std::thread::scope` (`threads.next_power_of_two()` tranches : mesuré plus rapide à 100M/1B que
/// `4×` ou un plafond à `CACHE_BLOCK` car limite les étages externes et les créations de fils).
fn fused_sub_len(n: usize, threads: usize) -> usize {
    let target_chunks = threads.next_power_of_two();
    let max_chunks = (n / 2048).max(1);
    let chunks = target_chunks.min(max_chunks);
    n / chunks
}

/// Convolution cyclique d'un carré modulo `prime` : 2 transformées (DIF + DIT) au lieu de 3.
/// À la sortie, `buf[..out_len]` contient `N · c_k · R⁻¹ mod P` dans [0, 2P).
fn convolve_square_prime(buf: &mut [u64], prime_idx: usize, prime: Prime) {
    let n = buf.len();
    let tables = twiddles(prime_idx, n);
    let threads = if n >= PARALLEL_NTT_FROM { num_threads().min(n / 4096).max(1) } else { 1 };

    if threads <= 1 {
        ntt_dif_seq(buf, prime, &tables.fwd);
        for x in buf.iter_mut() {
            let v = *x;
            *x = prime.mont_mul_lazy(v, v);
        }
        intt_dit_seq(buf, prime, &tables.inv);
        return;
    }

    let sub = fused_sub_len(n, threads);
    // Étages externes DIF (`len > sub`).
    let mut len = n;
    while len > sub {
        parallel_outer_stage(buf, len, prime, false, threads);
        len >>= 1;
    }
    // Noyau fusionné en un seul scope (fil principal compris) : DIF interne → carré point-à-point → DIT interne
    // sur chaque sous-bloc indépendant `sub` (avec sous-blocage L2 à `CACHE_BLOCK` dans `ntt_dif_seq`/`intt_dit_seq`).
    let queue = Mutex::new(buf.chunks_exact_mut(sub));
    let worker = || {
        while let Some(chunk) = next_locked(&queue) {
            ntt_dif_seq(chunk, prime, &tables.fwd);
            for x in chunk.iter_mut() {
                let v = *x;
                *x = prime.mont_mul_lazy(v, v);
            }
            intt_dit_seq(chunk, prime, &tables.inv);
        }
    };
    std::thread::scope(|s| {
        for _ in 1..threads {
            s.spawn(worker);
        }
        worker();
    });
    // Étages externes DIT (`len > sub`).
    let mut len = sub << 1;
    while len <= n {
        parallel_outer_stage(buf, len, prime, true, threads);
        len <<= 1;
    }
}

/// Convolution cyclique d'un produit `buf_a * buf_b` modulo `prime` (résultat dans `buf_a`, `buf_b` détruit).
fn convolve_mul_prime(buf_a: &mut [u64], buf_b: &mut [u64], prime_idx: usize, prime: Prime) {
    let n = buf_a.len();
    debug_assert_eq!(n, buf_b.len());
    let tables = twiddles(prime_idx, n);
    let threads = if n >= PARALLEL_NTT_FROM { num_threads().min(n / 4096).max(1) } else { 1 };

    if threads <= 1 {
        ntt_dif_seq(buf_a, prime, &tables.fwd);
        ntt_dif_seq(buf_b, prime, &tables.fwd);
        for (a, &b) in buf_a.iter_mut().zip(buf_b.iter()) {
            *a = prime.mont_mul_lazy(*a, b);
        }
        intt_dit_seq(buf_a, prime, &tables.inv);
        return;
    }

    let sub = fused_sub_len(n, threads);
    let mut len = n;
    while len > sub {
        parallel_outer_stage_pair(buf_a, buf_b, len, prime, threads);
        len >>= 1;
    }
    // Noyau fusionné en un seul scope (fil principal compris) : DIF(a), DIF(b), produit point-à-point et DIT(a)
    // sur chaque sous-bloc indépendant `sub` (sous-blocage L2 à `CACHE_BLOCK` dans `ntt_dif_seq`/`intt_dit_seq`).
    let queue = Mutex::new(buf_a.chunks_exact_mut(sub).zip(buf_b.chunks_exact_mut(sub)));
    let worker = || {
        while let Some((ca, cb)) = next_locked(&queue) {
            ntt_dif_seq(ca, prime, &tables.fwd);
            ntt_dif_seq(cb, prime, &tables.fwd);
            for (a, &b) in ca.iter_mut().zip(cb.iter()) {
                *a = prime.mont_mul_lazy(*a, b);
            }
            intt_dit_seq(ca, prime, &tables.inv);
        }
    };
    std::thread::scope(|s| {
        for _ in 1..threads {
            s.spawn(worker);
        }
        worker();
    });
    let mut len = sub << 1;
    while len <= n {
        parallel_outer_stage(buf_a, len, prime, true, threads);
        len <<= 1;
    }
}

/// Extrait `buf[..out_len]` en multipliant par `inv_n_r2` (réduction exacte dans [0, P)), parallélisé au-delà du seuil.
fn extract_scaled(buf: &[u64], out_len: usize, prime: Prime, ntt_len: usize) -> Vec<u64> {
    let scale = prime.inv_n_r2(ntt_len);
    let mut out = vec![0u64; out_len];
    let threads = if out_len >= PARALLEL_NTT_FROM { num_threads() } else { 1 };
    if threads <= 1 {
        for (dst, &src) in out.iter_mut().zip(&buf[..out_len]) {
            *dst = prime.mont_mul(src, scale);
        }
        return out;
    }
    let chunk = out_len.div_ceil(threads);
    std::thread::scope(|s| {
        let mut iter = out.chunks_mut(chunk).zip(buf[..out_len].chunks(chunk));
        let first = iter.next();
        for (dst, src) in iter {
            s.spawn(move || {
                for (d, &x) in dst.iter_mut().zip(src) {
                    *d = prime.mont_mul(x, scale);
                }
            });
        }
        if let Some((dst, src)) = first {
            for (d, &x) in dst.iter_mut().zip(src) {
                *d = prime.mont_mul(x, scale);
            }
        }
    });
    out
}

/// CRT de Garner 192 bits + propagation de retenue en base 10^18, écrit sur place dans `r1` (zéro allocation de sortie).
/// Si `scale3 == 0`, `buf3[..out_len]` est déjà réduit dans [0, P3); sinon il est multiplié par `scale3 = inv_n3_r2`.
fn crt3_decimal_in_place(r1: &mut Vec<u64>, r2: &[u64], buf3: &[u64], scale3: u64) {
    let out_len = r1.len();
    debug_assert_eq!(r2.len(), out_len);
    let threads = if out_len >= PARALLEL_NTT_FROM { num_threads() } else { 1 };

    let step = |x1: u64, x2: u64, raw3: u64, carry: u128| -> (u64, u128) {
        let x3 = if scale3 == 0 { raw3 } else { P3.mont_mul(raw3, scale3) };
        let v1 = x1;
        // P1 < 3·P2 : deux soustractions conditionnelles évitent une division 64 bits.
        let mut v1_m2 = v1;
        if v1_m2 >= P2.p {
            v1_m2 -= P2.p;
        }
        if v1_m2 >= P2.p {
            v1_m2 -= P2.p;
        }
        let diff2 = if x2 >= v1_m2 { x2 - v1_m2 } else { x2 + P2.p - v1_m2 };
        let v2 = P2.mont_mul(diff2, INV_P1_MOD_P2_MONT);

        // P1 < 4·P3 et P2 < 2·P3 : réduction sans division avant (v1 + v2·P1) mod P3.
        let mut v1_m3 = v1;
        if v1_m3 >= P3.two_p {
            v1_m3 -= P3.two_p;
        }
        if v1_m3 >= P3.p {
            v1_m3 -= P3.p;
        }
        let v2_m3 = if v2 >= P3.p { v2 - P3.p } else { v2 };
        let v2_p1_m3 = P3.mont_mul(v2_m3, P1_MOD_P3_MONT);
        let mut t12_m3 = v1_m3 + v2_p1_m3;
        if t12_m3 >= P3.p {
            t12_m3 -= P3.p;
        }
        let diff3 = if x3 >= t12_m3 { x3 - t12_m3 } else { x3 + P3.p - t12_m3 };
        let v3 = P3.mont_mul(diff3, INV_P1P2_MOD_P3_MONT);

        // S = carry + v1 + v2·P1 + v3·(Q12·B + R12) : `lo` tient en 124 bits (< 2^128), `next_carry` en 123 bits.
        let lo = carry + (v1 as u128) + (v2 as u128) * (P1.p as u128) + (v3 as u128) * (R12 as u128);
        let q = lo / BASE_128;
        let limb = (lo - q * BASE_128) as u64;
        let next_carry = q + (v3 as u128) * (Q12 as u128);
        (limb, next_carry)
    };

    if threads <= 1 {
        let mut carry = 0u128;
        for i in 0..out_len {
            let (limb, next) = step(r1[i], r2[i], buf3[i], carry);
            r1[i] = limb;
            carry = next;
        }
        while carry > 0 {
            let q = carry / BASE_128;
            r1.push((carry - q * BASE_128) as u64);
            carry = q;
        }
        trim_dec(r1);
        return;
    }

    // Passe 1 parallèle par tranches (fil principal compris) : chaque fil ne renvoie qu'un seul u128 sortant.
    let chunk_size = out_len.div_ceil(threads);
    let num_chunks = out_len.div_ceil(chunk_size);
    let mut carries = vec![0u128; num_chunks];
    std::thread::scope(|s| {
        let mut iter = r1
            .chunks_mut(chunk_size)
            .zip(r2.chunks(chunk_size))
            .zip(buf3[..out_len].chunks(chunk_size))
            .zip(carries.iter_mut());
        let first = iter.next();
        for (((c1, c2), c3), cout) in iter {
            s.spawn(move || {
                let mut carry = 0u128;
                for i in 0..c1.len() {
                    let (limb, next) = step(c1[i], c2[i], c3[i], carry);
                    c1[i] = limb;
                    carry = next;
                }
                *cout = carry;
            });
        }
        if let Some((((c1, c2), c3), cout)) = first {
            let mut carry = 0u128;
            for i in 0..c1.len() {
                let (limb, next) = step(c1[i], c2[i], c3[i], carry);
                c1[i] = limb;
                carry = next;
            }
            *cout = carry;
        }
    });

    // Passe 2 séquentielle : raccorde la retenue sortante de chaque tranche (s'arrête en 2-3 limbes en pratique).
    let mut carry = 0u128;
    for (t, &chunk_carry) in carries.iter().enumerate() {
        let start = t * chunk_size;
        let end = (start + chunk_size).min(out_len);
        let mut i = start;
        while carry > 0 && i < end {
            let s = (r1[i] as u128) + carry;
            let q = s / BASE_128;
            r1[i] = (s - q * BASE_128) as u64;
            carry = q;
            i += 1;
        }
        carry += chunk_carry;
    }
    while carry > 0 {
        let q = carry / BASE_128;
        r1.push((carry - q * BASE_128) as u64);
        carry = q;
    }
    trim_dec(r1);
}

/// CRT de Garner 2 premiers (P1, P2) + retenue en base 2^32 : P1·P2 ≈ 8,13·10^36 ≫ 2,00·10^27 à N = 10^10.
/// Si `scale2 == 0`, `buf2[..out_len]` est déjà réduit dans [0, P2); sinon il est multiplié par `scale2`.
fn crt2_binary(r1: &[u64], buf2: &[u64], scale2: u64) -> Vec<u32> {
    let out_len = r1.len();
    let mut out = vec![0u32; out_len];
    let threads = if out_len >= PARALLEL_NTT_FROM { num_threads() } else { 1 };

    let step = |x1: u64, raw2: u64, carry: u128| -> (u32, u128) {
        let x2 = if scale2 == 0 { raw2 } else { P2.mont_mul(raw2, scale2) };
        let v1 = x1;
        let mut v1_m2 = v1;
        if v1_m2 >= P2.p {
            v1_m2 -= P2.p;
        }
        if v1_m2 >= P2.p {
            v1_m2 -= P2.p;
        }
        let diff2 = if x2 >= v1_m2 { x2 - v1_m2 } else { x2 + P2.p - v1_m2 };
        let v2 = P2.mont_mul(diff2, INV_P1_MOD_P2_MONT);
        let s = carry + (v1 as u128) + (v2 as u128) * (P1.p as u128);
        (s as u32, s >> 32)
    };

    if threads <= 1 {
        let mut carry = 0u128;
        for i in 0..out_len {
            let (limb, next) = step(r1[i], buf2[i], carry);
            out[i] = limb;
            carry = next;
        }
        while carry > 0 {
            out.push(carry as u32);
            carry >>= 32;
        }
        trim_bin(&mut out);
        return out;
    }

    let chunk_size = out_len.div_ceil(threads);
    let num_chunks = out_len.div_ceil(chunk_size);
    let mut carries = vec![0u128; num_chunks];
    std::thread::scope(|s| {
        let mut iter = out
            .chunks_mut(chunk_size)
            .zip(r1.chunks(chunk_size))
            .zip(buf2[..out_len].chunks(chunk_size))
            .zip(carries.iter_mut());
        let first = iter.next();
        for (((dst, c1), c2), cout) in iter {
            s.spawn(move || {
                let mut carry = 0u128;
                for i in 0..dst.len() {
                    let (limb, next) = step(c1[i], c2[i], carry);
                    dst[i] = limb;
                    carry = next;
                }
                *cout = carry;
            });
        }
        if let Some((((dst, c1), c2), cout)) = first {
            let mut carry = 0u128;
            for i in 0..dst.len() {
                let (limb, next) = step(c1[i], c2[i], carry);
                dst[i] = limb;
                carry = next;
            }
            *cout = carry;
        }
    });

    let mut carry = 0u128;
    for (t, &chunk_carry) in carries.iter().enumerate() {
        let start = t * chunk_size;
        let end = (start + chunk_size).min(out_len);
        let mut i = start;
        while carry > 0 && i < end {
            let s = (out[i] as u128) + carry;
            out[i] = s as u32;
            carry = s >> 32;
            i += 1;
        }
        carry += chunk_carry;
    }
    while carry > 0 {
        out.push(carry as u32);
        carry >>= 32;
    }
    trim_bin(&mut out);
    out
}

// ---------------------------------------------------------------------------
// Arithmétique décimale en base 10^18 (poids faible d'abord, jamais vide)
// ---------------------------------------------------------------------------

#[inline]
fn trim_dec(v: &mut Vec<u64>) {
    while v.len() > 1 && *v.last().unwrap() == 0 {
        v.pop();
    }
    if v.is_empty() {
        v.push(0);
    }
}

fn dec_add_assign(a: &mut Vec<u64>, b: &[u64]) {
    if a.len() < b.len() {
        a.resize(b.len(), 0);
    }
    let mut carry = 0u64;
    for (x, &y) in a.iter_mut().zip(b) {
        let sum = *x + y + carry;
        carry = u64::from(sum >= BASE);
        *x = sum - carry * BASE;
    }
    for x in &mut a[b.len()..] {
        if carry == 0 {
            break;
        }
        let sum = *x + carry;
        carry = u64::from(sum >= BASE);
        *x = sum - carry * BASE;
    }
    if carry != 0 {
        a.push(carry);
    }
}

fn dec_sub_assign(a: &mut Vec<u64>, b: &[u64]) {
    debug_assert!(a.len() >= b.len());
    let mut borrow = 0u64;
    for (x, &y) in a.iter_mut().zip(b) {
        let sub = y + borrow;
        if *x >= sub {
            *x -= sub;
            borrow = 0;
        } else {
            *x = *x + BASE - sub;
            borrow = 1;
        }
    }
    for x in &mut a[b.len()..] {
        if borrow == 0 {
            break;
        }
        if *x >= borrow {
            *x -= borrow;
            borrow = 0;
        } else {
            *x = *x + BASE - borrow;
            borrow = 1;
        }
    }
    debug_assert_eq!(borrow, 0);
    trim_dec(a);
}

fn dec_double_assign(a: &mut Vec<u64>) {
    let mut carry = 0u64;
    for x in a.iter_mut() {
        let sum = *x + *x + carry;
        carry = u64::from(sum >= BASE);
        *x = sum - carry * BASE;
    }
    if carry != 0 {
        a.push(carry);
    }
}

/// a *= 5 sur place : 5·(10^18 − 1) + 4 < 2^63, donc sans u128.
fn dec_mul5_assign(a: &mut Vec<u64>) {
    let mut carry = 0u64;
    for x in a.iter_mut() {
        let prod = *x * 5 + carry;
        carry = prod / BASE;
        *x = prod - carry * BASE;
    }
    if carry != 0 {
        a.push(carry);
    }
}

fn dec_add_alt_small(a: &mut Vec<u64>, delta: u64, sub: bool) {
    if sub {
        let mut borrow = delta;
        for x in a.iter_mut() {
            if *x >= borrow {
                *x -= borrow;
                borrow = 0;
                break;
            }
            *x = *x + BASE - borrow;
            borrow = 1;
        }
        debug_assert_eq!(borrow, 0);
        trim_dec(a);
    } else {
        let mut carry = delta;
        for x in a.iter_mut() {
            let sum = *x + carry;
            carry = u64::from(sum >= BASE);
            *x = sum - carry * BASE;
            if carry == 0 {
                break;
            }
        }
        if carry != 0 {
            a.push(carry);
        }
    }
}

fn dec_add_alt_two(a: &mut Vec<u64>, k_odd: bool) {
    dec_add_alt_small(a, 2, k_odd);
}

fn mul_dec_schoolbook(a: &[u64], b: &[u64]) -> Vec<u64> {
    let mut out = vec![0u64; a.len() + b.len()];
    for (i, &ai) in a.iter().enumerate() {
        if ai == 0 {
            continue;
        }
        let ai128 = ai as u128;
        let mut carry = 0u64;
        for (j, &bj) in b.iter().enumerate() {
            let prod = (out[i + j] as u128) + ai128 * (bj as u128) + (carry as u128);
            let q = prod / BASE_128;
            out[i + j] = (prod - q * BASE_128) as u64;
            carry = q as u64;
        }
        out[i + b.len()] += carry;
    }
    trim_dec(&mut out);
    out
}

/// Chemin incrémental premier par premier (utilisé au-delà de `SMALL_PARALLEL_MAX` et testé directement en PERF-RS-16).
fn square_dec_incremental(a: Vec<u64>) -> Vec<u64> {
    let out_len = a.len() * 2;
    let ntt_len = out_len.next_power_of_two();
    let mut buf = vec![0u64; ntt_len];

    // Premier 1
    buf[..a.len()].copy_from_slice(&a);
    convolve_square_prime(&mut buf, 0, P1);
    let mut r1 = extract_scaled(&buf, out_len, P1, ntt_len);

    // Premier 2 (réutilisation de `buf` : évite 1 Gio de défauts de page Windows).
    buf[..a.len()].copy_from_slice(&a);
    buf[a.len()..].fill(0);
    convolve_square_prime(&mut buf, 1, P2);
    let r2 = extract_scaled(&buf, out_len, P2, ntt_len);

    // Premier 3 : on libère `a` dès la copie terminée pour réduire la RAM pic.
    buf[..a.len()].copy_from_slice(&a);
    buf[a.len()..].fill(0);
    drop(a);
    convolve_square_prime(&mut buf, 2, P3);

    crt3_decimal_in_place(&mut r1, &r2, &buf, P3.inv_n_r2(ntt_len));
    r1
}

/// Carré en base 10^18 par NTT 3 premiers (parallélisme sur les 3 premiers à 16K..256K, CRT incrémental au-delà).
pub(crate) fn square_dec_owned(a: Vec<u64>) -> Vec<u64> {
    if a.len() <= SCHOOLBOOK_MAX_DEC {
        return mul_dec_schoolbook(&a, &a);
    }
    let out_len = a.len() * 2;
    let ntt_len = out_len.next_power_of_two();
    if (PARALLEL_NTT_FROM..=SMALL_PARALLEL_MAX).contains(&ntt_len) && num_threads() >= 3 {
        // 3 premiers en parallèle dans un seul scope (≤ 6 Mio) : 1 spawn au lieu de ~30.
        let (mut r1, r2, r3) = std::thread::scope(|s| {
            let h2 = s.spawn(|| convolve_square_seq_scaled(&a, out_len, ntt_len, 1, P2));
            let h3 = s.spawn(|| convolve_square_seq_scaled(&a, out_len, ntt_len, 2, P3));
            let r1 = convolve_square_seq_scaled(&a, out_len, ntt_len, 0, P1);
            (r1, h2.join().expect("fil NTT P2"), h3.join().expect("fil NTT P3"))
        });
        drop(a);
        crt3_decimal_in_place(&mut r1, &r2, &r3, 0);
        return r1;
    }
    square_dec_incremental(a)
}

/// Chemin incrémental premier par premier pour `mul_dec_owned` (plafonne la RAM pic < 6 Gio à N = 10^10).
fn mul_dec_incremental(a: Vec<u64>, b: Vec<u64>) -> Vec<u64> {
    let out_len = a.len() + b.len();
    let ntt_len = out_len.next_power_of_two();
    let mut buf_a = vec![0u64; ntt_len];
    let mut buf_b = vec![0u64; ntt_len];

    // Premier 1
    buf_a[..a.len()].copy_from_slice(&a);
    buf_b[..b.len()].copy_from_slice(&b);
    convolve_mul_prime(&mut buf_a, &mut buf_b, 0, P1);
    let mut r1 = extract_scaled(&buf_a, out_len, P1, ntt_len);

    // Premier 2 (réutilisation de `buf_a` et `buf_b`).
    buf_a[..a.len()].copy_from_slice(&a);
    buf_a[a.len()..].fill(0);
    buf_b[..b.len()].copy_from_slice(&b);
    buf_b[b.len()..].fill(0);
    convolve_mul_prime(&mut buf_a, &mut buf_b, 1, P2);
    let r2 = extract_scaled(&buf_a, out_len, P2, ntt_len);

    // Premier 3 : libération immédiate de `a` et `b`, puis de `buf_b` avant le CRT.
    buf_a[..a.len()].copy_from_slice(&a);
    buf_a[a.len()..].fill(0);
    buf_b[..b.len()].copy_from_slice(&b);
    buf_b[b.len()..].fill(0);
    drop(a);
    drop(b);
    convolve_mul_prime(&mut buf_a, &mut buf_b, 2, P3);
    drop(buf_b);

    crt3_decimal_in_place(&mut r1, &r2, &buf_a, P3.inv_n_r2(ntt_len));
    r1
}

/// Produit en base 10^18 par NTT 3 premiers (parallélisme sur les 3 premiers à 16K..256K, CRT incrémental au-delà).
pub(crate) fn mul_dec_owned(a: Vec<u64>, b: Vec<u64>) -> Vec<u64> {
    if a.len().min(b.len()) <= SCHOOLBOOK_MAX_DEC {
        return mul_dec_schoolbook(&a, &b);
    }
    let out_len = a.len() + b.len();
    let ntt_len = out_len.next_power_of_two();
    if (PARALLEL_NTT_FROM..=SMALL_PARALLEL_MAX).contains(&ntt_len) && num_threads() >= 3 {
        // 3 premiers en parallèle dans un seul scope (≤ 12 Mio) : 1 spawn au lieu de ~30.
        let (mut r1, r2, r3) = std::thread::scope(|s| {
            let h2 = s.spawn(|| convolve_mul_seq_scaled(&a, &b, out_len, ntt_len, 1, P2));
            let h3 = s.spawn(|| convolve_mul_seq_scaled(&a, &b, out_len, ntt_len, 2, P3));
            let r1 = convolve_mul_seq_scaled(&a, &b, out_len, ntt_len, 0, P1);
            (r1, h2.join().expect("fil NTT P2"), h3.join().expect("fil NTT P3"))
        });
        drop(a);
        drop(b);
        crt3_decimal_in_place(&mut r1, &r2, &r3, 0);
        return r1;
    }
    mul_dec_incremental(a, b)
}

/// Doublement rapide en base 10^18 (formules de GMP, 2 carrés par bit, 1 seul produit au dernier bit).
pub(crate) fn fast_decimal(n: u64) -> Vec<u64> {
    let bits = u64::BITS - n.leading_zeros();
    if bits < 2 {
        return vec![n];
    }
    let (mut a, mut b) = (vec![1u64], vec![0u64]);
    for i in (1..bits - 1).rev() {
        let mut a2 = square_dec_owned(a);
        let mut b2 = square_dec_owned(b);
        // Combinaisons sur place dans `a2` et `b2` : aucune allocation hors les deux carrés.
        dec_add_assign(&mut b2, &a2); // F(2k−1) = F(k)² + F(k−1)²
        dec_mul5_assign(&mut a2);
        dec_sub_assign(&mut a2, &b2); // 4F(k)² − F(k−1)²
        dec_add_alt_two(&mut a2, (n >> (i + 1)) & 1 == 1); // F(2k+1)
        dec_sub_assign(&mut a2, &b2); // F(2k) = F(2k+1) − F(2k−1)
        if (n >> i) & 1 == 1 {
            dec_add_assign(&mut b2, &a2); // F(2k+1) = F(2k−1) + F(2k)
            a = b2;
            b = a2;
        } else {
            a = a2;
            b = b2;
        }
    }
    // Dernier bit en un seul produit : F(2k) = F(k)·(F(k)+2F(k−1)), F(2k+1) = (2F(k)−F(k−1))·(2F(k)+F(k−1)) + 2(−1)^k.
    if n & 1 == 0 {
        dec_double_assign(&mut b);
        dec_add_assign(&mut b, &a);
        return mul_dec_owned(a, b);
    }
    dec_double_assign(&mut a);
    let mut diff = a.clone();
    dec_sub_assign(&mut diff, &b);
    dec_add_assign(&mut a, &b);
    drop(b);
    let mut odd = mul_dec_owned(diff, a);
    dec_add_alt_two(&mut odd, (n >> 1) & 1 == 1);
    odd
}

/// Exponentiation de Q = [[1,1],[1,0]] en base 10^18 (3 carrés symétriques par bit, dernier bit réduit à F(n)).
pub(crate) fn matrix_decimal(n: u64) -> Vec<u64> {
    let bits = u64::BITS - n.leading_zeros();
    if bits < 2 {
        return vec![n];
    }
    let (mut p, mut q, mut r) = (vec![1u64], vec![1u64], vec![0u64]);
    for i in (1..bits - 1).rev() {
        let p2 = square_dec_owned(p);
        let q2 = square_dec_owned(q);
        let r2 = square_dec_owned(r);
        if (n >> i) & 1 == 1 {
            // (Q^k)²·Q : p' = p² + q², q' = p² − r², puis (p'+q', p', q') en réutilisant les 3 tampons.
            let mut p_prime = q2;
            dec_add_assign(&mut p_prime, &p2);
            let mut q_prime = p2;
            dec_sub_assign(&mut q_prime, &r2);
            let mut new_p = r2;
            new_p.clone_from(&p_prime);
            dec_add_assign(&mut new_p, &q_prime);
            p = new_p;
            q = p_prime;
            r = q_prime;
        } else {
            // (Q^k)² : p' = p² + q², r' = q² + r², q' = p' − r' en réutilisant `r2`.
            let mut p_prime = p2;
            dec_add_assign(&mut p_prime, &q2);
            let mut r_prime = q2;
            dec_add_assign(&mut r_prime, &r2);
            let mut q_prime = r2;
            q_prime.clone_from(&p_prime);
            dec_sub_assign(&mut q_prime, &r_prime);
            p = p_prime;
            q = q_prime;
            r = r_prime;
        }
    }
    // Dernier bit en un seul produit (3 NTT au lieu de 4) :
    // pair : F(2k) = q·(p + r); impair : par det(Q^k) = p·r − q² = (−1)^k, F(2k+1) = p² + q² = p·(p + r) − (−1)^k.
    if n & 1 == 0 {
        dec_add_assign(&mut p, &r);
        drop(r);
        mul_dec_owned(q, p)
    } else {
        drop(q);
        dec_add_assign(&mut r, &p);
        let mut odd = mul_dec_owned(p, r);
        dec_add_alt_small(&mut odd, 1, (n >> 1) & 1 == 0);
        odd
    }
}

// ---------------------------------------------------------------------------
// Arithmétique binaire en base 2^32 (seam 1 `fib(n, algo) -> BigUint` en O(N log N))
// ---------------------------------------------------------------------------

#[inline]
fn trim_bin(v: &mut Vec<u32>) {
    while v.len() > 1 && *v.last().unwrap() == 0 {
        v.pop();
    }
    if v.is_empty() {
        v.push(0);
    }
}

fn bin_add_assign(a: &mut Vec<u32>, b: &[u32]) {
    if a.len() < b.len() {
        a.resize(b.len(), 0);
    }
    let mut carry = 0u64;
    for (x, &y) in a.iter_mut().zip(b) {
        let sum = (*x as u64) + (y as u64) + carry;
        *x = sum as u32;
        carry = sum >> 32;
    }
    for x in &mut a[b.len()..] {
        if carry == 0 {
            break;
        }
        let sum = (*x as u64) + carry;
        *x = sum as u32;
        carry = sum >> 32;
    }
    if carry != 0 {
        a.push(carry as u32);
    }
}

fn bin_sub_assign(a: &mut Vec<u32>, b: &[u32]) {
    debug_assert!(a.len() >= b.len());
    let mut borrow = 0u64;
    for (x, &y) in a.iter_mut().zip(b) {
        let sub = (y as u64) + borrow;
        let xv = *x as u64;
        if xv >= sub {
            *x = (xv - sub) as u32;
            borrow = 0;
        } else {
            *x = ((1u64 << 32) + xv - sub) as u32;
            borrow = 1;
        }
    }
    for x in &mut a[b.len()..] {
        if borrow == 0 {
            break;
        }
        let xv = *x as u64;
        if xv >= borrow {
            *x = (xv - borrow) as u32;
            borrow = 0;
        } else {
            *x = ((1u64 << 32) + xv - borrow) as u32;
            borrow = 1;
        }
    }
    debug_assert_eq!(borrow, 0);
    trim_bin(a);
}

fn bin_double_assign(a: &mut Vec<u32>) {
    let mut carry = 0u32;
    for x in a.iter_mut() {
        let next = *x >> 31;
        *x = (*x << 1) | carry;
        carry = next;
    }
    if carry != 0 {
        a.push(carry);
    }
}

fn bin_mul5_assign(a: &mut Vec<u32>) {
    let mut carry = 0u64;
    for x in a.iter_mut() {
        let prod = (*x as u64) * 5 + carry;
        *x = prod as u32;
        carry = prod >> 32;
    }
    if carry != 0 {
        a.push(carry as u32);
    }
}

fn bin_add_alt_small(a: &mut Vec<u32>, delta: u64, sub: bool) {
    if sub {
        let mut borrow = delta;
        for x in a.iter_mut() {
            let xv = *x as u64;
            if xv >= borrow {
                *x = (xv - borrow) as u32;
                borrow = 0;
                break;
            }
            *x = ((1u64 << 32) + xv - borrow) as u32;
            borrow = 1;
        }
        debug_assert_eq!(borrow, 0);
        trim_bin(a);
    } else {
        let mut carry = delta;
        for x in a.iter_mut() {
            let sum = (*x as u64) + carry;
            *x = sum as u32;
            carry = sum >> 32;
            if carry == 0 {
                break;
            }
        }
        if carry != 0 {
            a.push(carry as u32);
        }
    }
}

fn bin_add_alt_two(a: &mut Vec<u32>, k_odd: bool) {
    bin_add_alt_small(a, 2, k_odd);
}

fn mul_bin_schoolbook(a: &[u32], b: &[u32]) -> Vec<u32> {
    let mut out = vec![0u32; a.len() + b.len()];
    for (i, &ai) in a.iter().enumerate() {
        if ai == 0 {
            continue;
        }
        let ai64 = ai as u64;
        let mut carry = 0u64;
        for (j, &bj) in b.iter().enumerate() {
            let prod = (out[i + j] as u64) + ai64 * (bj as u64) + carry;
            out[i + j] = prod as u32;
            carry = prod >> 32;
        }
        out[i + b.len()] += carry as u32;
    }
    trim_bin(&mut out);
    out
}

fn square_bin_incremental(a: Vec<u32>) -> Vec<u32> {
    let out_len = a.len() * 2;
    let ntt_len = out_len.next_power_of_two();
    let mut buf = vec![0u64; ntt_len];

    // Base 2^32 : 2 premiers (P1·P2 ≈ 8,13·10^36) suffisent avec une marge > 4·10^9 à N = 10^10.
    for (dst, &src) in buf.iter_mut().zip(&a) {
        *dst = src as u64;
    }
    convolve_square_prime(&mut buf, 0, P1);
    let r1 = extract_scaled(&buf, out_len, P1, ntt_len);

    for (dst, &src) in buf.iter_mut().zip(&a) {
        *dst = src as u64;
    }
    buf[a.len()..].fill(0);
    drop(a);
    convolve_square_prime(&mut buf, 1, P2);

    crt2_binary(&r1, &buf, P2.inv_n_r2(ntt_len))
}

fn square_bin_owned(a: Vec<u32>) -> Vec<u32> {
    if a.len() <= SCHOOLBOOK_MAX_BIN {
        return mul_bin_schoolbook(&a, &a);
    }
    let out_len = a.len() * 2;
    let ntt_len = out_len.next_power_of_two();
    if (PARALLEL_NTT_FROM..=SMALL_PARALLEL_MAX).contains(&ntt_len) && num_threads() >= 2 {
        // 2 premiers en parallèle dans un seul scope (≤ 4 Mio) : 1 spawn au lieu d'étages externes multiples.
        let a64: Vec<u64> = a.iter().map(|&x| x as u64).collect();
        drop(a);
        let (r1, r2) = std::thread::scope(|s| {
            let h2 = s.spawn(|| convolve_square_seq_scaled(&a64, out_len, ntt_len, 1, P2));
            let r1 = convolve_square_seq_scaled(&a64, out_len, ntt_len, 0, P1);
            (r1, h2.join().expect("fil NTT P2"))
        });
        return crt2_binary(&r1, &r2, 0);
    }
    square_bin_incremental(a)
}

fn mul_bin_incremental(a: Vec<u32>, b: Vec<u32>) -> Vec<u32> {
    let out_len = a.len() + b.len();
    let ntt_len = out_len.next_power_of_two();
    let mut buf_a = vec![0u64; ntt_len];
    let mut buf_b = vec![0u64; ntt_len];

    for (dst, &src) in buf_a.iter_mut().zip(&a) {
        *dst = src as u64;
    }
    for (dst, &src) in buf_b.iter_mut().zip(&b) {
        *dst = src as u64;
    }
    convolve_mul_prime(&mut buf_a, &mut buf_b, 0, P1);
    let r1 = extract_scaled(&buf_a, out_len, P1, ntt_len);

    for (dst, &src) in buf_a.iter_mut().zip(&a) {
        *dst = src as u64;
    }
    buf_a[a.len()..].fill(0);
    for (dst, &src) in buf_b.iter_mut().zip(&b) {
        *dst = src as u64;
    }
    buf_b[b.len()..].fill(0);
    drop(a);
    drop(b);
    convolve_mul_prime(&mut buf_a, &mut buf_b, 1, P2);
    drop(buf_b);

    crt2_binary(&r1, &buf_a, P2.inv_n_r2(ntt_len))
}

fn mul_bin_owned(a: Vec<u32>, b: Vec<u32>) -> Vec<u32> {
    if a.len().min(b.len()) <= SCHOOLBOOK_MAX_BIN {
        return mul_bin_schoolbook(&a, &b);
    }
    let out_len = a.len() + b.len();
    let ntt_len = out_len.next_power_of_two();
    if (PARALLEL_NTT_FROM..=SMALL_PARALLEL_MAX).contains(&ntt_len) && num_threads() >= 2 {
        // 2 premiers en parallèle dans un seul scope (≤ 8 Mio) : 1 spawn au lieu d'étages externes multiples.
        let a64: Vec<u64> = a.iter().map(|&x| x as u64).collect();
        let b64: Vec<u64> = b.iter().map(|&x| x as u64).collect();
        drop(a);
        drop(b);
        let (r1, r2) = std::thread::scope(|s| {
            let h2 = s.spawn(|| convolve_mul_seq_scaled(&a64, &b64, out_len, ntt_len, 1, P2));
            let r1 = convolve_mul_seq_scaled(&a64, &b64, out_len, ntt_len, 0, P1);
            (r1, h2.join().expect("fil NTT P2"))
        });
        return crt2_binary(&r1, &r2, 0);
    }
    mul_bin_incremental(a, b)
}

/// Doublement rapide binaire en base 2^32 (NTT 2 premiers), converti en O(N) via `BigUint::new`.
pub(crate) fn fast_binary(n: u64) -> BigUint {
    let bits = u64::BITS - n.leading_zeros();
    if bits < 2 {
        return BigUint::from(n);
    }
    let (mut a, mut b) = (vec![1u32], vec![0u32]);
    for i in (1..bits - 1).rev() {
        let mut a2 = square_bin_owned(a);
        let mut b2 = square_bin_owned(b);
        bin_add_assign(&mut b2, &a2);
        bin_mul5_assign(&mut a2);
        bin_sub_assign(&mut a2, &b2);
        bin_add_alt_two(&mut a2, (n >> (i + 1)) & 1 == 1);
        bin_sub_assign(&mut a2, &b2);
        if (n >> i) & 1 == 1 {
            bin_add_assign(&mut b2, &a2);
            a = b2;
            b = a2;
        } else {
            a = a2;
            b = b2;
        }
    }
    let limbs = if n & 1 == 0 {
        bin_double_assign(&mut b);
        bin_add_assign(&mut b, &a);
        mul_bin_owned(a, b)
    } else {
        bin_double_assign(&mut a);
        let mut diff = a.clone();
        bin_sub_assign(&mut diff, &b);
        bin_add_assign(&mut a, &b);
        drop(b);
        let mut odd = mul_bin_owned(diff, a);
        bin_add_alt_two(&mut odd, (n >> 1) & 1 == 1);
        odd
    };
    BigUint::new(limbs)
}

/// Exponentiation matricielle binaire en base 2^32 (NTT 2 premiers), convertie en O(N) via `BigUint::new`.
pub(crate) fn matrix_binary(n: u64) -> BigUint {
    let bits = u64::BITS - n.leading_zeros();
    if bits < 2 {
        return BigUint::from(n);
    }
    let (mut p, mut q, mut r) = (vec![1u32], vec![1u32], vec![0u32]);
    for i in (1..bits - 1).rev() {
        let p2 = square_bin_owned(p);
        let q2 = square_bin_owned(q);
        let r2 = square_bin_owned(r);
        if (n >> i) & 1 == 1 {
            let mut p_prime = q2;
            bin_add_assign(&mut p_prime, &p2);
            let mut q_prime = p2;
            bin_sub_assign(&mut q_prime, &r2);
            let mut new_p = r2;
            new_p.clone_from(&p_prime);
            bin_add_assign(&mut new_p, &q_prime);
            p = new_p;
            q = p_prime;
            r = q_prime;
        } else {
            let mut p_prime = p2;
            bin_add_assign(&mut p_prime, &q2);
            let mut r_prime = q2;
            bin_add_assign(&mut r_prime, &r2);
            let mut q_prime = r2;
            q_prime.clone_from(&p_prime);
            bin_sub_assign(&mut q_prime, &r_prime);
            p = p_prime;
            q = q_prime;
            r = r_prime;
        }
    }
    // Dernier bit en un seul produit (Cassini sur Q^k pour le cas impair : F(2k+1) = p·(p + r) − (−1)^k).
    let limbs = if n & 1 == 0 {
        bin_add_assign(&mut p, &r);
        drop(r);
        mul_bin_owned(q, p)
    } else {
        drop(q);
        bin_add_assign(&mut r, &p);
        let mut odd = mul_bin_owned(p, r);
        bin_add_alt_small(&mut odd, 1, (n >> 1) & 1 == 0);
        odd
    };
    BigUint::new(limbs)
}

#[cfg(test)]
mod tests {
    use super::*;

    // PERF-RS-15, hors catalogue : vérifie chaque constante Montgomery/CRT (P_i, 2-adicité, préconditions Harvey/CRT,
    // -P_i^-1 mod 2^64, R^2 mod P_i, racines primitives jusqu'à l'ordre 2^28 requis à N = 10^10, inverses de Garner et
    // décomposition exacte P1·P2 = Q12·10^18 + R12).
    #[test]
    fn perf_rs_15_constantes_montgomery_et_crt_exactes() {
        // Préconditions structurelles exploitées par `mont_mul_lazy`, `crt3_decimal_in_place` et `crt2_binary`.
        const {
            assert!((P1.p - 1).trailing_zeros() == 57);
            assert!((P2.p - 1).trailing_zeros() == 56);
            assert!((P3.p - 1).trailing_zeros() == 51);
            assert!((P1.p as u128) * 4 < (1u128 << 64));
            assert!(BASE < P3.p && P3.p < P2.p && P2.p < P1.p);
            assert!(P1.p < 3 * P2.p);
            assert!(P1.p < 4 * P3.p);
            assert!(P2.p < 2 * P3.p);
            assert!(R12 < BASE);
        }
        for prime in [P1, P2, P3] {
            // P · ninv ≡ −1 (mod 2^64)
            assert_eq!(prime.p.wrapping_mul(prime.ninv), u64::MAX);
            // R^2 mod P : R mod P = (2^64) mod P
            let r_mod_p = ((1u128 << 64) % (prime.p as u128)) as u64;
            let expected_r2 = (((r_mod_p as u128) * (r_mod_p as u128)) % (prime.p as u128)) as u64;
            assert_eq!(prime.r2, expected_r2);
            assert_eq!(prime.to_mont(1), r_mod_p);
            // Racines d'ordre 2^20, 2^27 (10B décimal) et 2^28 (10B binaire) : ω^(N/2) ≡ −1 et ω^N ≡ 1.
            for exp in [20u32, 27, 28] {
                let order = 1usize << exp;
                let w = prime.stage_root(order, false);
                let w_inv = prime.stage_root(order, true);
                assert_eq!(prime.mont_mul(w, w_inv), prime.to_mont(1));
                assert_eq!(prime.pow_mont(w, (order >> 1) as u64), prime.to_mont(prime.p - 1));
                assert_eq!(prime.pow_mont(w, order as u64), prime.to_mont(1));
            }
        }
        // Inverses CRT de Garner : P1 · INV_P1_MOD_P2 ≡ 1 (mod P2), P1·P2 · INV_P1P2_MOD_P3 ≡ 1 (mod P3).
        let p1_m2 = P1.p % P2.p;
        assert_eq!(P2.mont_mul(p1_m2, INV_P1_MOD_P2_MONT), 1);
        assert_eq!(P3.to_mont(P1.p % P3.p), P1_MOD_P3_MONT);
        let p1p2_m3 = (((P1.p % P3.p) as u128 * (P2.p % P3.p) as u128) % (P3.p as u128)) as u64;
        assert_eq!(P3.mont_mul(p1p2_m3, INV_P1P2_MOD_P3_MONT), 1);
        // Décomposition exacte P1·P2 = Q12·10^18 + R12.
        let p1p2 = (P1.p as u128) * (P2.p as u128);
        assert_eq!((Q12 as u128) * BASE_128 + (R12 as u128), p1p2);
    }

    // PERF-RS-16, hors catalogue : exactitude du moteur NTT 3 premiers (base 10^18) et 2 premiers (base 2^32) face
    // à la multiplication scolaire, couvrant : le chemin `SMALL_PARALLEL_MAX`, le chemin incrémental multi-cœurs
    // (`square_*_incremental`, `mul_*_incremental` avec `scale != 0`), les noyaux multi-cœurs directs (`convolve_*_prime`),
    // et le CRT parallèle avec `scale != 0` sur retenues maximales et sur tous les intervalles de `v1 mod P2`/`P3` et `v2 mod P3`.
    #[test]
    fn perf_rs_16_ntt_egale_scolaire_en_decimal_et_binaire_y_compris_parallele_et_retenues_maximales() {
        // Base 10^18 : franchit SCHOOLBOOK_MAX_DEC (64) en séquentiel puis PARALLEL_NTT_FROM (16384) en parallèle.
        for len in [65usize, 130, 8_200] {
            let a: Vec<u64> = (0..len).map(|i| ((i as u64).wrapping_mul(6364136223846793005) + 1) % BASE).collect();
            let b: Vec<u64> = (0..len).map(|i| ((i as u64).wrapping_mul(1442695040888963407) + 7) % BASE).collect();
            if len <= 200 {
                assert_eq!(square_dec_owned(a.clone()), mul_dec_schoolbook(&a, &a), "square_dec len={len}");
                assert_eq!(mul_dec_owned(a.clone(), b.clone()), mul_dec_schoolbook(&a, &b), "mul_dec len={len}");
            } else {
                // Vérifie (10^(18·len) − 1)² = 10^(36·len) − 2·10^(18·len) + 1 : chaque tranche du CRT déborde à fond.
                let all_nines = vec![BASE - 1; len];
                let sq = square_dec_owned(all_nines.clone());
                assert_eq!(sq.len(), 2 * len);
                assert_eq!(sq[0], 1);
                assert!(sq[1..len].iter().all(|&x| x == 0));
                assert_eq!(sq[len], BASE - 2);
                assert!(sq[len + 1..].iter().all(|&x| x == BASE - 1));
                // Vérifie aussi mul_dec_owned + le chemin incrémental multi-cœurs complet (scale3 != 0, chemin 100M..10B).
                assert_eq!(mul_dec_owned(all_nines.clone(), all_nines.clone()), sq);
                assert_eq!(square_dec_incremental(all_nines.clone()), sq);
                assert_eq!(mul_dec_incremental(all_nines.clone(), all_nines), sq);
            }
        }
        // Base 2^32 : séquentiel (97) et parallèle (8200, ntt_len = 32768) avec retenues maximales (2^(32·len) − 1)².
        let a32: Vec<u32> = (0..97u32).map(|i| i.wrapping_mul(2654435761) ^ 0x5a5a_a5a5).collect();
        let b32: Vec<u32> = (0..97u32).map(|i| i.wrapping_mul(2246822519) ^ 0xa5a5_5a5a).collect();
        assert_eq!(square_bin_owned(a32.clone()), mul_bin_schoolbook(&a32, &a32));
        assert_eq!(mul_bin_owned(a32.clone(), b32.clone()), mul_bin_schoolbook(&a32, &b32));

        let all_ones = vec![u32::MAX; 8_200];
        let sq32 = square_bin_owned(all_ones.clone());
        assert_eq!(sq32.len(), 16_400);
        assert_eq!(sq32[0], 1);
        assert!(sq32[1..8_200].iter().all(|&x| x == 0));
        assert_eq!(sq32[8_200], u32::MAX - 1);
        assert!(sq32[8_201..].iter().all(|&x| x == u32::MAX));
        assert_eq!(mul_bin_owned(all_ones.clone(), all_ones.clone()), sq32);
        assert_eq!(square_bin_incremental(all_ones.clone()), sq32);
        assert_eq!(mul_bin_incremental(all_ones.clone(), all_ones), sq32);

        // Couverture directe du CRT parallèle avec `scale != 0` et résidus paresseux [P, 2P) sur les 4 intervalles
        // de `v1 mod P3` (dont `P1 - 1`), les 3 de `v1 mod P2` et les 2 de `v2 mod P3`.
        let ntt_len = 32_768usize;
        let out_len = 20_000usize;
        let special_v1 = [0u64, 1, P3.p - 1, P3.p, P2.p - 1, P2.p, P3.two_p, 3 * P3.p, 2 * P2.p, P1.p - 1];
        let special_v2 = [0u64, 1, P3.p - 1, P3.p, P2.p - 1];
        let mut r1 = vec![0u64; out_len];
        let mut r2 = vec![0u64; out_len];
        let mut raw3 = vec![0u64; out_len];
        let mut want_dec = Vec::with_capacity(out_len + 4);
        let mut carry_ref = 0u128;
        for i in 0..out_len {
            let v1 = special_v1[i % special_v1.len()];
            let v2 = special_v2[i % special_v2.len()];
            // Valeur cible c_i = v1 + v2·P1 + v3·P1·P2 avec v3 varié (0, 1, P3/2, P3 - 1) < P1·P2·P3.
            let v3 = match i % 4 {
                0 => 0u64,
                1 => 1,
                2 => P3.p / 2,
                _ => P3.p - 1,
            };
            let lo = carry_ref + (v1 as u128) + (v2 as u128) * (P1.p as u128) + (v3 as u128) * (R12 as u128);
            let q = lo / BASE_128;
            want_dec.push((lo - q * BASE_128) as u64);
            carry_ref = q + (v3 as u128) * (Q12 as u128);

            let x1 = v1;
            let x2 = (((v1 as u128) + (v2 as u128) * (P1.p as u128)) % (P2.p as u128)) as u64;
            let p1p2_m3 = (((P1.p % P3.p) as u128 * (P2.p % P3.p) as u128) % (P3.p as u128)) as u64;
            let x3 = (((v1 as u128) + (v2 as u128) * (P1.p as u128) + (v3 as u128) * (p1p2_m3 as u128))
                % (P3.p as u128)) as u64;
            r1[i] = x1;
            r2[i] = x2;
            // Encode `raw3 ≡ x3 · N · R⁻¹ (mod P3)` + un multiple paresseux de P3 sur les indices impairs.
            let enc3 = P3.mont_mul(x3, ntt_len as u64);
            raw3[i] = if i & 1 == 1 { enc3 + P3.p } else { enc3 };
        }
        while carry_ref > 0 {
            let q = carry_ref / BASE_128;
            want_dec.push((carry_ref - q * BASE_128) as u64);
            carry_ref = q;
        }
        trim_dec(&mut want_dec);
        crt3_decimal_in_place(&mut r1, &r2, &raw3, P3.inv_n_r2(ntt_len));
        assert_eq!(r1, want_dec, "crt3_decimal_in_place parallèle (scale3 != 0)");

        // Même couverture sur `crt2_binary` parallèle (`scale2 != 0`, résidus paresseux [P2, 2·P2)).
        let mut r1b = vec![0u64; out_len];
        let mut raw2b = vec![0u64; out_len];
        let mut want_bin = Vec::with_capacity(out_len + 4);
        let mut carry_bin = 0u128;
        for i in 0..out_len {
            let v1 = special_v1[i % special_v1.len()];
            let v2 = special_v2[i % special_v2.len()];
            let s = carry_bin + (v1 as u128) + (v2 as u128) * (P1.p as u128);
            want_bin.push(s as u32);
            carry_bin = s >> 32;
            let x2 = (((v1 as u128) + (v2 as u128) * (P1.p as u128)) % (P2.p as u128)) as u64;
            let enc2 = P2.mont_mul(x2, ntt_len as u64);
            r1b[i] = v1;
            raw2b[i] = if i & 1 == 1 { enc2 + P2.p } else { enc2 };
        }
        while carry_bin > 0 {
            want_bin.push(carry_bin as u32);
            carry_bin >>= 32;
        }
        trim_bin(&mut want_bin);
        assert_eq!(crt2_binary(&r1b, &raw2b, P2.inv_n_r2(ntt_len)), want_bin, "crt2_binary parallèle (scale2 != 0)");

        // Exerce aussi directement les noyaux multi-cœurs par premier (`convolve_square_prime`, `convolve_mul_prime`,
        // `parallel_outer_stage`, `parallel_outer_stage_pair`, `extract_scaled`) à ntt_len = 16 384 et 65 536.
        for ntt_len in [PARALLEL_NTT_FROM, 65_536] {
            let half = ntt_len / 2;
            let a_in: Vec<u64> =
                (0..half).map(|i| ((i as u64).wrapping_mul(11400714819323198485) + 3) % BASE).collect();
            let b_in: Vec<u64> = (0..half).map(|i| ((i as u64).wrapping_mul(2862933555777941757) + 5) % BASE).collect();
            for (idx, prime) in [P1, P2, P3].into_iter().enumerate() {
                let want_sq = convolve_square_seq_scaled(&a_in, ntt_len, ntt_len, idx, prime);
                let mut buf = vec![0u64; ntt_len];
                buf[..half].copy_from_slice(&a_in);
                convolve_square_prime(&mut buf, idx, prime);
                assert_eq!(
                    extract_scaled(&buf, ntt_len, prime, ntt_len),
                    want_sq,
                    "square_prime P{} len={ntt_len}",
                    idx + 1
                );

                let want_mul = convolve_mul_seq_scaled(&a_in, &b_in, ntt_len, ntt_len, idx, prime);
                let mut ba = vec![0u64; ntt_len];
                let mut bb = vec![0u64; ntt_len];
                ba[..half].copy_from_slice(&a_in);
                bb[..half].copy_from_slice(&b_in);
                convolve_mul_prime(&mut ba, &mut bb, idx, prime);
                assert_eq!(
                    extract_scaled(&ba, ntt_len, prime, ntt_len),
                    want_mul,
                    "mul_prime P{} len={ntt_len}",
                    idx + 1
                );
            }
        }
    }
}
