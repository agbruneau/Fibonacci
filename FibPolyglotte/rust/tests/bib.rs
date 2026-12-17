//! Seam 1 : la bibliothèque binaire pure. Les attendus des cas BIB viennent de l'oracle binaire canonique
//! (`contracts/oracle.fibc`, format `"FIBC"` v1) ou de faits mathématiques (bit_len, Cassini).
use fib::{Algo, BinaryTerm, decode_fibc_stream, fib, fib_pair, fib_term, format_exp_limbs, stream_fib_range};
use std::sync::OnceLock;

/// F(0) … F(2000), lus depuis `contracts/oracle.fibc` et mis en cache.
/// Un oracle absent ou invalide fait échouer le test; il ne sert jamais d'attendu par défaut.
fn oracle() -> &'static [BinaryTerm] {
    static TERMS: OnceLock<Vec<BinaryTerm>> = OnceLock::new();
    TERMS.get_or_init(|| {
        let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../contracts/oracle.fibc");
        let raw = std::fs::read(path).expect("oracle illisible : contracts/oracle.fibc");
        let frames = decode_fibc_stream(&mut raw.as_slice()).expect("oracle FIBC invalide");
        assert_eq!(frames.len(), 2001, "oracle invalide : 2 001 termes attendus");
        let mut terms = Vec::with_capacity(2001);
        for (i, (n, term)) in frames.into_iter().enumerate() {
            assert_eq!(n, i as u64, "oracle invalide : indice hors séquence");
            assert_eq!(term.bit_len() == 0, n == 0, "oracle invalide : invariant bitlen==0 ssi n==0");
            terms.push(term);
        }
        assert_eq!(terms[2000].bit_len(), 1388, "oracle invalide : F(2000) compte 1 388 bits");
        terms
    })
}

/// `fib_term(n, algo)` égale l'oracle binaire pour n = 0..=2000.
fn sweep(algo: Algo) {
    for (n, want) in oracle().iter().enumerate() {
        assert_eq!(fib_term(n as u64, algo), *want, "n = {n}");
    }
}

// BIB-01
#[test]
fn bib_01_fib_0_iterative_vaut_0() {
    assert_eq!(fib_term(0, Algo::Iterative), oracle()[0]);
}

// BIB-02
#[test]
fn bib_02_fib_1_iterative_vaut_1() {
    assert_eq!(fib_term(1, Algo::Iterative), oracle()[1]);
}

// BIB-03
#[test]
fn bib_03_fib_2_iterative_vaut_1() {
    assert_eq!(fib_term(2, Algo::Iterative), oracle()[2]);
}

// BIB-04
#[test]
fn bib_04_fib_10_iterative_vaut_55() {
    assert_eq!(fib_term(10, Algo::Iterative), oracle()[10]);
}

// BIB-05
#[test]
fn bib_05_iterative_egale_l_oracle_de_0_a_2000_au_dela_d_int64_et_d_uint64() {
    sweep(Algo::Iterative);
}

// BIB-06
#[test]
fn bib_06_fast_egale_l_oracle_de_0_a_2000() {
    sweep(Algo::Fast);
}

// BIB-07
#[test]
fn bib_07_matrix_egale_l_oracle_de_0_a_2000() {
    sweep(Algo::Matrix);
}

// BIB-08
#[test]
fn bib_08_fib_100000_rend_le_meme_terme_de_69424_bits_pour_les_trois_algorithmes() {
    let terms = Algo::ALL.map(|a| fib_term(100_000, a));
    for (algo, term) in Algo::ALL.into_iter().zip(&terms).skip(1) {
        assert!(*term == terms[0], "{algo:?} rend un autre terme que {:?} pour n = 100000", Algo::ALL[0]);
    }
    assert_eq!(terms[0].bit_len(), 69_424);
    assert_eq!(format_exp_limbs(terms[0].limbs(), 7), "2.597407e+20898");
}

// BIB-09
#[test]
fn bib_09_cassini_a_n_100000_pour_chaque_algorithme() {
    for algo in Algo::ALL {
        let [before, at, after] = [99_999, 100_000, 100_001].map(|n| fib(n, algo));
        assert!(before * after == &at * &at + 1u8, "Cassini échoue pour {algo:?}");
    }
}

fn collect_range(start: u64, end: u64) -> Vec<(u64, BinaryTerm)> {
    let mut out = Vec::new();
    stream_fib_range::<std::convert::Infallible>(start, end, |k, limbs| {
        out.push((k, BinaryTerm::from_limbs(limbs.to_vec())));
        Ok(())
    })
    .unwrap_or_else(|never| match never {});
    out
}

// BIB-10
#[test]
fn bib_10_stream_fib_range_0_0_vaut_0() {
    assert_eq!(collect_range(0, 0), vec![(0, oracle()[0].clone())]);
}

// BIB-11
#[test]
fn bib_11_stream_fib_range_0_1_vaut_0_1() {
    assert_eq!(collect_range(0, 1), vec![(0, oracle()[0].clone()), (1, oracle()[1].clone())]);
}

// BIB-12
#[test]
fn bib_12_stream_fib_range_2000_rend_les_2001_termes_de_l_oracle_dans_l_ordre() {
    let got = collect_range(0, 2000);
    assert_eq!(got.len(), 2001);
    for (i, ((k, term), want)) in got.into_iter().zip(oracle()).enumerate() {
        assert_eq!(k, i as u64);
        assert_eq!(term, *want, "k = {i}");
    }
    // Vérifie aussi un démarrage en milieu de plage (`start > 0` via `fib_pair`).
    let slice = collect_range(123, 2000);
    assert_eq!(slice.len(), 2000 - 123 + 1);
    for (k, term) in slice {
        assert_eq!(term, oracle()[k as usize], "plage 123..2000 à k = {k}");
    }
}

// BIB-13
#[test]
fn bib_13_un_nom_d_algorithme_inconnu_est_refuse() {
    for name in ["all", "bogus", "", "FAST"] {
        assert!(name.parse::<Algo>().is_err(), "{name:?} devrait être refusé");
    }
}

// PERF-RS-1, hors catalogue : garde du streaming binaire `stream_fib_range` (au-delà de l'oracle, contre fast)
// et aller-retour `"FIBC"` v1.
#[test]
fn perf_rs_1_stream_fib_range_5000_egale_fast_et_aller_retour_fibc() {
    let mut encoded = Vec::new();
    stream_fib_range(0, 5000, |k, limbs| {
        assert_eq!(limbs, fib_term(k, Algo::Fast).limbs(), "k = {k}");
        fib::write_fibc_limbs(k, limbs, &mut encoded)
    })
    .expect("encodage FIBC");
    let decoded = decode_fibc_stream(&mut encoded.as_slice()).expect("décodage FIBC");
    assert_eq!(decoded.len(), 5001);
    assert_eq!(decoded[0], (0, BinaryTerm::zero()));
    assert_eq!(decoded[5000], (5000, fib_term(5000, Algo::Fast)));
}

/// algo rend les termes d'iterative aux puissances de 2 jusqu'à 2^14 et à leurs voisins, tous bits à 1 compris.
fn assert_agrees_around_powers_of_2(algo: Algo) {
    for j in 1..=14u32 {
        for n in [(1u64 << j) - 1, 1 << j, (1 << j) + 1] {
            assert_eq!(fib_term(n, algo), fib_term(n, Algo::Iterative), "n = {n}");
        }
    }
}

// PERF-RS-2, hors catalogue : garde de l'optimisation de matrix (dernière étape réduite à F(n), Cassini impair).
#[test]
fn perf_rs_2_matrix_egale_iterative_autour_des_puissances_de_2_jusqu_a_2_puissance_14() {
    assert_agrees_around_powers_of_2(Algo::Matrix);
}

// PERF-RS-3, hors catalogue : garde de l'optimisation de fast (dernière étape réduite à F(n), parité de k).
#[test]
fn perf_rs_3_fast_egale_iterative_autour_des_puissances_de_2_jusqu_a_2_puissance_14() {
    assert_agrees_around_powers_of_2(Algo::Fast);
}

// PERF-RS-22, hors catalogue : parité binaire NTT (`fast` vs `matrix` vs `fib_pair`), identité de Cassini et
// notation exponentielle `O(1)` à `n = 1 000 000` (au-delà de `BINARY_NTT_FROM`).
#[test]
fn perf_rs_22_ntt_binaire_cassini_fib_pair_et_exp_a_1_million() {
    for algo in [Algo::Fast, Algo::Matrix] {
        let [before, at, after] = [999_999u64, 1_000_000, 1_000_001].map(|n| fib(n, algo));
        assert!(before * after == &at * &at + 1u8, "Cassini 1M échoue pour {algo:?}");
    }
    let f = fib_term(1_000_000, Algo::Fast);
    let m = fib_term(1_000_000, Algo::Matrix);
    assert!(f == m, "fast vs matrix à 1M");
    assert_eq!(f.bit_len(), 694_241);
    assert_eq!(format_exp_limbs(f.limbs(), 7), "1.953282e+208987");
    let (p0, p1) = fib_pair(1_000_000);
    assert!(p0 == f);
    assert!(p1 == fib_term(1_000_001, Algo::Fast));
}
