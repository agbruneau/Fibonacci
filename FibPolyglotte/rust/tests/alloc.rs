//! Gardes d'allocation (PERF-RS-9, 10 et 21), hors seams (catalogue § 6). Crate de test à part : son allocateur de
//! comptage n'agit pas sur `bib.rs`.
use fib::{Algo, fib, fib_decimal, fib_list};
use std::{
    alloc::{GlobalAlloc, Layout, System},
    cell::Cell,
    hint::black_box,
    io::Write,
};

thread_local! {
    // Un compteur par fil, car libtest lance les tests en parallèle; initialisation `const`, donc sans allocation.
    static ALLOCS: Cell<usize> = const { Cell::new(0) };
}

/// Délègue à `System` et compte `alloc` et `realloc`. `alloc_zeroed` passe par `alloc`, donc par le compteur.
struct Counting;

fn count() {
    // `try_with` plutôt que `with` : il ne panique pas si le fil détruit déjà ses variables locales.
    let _ = ALLOCS.try_with(|n| n.set(n.get() + 1));
}

// SAFETY : chaque méthode passe ses arguments tels quels à `System`, qui tient le contrat de `GlobalAlloc`.
unsafe impl GlobalAlloc for Counting {
    unsafe fn alloc(&self, layout: Layout) -> *mut u8 {
        count();
        unsafe { System.alloc(layout) }
    }

    unsafe fn dealloc(&self, ptr: *mut u8, layout: Layout) {
        unsafe { System.dealloc(ptr, layout) }
    }

    unsafe fn realloc(&self, ptr: *mut u8, layout: Layout, new_size: usize) -> *mut u8 {
        count();
        unsafe { System.realloc(ptr, layout, new_size) }
    }
}

#[global_allocator]
static ALLOCATOR: Counting = Counting;

/// Les allocations que `f` fait sur ce fil.
fn allocations<T>(f: impl FnOnce() -> T) -> usize {
    let before = ALLOCS.get();
    black_box(f());
    ALLOCS.get() - before
}

/// Plafond de PERF-RS-9. Observé : 4 (deux Vec<u64> préalloués, un Vec<u32> de conversion, le BigUint final),
/// contre 16 avant préallocation; la marge absorbe les variations de la chaîne d'outils.
const ITERATIVE_MAX_ALLOCS: usize = 8;

/// Marge de PERF-RS-10 au-dessus d'une allocation par terme. Observé : 3 de plus (`terms`, `a`, `b` préalloués),
/// contre 28 avant préallocation.
const LIST_SLACK: usize = 8;

/// Puits `Write` sans allocation qui ne compte que les octets reçus (pour garder `DecimalTerm::write_to`).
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

// PERF-RS-9, hors catalogue : garde de l'optimisation d'iterative (limbes u64 préalloués et addition sur place) :
// pas d'allocation par pas ni de réallocation par doublement. Elle compte les allocations au lieu de chronométrer :
// un chronomètre serait instable, ce compte est exact. Observé : 4 (contre 16 avant préallocation, 20 123 avec
// `a = &a + &b`).
#[test]
fn perf_rs_9_fib_20000_iterative_n_alloue_pas_par_pas() {
    let got = allocations(|| fib(20_000, Algo::Iterative));
    assert!(
        got <= ITERATIVE_MAX_ALLOCS,
        "fib(20000, iterative) alloue {got} fois, attendu {ITERATIVE_MAX_ALLOCS} au plus"
    );
}

// PERF-RS-10, hors catalogue : garde de l'optimisation de `fib_list` (`add` sur place + préallocation de `terms`,
// `a` et `b`) : l'addition n'alloue pas et les vecteurs ne grandissent plus par doublement. La chaîne de chaque terme
// est inévitable : une allocation par terme est permise, plus 3 allocations fixes. Observé : 10 004 (10 001 + 3),
// contre 10 029 avant préallocation et 20 249 avec un clone par pas.
#[test]
fn perf_rs_10_fib_list_10000_n_alloue_que_la_chaine_de_chaque_terme() {
    let n = 10_000;
    let max = n as usize + 1 + LIST_SLACK; // F(0) … F(n) : n + 1 termes
    let got = allocations(|| fib_list(n));
    assert!(got <= max, "fib_list({n}) alloue {got} fois, attendu {max} au plus");
}

// PERF-RS-21, hors catalogue : `DecimalTerm::write_to` diffuse ses chiffres ASCII avec zéro allocation sur le tas
// (tampon de pile de 4 608 octets, aucune `String` intermédiaire), et `fast`/`matrix` sous le seuil NTT réutilisent
// leurs tampons sans allocations superflues par bit (observé : 33 pour `fast(20000)`, 43 pour `matrix(20000)`).
#[test]
fn perf_rs_21_streaming_decimal_term_zero_allocation_et_allocations_fast_matrix_maitrisees() {
    let term = fib_decimal(100_000, Algo::Fast).expect("fast decimal");
    let mut counter = ByteCounter::default();
    let stream_allocs = allocations(|| term.write_to(&mut counter).expect("écriture"));
    assert_eq!(counter.0, 20_899, "F(100 000) compte 20 899 chiffres");
    assert_eq!(stream_allocs, 0, "DecimalTerm::write_to a alloué {stream_allocs} fois, attendu 0");

    // Sous le seuil NTT : fast(20 000) (observé 33) et matrix(20 000) (observé 43) gardent un facteur ~2 de marge.
    let fast_allocs = allocations(|| fib(20_000, Algo::Fast));
    let matrix_allocs = allocations(|| fib(20_000, Algo::Matrix));
    assert!(fast_allocs <= 64, "fib(20000, fast) alloue {fast_allocs} fois, attendu 64 au plus");
    assert!(matrix_allocs <= 80, "fib(20000, matrix) alloue {matrix_allocs} fois, attendu 80 au plus");
}
