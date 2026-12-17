//! Gardes d'allocation (PERF-RS-9, 10 et 21), hors seams. Crate de test à part : son allocateur de comptage
//! n'agit pas sur `bib.rs`.
use fib::{Algo, fib, fib_term, format_exp_into, stream_fib_range, write_fibc_limbs};
use std::{
    alloc::{GlobalAlloc, Layout, System},
    cell::Cell,
    hint::black_box,
    io::Write,
};

thread_local! {
    static ALLOCS: Cell<usize> = const { Cell::new(0) };
}

struct Counting;

fn count() {
    let _ = ALLOCS.try_with(|n| n.set(n.get() + 1));
}

// SAFETY: chaque méthode délègue telle quelle à `System`.
unsafe impl GlobalAlloc for Counting {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        count();
        // SAFETY: les préconditions de `GlobalAlloc::alloc` sont garanties par l'appelant.
        unsafe { System.alloc(layout) }
    }

    unsafe fn dealloc(&self, ptr: *mut u8, layout: Layout) {
        // SAFETY: `ptr` et `layout` proviennent d'une allocation correspondante de `System`.
        unsafe { System.dealloc(ptr, layout) }
    }

    unsafe fn realloc(&self, ptr: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        count();
        // SAFETY: les préconditions de `GlobalAlloc::realloc` sont garanties par l'appelant.
        unsafe { System.realloc(ptr, layout, new_size) }
    }
}

#[global_allocator]
static ALLOCATOR: Counting = Counting;

fn allocations<T>(f: impl FnOnce() -> T) -> usize {
    let before = ALLOCS.get();
    black_box(f());
    ALLOCS.get() - before
}

/// Puits `Write` sans allocation qui ne compte que les octets reçus.
#[derive(Default)]
struct ByteCounter(usize);

impl Write for ByteCounter {
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        self.0 += buf.len();
        Ok(buf.len())
    }

    fn flush(&mut self) -> std::io::Result<()> {
        Ok(())
    }
}

// PERF-RS-9, hors catalogue : `fib_term(20_000, iterative)` n'alloue que les 2 tampons préalloués (observé : 2),
// et `fib(20_000, iterative)` au plus 8 (observé : 4).
#[test]
fn perf_rs_9_fib_20000_iterative_n_alloue_pas_par_pas() {
    let term_allocs = allocations(|| fib_term(20_000, Algo::Iterative));
    assert!(term_allocs <= 4, "fib_term(20000, iterative) alloue {term_allocs} fois, attendu 4 au plus");

    let big_allocs = allocations(|| fib(20_000, Algo::Iterative));
    assert!(big_allocs <= 8, "fib(20000, iterative) alloue {big_allocs} fois, attendu 8 au plus");
}

// PERF-RS-10, hors catalogue : `stream_fib_range(0, 10_000)` avec diffusion `"FIBC"` v1 directe n'alloue que les
// deux tampons roulants `Vec<u64>` (observé : 2 allocations fixes au lieu de 10 004 avec l'ancienne liste base 10).
#[test]
fn perf_rs_10_stream_fib_range_10000_n_alloue_que_les_deux_tampons_roulants() {
    let mut counter = ByteCounter::default();
    let got = allocations(|| {
        stream_fib_range(0, 10_000, |k, limbs| write_fibc_limbs(k, limbs, &mut counter)).expect("stream FIBC");
    });
    assert!(counter.0 > 10_001 * 24, "flux FIBC trop court : {} octets", counter.0);
    assert!(got <= 4, "stream_fib_range(0, 10000) + FIBC alloue {got} fois, attendu 4 au plus");
}

// PERF-RS-21, hors catalogue :
// - `BinaryTerm::write_fibc` diffuse avec 0 allocation sur le tas;
// - `format_exp_into` en `O(1)` (après échauffement de la table `5^(2^j)`) diffuse avec 0 allocation sur le tas,
//   y compris en streaming sur 10 001 termes;
// - `fast`/`matrix` sous le seuil NTT gardent des allocations maîtrisées.
#[test]
fn perf_rs_21_streaming_fibc_et_exp_zero_allocation_et_allocations_fast_matrix_maitrisees() {
    let term = fib_term(100_000, Algo::Fast);
    let mut counter = ByteCounter::default();
    let fibc_allocs = allocations(|| term.write_fibc(100_000, &mut counter).expect("écriture FIBC"));
    // 24 octets d'en-tête + ceil(69424 / 64) * 8 = 24 + 1085 * 8 = 8704 octets.
    assert_eq!(counter.0, 24 + 1085 * 8);
    assert_eq!(fibc_allocs, 0, "BinaryTerm::write_fibc a alloué {fibc_allocs} fois, attendu 0");

    // Échauffe la table statique `5^(2^j)` une fois hors mesure, puis vérifie 0 allocation par terme sur `format_exp_into`.
    let mut exp_buf = String::with_capacity(64);
    format_exp_into(term.limbs(), 17, &mut exp_buf);
    exp_buf.clear();
    let exp_single_allocs = allocations(|| format_exp_into(term.limbs(), 17, &mut exp_buf));
    assert_eq!(exp_single_allocs, 0, "format_exp_into a alloué {exp_single_allocs} fois, attendu 0");

    // Liste complète 0..=10_000 en `--exp` streaming : uniquement les 2 tampons roulants `a` et `b` (0 alloc par terme).
    let mut exp_bytes = 0usize;
    let exp_stream_allocs = allocations(|| {
        stream_fib_range::<std::convert::Infallible>(0, 10_000, |_, limbs| {
            exp_buf.clear();
            format_exp_into(limbs, 7, &mut exp_buf);
            exp_bytes += exp_buf.len() + 1;
            Ok(())
        })
        .unwrap_or_else(|never| match never {});
    });
    assert!(exp_bytes > 100_000);
    assert!(
        exp_stream_allocs <= 4,
        "stream_fib_range + format_exp_into alloue {exp_stream_allocs} fois, attendu 4 au plus"
    );

    // Sous le seuil NTT : fast(20 000) et matrix(20 000) gardent leurs allocations maîtrisées.
    let fast_allocs = allocations(|| fib(20_000, Algo::Fast));
    let matrix_allocs = allocations(|| fib(20_000, Algo::Matrix));
    assert!(fast_allocs <= 64, "fib(20000, fast) alloue {fast_allocs} fois, attendu 64 au plus");
    assert!(matrix_allocs <= 80, "fib(20000, matrix) alloue {matrix_allocs} fois, attendu 80 au plus");
}
