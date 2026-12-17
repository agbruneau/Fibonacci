//! Commande fib : adaptateur mince autour de la bibliothèque fib (analyse manuelle selon l'ADR-0002).
//! Sortie canonique binaire `"FIBC"` v1 par défaut, notation scientifique `O(1)` (`--exp`/`--format exp`) ou `--format none`.
use fib::{Algo, BinaryTerm, fib_term, format_exp_into, stream_fib_range, write_fibc_limbs};
use std::{
    env,
    hint::black_box,
    io::{self, BufWriter, Write},
    process::ExitCode,
    time::Instant,
};

const USAGE: &str =
    "usage: fib [--algo iterative|matrix|fast|all] [--format bin|exp|none] [--exp] [--precision P] [--time] N
       fib --list [--format bin|exp|none] [--exp] [--precision P] [--time] N|A..B|n1,n2,...
       fib --help
";
const MAX_TERM: u64 = 10_000_000_000;
const MAX_LIST: u64 = 100_000;
const MIN_PRECISION: u8 = 1;
const MAX_PRECISION: u8 = 34;
const DEFAULT_PRECISION: u8 = 7;

const COMPARISON: [Algo; 3] = [Algo::Fast, Algo::Iterative, Algo::Matrix];
const ONLY_FAST: [Algo; 1] = [Algo::Fast];
const ONLY_ITERATIVE: [Algo; 1] = [Algo::Iterative];
const ONLY_MATRIX: [Algo; 1] = [Algo::Matrix];

/// Tampon de stdout de 64 Kio : réutilise la même mémoire pour les listes streaming et les grands termes `"FIBC"`.
const STDOUT_BUFFER: usize = 1 << 16;

/// Code de sortie (1 : erreur I/O stdout, 2 : erreur d'usage, 3 : discordance) et message, sans le préfixe `fib: `.
#[derive(Debug)]
struct CliError(u8, String);

fn usage_error(msg: impl Into<String>) -> CliError {
    CliError(2, msg.into())
}

fn io_write_error(err: io::Error) -> CliError {
    CliError(1, format!("erreur ecriture : \"{}\"", err.to_string().escape_default()))
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
enum Format {
    Bin,
    Exp,
    None,
}

#[derive(Debug, PartialEq, Eq)]
enum Target {
    Single(u64),
    Range(u64, u64),
    Arbitrary(Vec<u64>),
}

#[derive(Debug)]
struct Options {
    algos: &'static [Algo],
    format: Format,
    precision: u8,
    time: bool,
    target: Target,
}

/// Analyse un entier décimal ASCII pur (`^[0-9]+$`), zéros de tête permis (y compris milliers de zéros).
/// Un débordement de `u64` renvoie `u64::MAX`, qui dépasse toute borne de la CLI.
fn parse_ascii_u64(s: &str, label: &str) -> Result<u64, CliError> {
    if s.is_empty() || !s.bytes().all(|b| b.is_ascii_digit()) {
        return Err(usage_error(format!("{label} invalide : chiffres ASCII seulement")));
    }
    let trimmed = s.trim_start_matches('0');
    if trimmed.is_empty() {
        return Ok(0);
    }
    Ok(trimmed.parse().unwrap_or(u64::MAX))
}

fn parse_format(value: &str) -> Result<Format, CliError> {
    match value {
        "bin" => Ok(Format::Bin),
        "exp" => Ok(Format::Exp),
        "none" => Ok(Format::None),
        _ => Err(usage_error(format!("format inconnu : \"{}\"", value.escape_default()))),
    }
}

fn parse_precision(value: &str) -> Result<u8, CliError> {
    let p = parse_ascii_u64(value, "precision")?;
    if p < u64::from(MIN_PRECISION) || p > u64::from(MAX_PRECISION) {
        return Err(usage_error(format!("precision hors borne ({MIN_PRECISION}..={MAX_PRECISION} attendu)")));
    }
    Ok(p as u8)
}

fn parse_list_target(pos: &str) -> Result<Target, CliError> {
    if pos.contains(',') {
        let mut indices = Vec::new();
        let max_count = MAX_LIST as usize + 1;
        for part in pos.split(',') {
            if indices.len() >= max_count {
                return Err(usage_error(format!("trop de termes dans la liste ({max_count} au plus)")));
            }
            let n = parse_ascii_u64(part, "indice")?;
            if n > MAX_TERM {
                return Err(usage_error(format!("indice hors borne ({MAX_TERM} au plus)")));
            }
            indices.push(n);
        }
        return Ok(Target::Arbitrary(indices));
    }

    if let Some((a_str, b_str)) = pos.split_once("..") {
        if b_str.contains("..") {
            return Err(usage_error("plage invalide : un seul separateur \"..\" attendu"));
        }
        let a = parse_ascii_u64(a_str, "indice")?;
        let b = parse_ascii_u64(b_str, "indice")?;
        if a > b {
            return Err(usage_error("plage invalide : debut superieur a la fin"));
        }
        if b > MAX_TERM {
            return Err(usage_error(format!("indice hors borne ({MAX_TERM} au plus)")));
        }
        if b - a > MAX_LIST {
            return Err(usage_error(format!("plage trop longue ({MAX_LIST} d'ecart au plus)")));
        }
        return Ok(Target::Range(a, b));
    }

    let n = parse_ascii_u64(pos, "indice")?;
    if n > MAX_LIST {
        return Err(usage_error(format!("indice hors borne ({MAX_LIST} au plus)")));
    }
    Ok(Target::Range(0, n))
}

/// Analyse manuelle des arguments de la CLI.
fn parse(args: &[String]) -> Result<Options, CliError> {
    let mut algos: Option<&'static [Algo]> = None;
    let mut format = Format::Bin;
    let mut precision = DEFAULT_PRECISION;
    let mut list = false;
    let mut time = false;
    let mut positional: Option<&str> = None;

    let mut it = args.iter();
    while let Some(a) = it.next() {
        if a == "--algo" || a.starts_with("--algo=") {
            let value = match a.strip_prefix("--algo=") {
                Some(v) => v,
                None => it.next().map(String::as_str).ok_or_else(|| usage_error("--algo demande une valeur"))?,
            };
            algos = Some(if value == "all" {
                &COMPARISON
            } else {
                match value
                    .parse::<Algo>()
                    .map_err(|_| usage_error(format!("algorithme inconnu : \"{}\"", value.escape_default())))?
                {
                    Algo::Fast => &ONLY_FAST,
                    Algo::Iterative => &ONLY_ITERATIVE,
                    Algo::Matrix => &ONLY_MATRIX,
                }
            });
        } else if a == "--format" || a.starts_with("--format=") {
            let value = match a.strip_prefix("--format=") {
                Some(v) => v,
                None => it.next().map(String::as_str).ok_or_else(|| usage_error("--format demande une valeur"))?,
            };
            format = parse_format(value)?;
        } else if a == "--exp" {
            format = Format::Exp;
        } else if a == "--precision" || a.starts_with("--precision=") {
            let value = match a.strip_prefix("--precision=") {
                Some(v) => v,
                None => it.next().map(String::as_str).ok_or_else(|| usage_error("--precision demande une valeur"))?,
            };
            precision = parse_precision(value)?;
        } else if a == "--list" {
            list = true;
        } else if a == "--time" {
            time = true;
        } else if a.starts_with('-') {
            return Err(usage_error(format!("option inconnue : \"{}\"", a.escape_default())));
        } else if positional.replace(a.as_str()).is_some() {
            return Err(usage_error("exactement un indice attendu"));
        }
    }

    if list && algos.is_some() {
        return Err(usage_error("--list et --algo s'excluent"));
    }
    let Some(pos) = positional else { return Err(usage_error("exactement un indice attendu")) };
    let target = if list {
        parse_list_target(pos)?
    } else {
        let n = parse_ascii_u64(pos, "indice")?;
        if n > MAX_TERM {
            return Err(usage_error(format!("indice hors borne ({MAX_TERM} au plus)")));
        }
        Target::Single(n)
    };

    Ok(Options { algos: algos.unwrap_or(&ONLY_FAST), format, precision, time, target })
}

/// Une ligne « <algo> <durée> ms\n » si `measure` est vrai (hors locale, zéro coût si `measure` est faux).
fn timed<T>(measure: bool, name: &str, calc: impl FnOnce() -> T) -> (T, String) {
    if !measure {
        return (calc(), String::new());
    }
    let start = Instant::now();
    let result = calc();
    let ms = start.elapsed().as_secs_f64() * 1000.0;
    (result, format!("{name} {ms:.3} ms\n"))
}

/// Écrit un terme unique sur `out` selon `format` et propage toute erreur I/O (`BrokenPipe`, `ENOSPC`, `EIO`).
fn write_single<W: Write>(
    out: &mut BufWriter<W>,
    n: u64,
    term: &BinaryTerm,
    format: Format,
    precision: u8,
) -> io::Result<()> {
    match format {
        Format::Bin => {
            term.write_fibc(n, out)?;
            out.flush()
        }
        Format::Exp => {
            let mut line = String::with_capacity(precision as usize + 24);
            format_exp_into(term.limbs(), precision, &mut line);
            line.push('\n');
            out.write_all(line.as_bytes())?;
            out.flush()
        }
        Format::None => {
            black_box(term.limbs().len());
            Ok(())
        }
    }
}

/// Point d'entrée testable de la CLI : exécute `args`, écrit sur `stdout`, et rend `(terme_a_oublier, stderr)`.
fn execute<W: Write>(
    args: &[String],
    term: impl Fn(u64, Algo) -> BinaryTerm,
    stdout: W,
) -> Result<(Option<BinaryTerm>, String), CliError> {
    // L'aide l'emporte sur tout le reste, y compris à la place d'une valeur d'option.
    if args.iter().any(|a| a == "--help" || a == "-h") {
        let mut out = BufWriter::with_capacity(STDOUT_BUFFER, stdout);
        out.write_all(USAGE.as_bytes()).map_err(io_write_error)?;
        out.flush().map_err(io_write_error)?;
        return Ok((None, String::new()));
    }

    let options = parse(args)?;
    let mut out = BufWriter::with_capacity(STDOUT_BUFFER, stdout);

    match options.target {
        Target::Single(n) => {
            let mut first: Option<BinaryTerm> = None;
            let mut mismatch = false;
            let mut durations = String::new();
            for &algo in options.algos {
                let (val, dur) = timed(options.time, algo.name(), || term(n, algo));
                durations.push_str(&dur);
                match &first {
                    None => first = Some(val),
                    Some(expected) => mismatch |= val != *expected,
                }
            }
            if mismatch {
                return Err(CliError(3, format!("discordance entre les algorithmes pour l'indice {n}")));
            }
            let val = first.expect("au moins un algorithme");
            // Diffusion strictement hors fenêtre `--time` pour un terme unique.
            write_single(&mut out, n, &val, options.format, options.precision).map_err(io_write_error)?;
            Ok((Some(val), durations))
        }
        Target::Range(start, end) => {
            let mut exp_buf = String::with_capacity(options.precision as usize + 24);
            let (res, dur) = timed(options.time, "iterative", || -> io::Result<()> {
                stream_fib_range::<io::Error>(start, end, |k, limbs| {
                    match options.format {
                        Format::Bin => write_fibc_limbs(k, limbs, &mut out)?,
                        Format::Exp => {
                            exp_buf.clear();
                            format_exp_into(limbs, options.precision, &mut exp_buf);
                            exp_buf.push('\n');
                            out.write_all(exp_buf.as_bytes())?;
                        }
                        Format::None => {
                            black_box(limbs.len());
                        }
                    }
                    Ok(())
                })?;
                if options.format != Format::None {
                    out.flush()?;
                }
                Ok(())
            });
            res.map_err(io_write_error)?;
            Ok((None, dur))
        }
        Target::Arbitrary(indices) => {
            let mut exp_buf = String::with_capacity(options.precision as usize + 24);
            let (res, dur) = timed(options.time, "fast", || -> io::Result<()> {
                for k in indices {
                    let val = term(k, Algo::Fast);
                    match options.format {
                        Format::Bin => val.write_fibc(k, &mut out)?,
                        Format::Exp => {
                            exp_buf.clear();
                            format_exp_into(val.limbs(), options.precision, &mut exp_buf);
                            exp_buf.push('\n');
                            out.write_all(exp_buf.as_bytes())?;
                        }
                        Format::None => {
                            black_box(val.limbs().len());
                        }
                    }
                }
                if options.format != Format::None {
                    out.flush()?;
                }
                Ok(())
            });
            res.map_err(io_write_error)?;
            Ok((None, dur))
        }
    }
}

/// Écrit sur `stderr` sans modifier le code de sortie si le descripteur 2 est fermé au lancement (contrat `CLI-V04`).
fn write_stderr_best_effort(bytes: &[u8]) {
    if bytes.is_empty() {
        return;
    }
    if std::io::stderr().write_all(bytes).is_err() {
        // Contrat CLI-V04 : fd 2 fermé (EBADF) au lancement ne doit ni paniquer ni changer le code de sortie.
    }
}

fn main() -> ExitCode {
    // `args_os` plutôt que `args`, qui paniquerait sur un argument non Unicode.
    let args: Vec<String> = env::args_os().skip(1).map(|a| a.to_string_lossy().into_owned()).collect();
    match execute(&args, fib_term, std::io::stdout().lock()) {
        Ok((keep, err)) => {
            write_stderr_best_effort(err.as_bytes());
            // Le processus se termine : éviter de libérer un grand `BinaryTerm` (ex. ~867 Mio à N = 10^10).
            std::mem::forget(keep);
            ExitCode::SUCCESS
        }
        Err(CliError(code, msg)) => {
            write_stderr_best_effort(format!("fib: {msg}\n").as_bytes());
            ExitCode::from(code)
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use fib::decode_fibc_stream;
    use std::cell::{Cell, RefCell};
    use std::{thread::sleep, time::Duration};

    /// Un `Write` qui garde les octets reçus et compte ses appels à `write`.
    #[derive(Default)]
    struct Spy {
        bytes: Vec<u8>,
        writes: usize,
    }

    impl Write for Spy {
        fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
            self.writes += 1;
            self.bytes.extend_from_slice(buf);
            Ok(buf.len())
        }

        fn flush(&mut self) -> std::io::Result<()> {
            Ok(())
        }
    }

    fn args(a: &[&str]) -> Vec<String> {
        a.iter().map(|s| s.to_string()).collect()
    }

    // PERF-RS-8, hors catalogue : la liste binaire `"FIBC"` v1 en streaming s'écrit par blocs de 64 Kio sans perdre
    // un octet, et se décode exactement sur les 10 001 termes.
    #[test]
    fn perf_rs_8_la_liste_binaire_s_ecrit_par_blocs_de_64_kio_sans_perdre_un_octet() {
        const MIN_BLOCK: usize = 32 << 10;
        let mut spy = Spy::default();
        let Ok((_, err)) = execute(&args(&["--list", "10000"]), fib_term, &mut spy) else {
            panic!("execute(--list 10000) devait réussir");
        };
        assert!(err.is_empty());
        let at_most = spy.bytes.len().div_ceil(MIN_BLOCK);
        assert!(spy.writes <= at_most, "{} appels à write, attendu {at_most} au plus", spy.writes);
        let frames = decode_fibc_stream(&mut spy.bytes.as_slice()).expect("flux FIBC valide");
        assert_eq!(frames.len(), 10_001);
        assert_eq!(frames[0], (0, BinaryTerm::zero()));
        assert_eq!(frames[1], (1, BinaryTerm::from_u64(1)));
        assert_eq!(frames[10_000], (10_000, fib_term(10_000, Algo::Fast)));
    }

    // PERF-RS-11 (F3), hors catalogue : garde du code 3 sans durée ni stdout lors d'une discordance `--algo all`.
    #[test]
    fn perf_rs_11_si_un_algorithme_differe_des_deux_autres_execute_rend_3_sans_duree() {
        for bad in [Algo::Fast, Algo::Iterative, Algo::Matrix] {
            let name = bad.name();
            let mut spy = Spy::default();
            let result = execute(
                &args(&["--time", "--algo", "all", "10"]),
                |n, algo| {
                    let mut v = fib_term(n, algo).to_biguint();
                    if algo == bad {
                        v += 1u8;
                    }
                    BinaryTerm::from_biguint(&v)
                },
                &mut spy,
            );
            let Err(CliError(code, msg)) = result else {
                panic!("{name} diffère des deux autres : execute devait échouer");
            };
            assert_eq!(code, 3, "{name} diffère des deux autres");
            assert!(spy.bytes.is_empty(), "{name} : stdout devait rester vide");
            assert!(!msg.is_empty());
            assert!(!msg.contains('\n'));
            assert!(!msg.contains(" ms"));
        }
    }

    // PERF-RS-12 (F2 et F6), hors catalogue : chaque ligne de durée nomme l'algorithme effectivement calculé.
    #[test]
    fn perf_rs_12_chaque_ligne_de_duree_nomme_l_algorithme_calcule() {
        let cases: [(&[&str], &[Algo]); 4] = [
            (&[], &[Algo::Fast]),
            (&["--algo", "iterative"], &[Algo::Iterative]),
            (&["--algo", "matrix"], &[Algo::Matrix]),
            (&["--algo", "all"], &[Algo::Fast, Algo::Iterative, Algo::Matrix]),
        ];
        for n in [10, MAX_TERM] {
            for (rest, expected) in cases {
                let calls = RefCell::new(Vec::new());
                let argv = args(&[&["--time", "--exp"][..], rest, &[&n.to_string()]].concat());
                let shown = argv.join(" ");
                let mut spy = Spy::default();
                let Ok((_, durations)) = execute(
                    &argv,
                    |_, algo| {
                        calls.borrow_mut().push(algo);
                        BinaryTerm::zero()
                    },
                    &mut spy,
                ) else {
                    panic!("{shown} : execute devait réussir");
                };
                let calls = calls.into_inner();
                assert_eq!(calls, expected, "algorithmes calculés pour {shown}");
                let named: Vec<&str> = durations.lines().map(|l| l.split(' ').next().unwrap_or("")).collect();
                let called: Vec<&str> = calls.iter().map(|a| a.name()).collect();
                assert_eq!(named, called, "lignes de durée pour {shown}");
                assert_eq!(spy.bytes, b"0\n", "stdout pour {shown}");
            }
        }
        // `--list` plage rapporte `iterative`, `--list` arbitraire rapporte `fast`.
        let mut s1 = Spy::default();
        let Ok((_, d1)) = execute(&args(&["--time", "--list", "5..8", "--format", "none"]), fib_term, &mut s1) else {
            panic!("plage devait réussir");
        };
        assert!(d1.starts_with("iterative ") && d1.ends_with(" ms\n"));
        assert!(s1.bytes.is_empty());

        let mut s2 = Spy::default();
        let Ok((_, d2)) = execute(&args(&["--time", "--list", "0,10,100", "--exp"]), fib_term, &mut s2) else {
            panic!("liste arbitraire devait réussir");
        };
        assert!(d2.starts_with("fast ") && d2.ends_with(" ms\n"));
        assert_eq!(String::from_utf8(s2.bytes).unwrap(), "0\n5.500000e+01\n3.542248e+20\n");
    }

    /// Rend le temps mural de `execute` (ms) et les lignes de durée `(nom, ms)`.
    fn timed_exec(argv: &[&str], term: impl Fn(u64, Algo) -> BinaryTerm) -> (f64, Vec<(String, f64)>) {
        let owned = args(argv);
        let mut spy = Spy::default();
        let start = Instant::now();
        let result = execute(&owned, term, &mut spy);
        let wall = start.elapsed().as_secs_f64() * 1000.0;
        let Ok((_, text)) = result else { panic!("{argv:?} : execute devait réussir") };
        let lines = text.lines().map(|l| l.split(' ').collect::<Vec<_>>());
        (wall, lines.map(|f| (f[0].to_string(), f[1].parse().expect("durée en ms"))).collect())
    }

    // PERF-RS-14 (F6), hors catalogue : la durée de chaque ligne est réellement mesurée.
    #[test]
    fn perf_rs_14_la_duree_de_chaque_ligne_est_mesuree() {
        const SLEEP: Duration = Duration::from_millis(20);
        const ROUNDING: f64 = 0.0005;
        for slow in [Algo::Fast, Algo::Iterative, Algo::Matrix] {
            let slept = Cell::new(0.0);
            let (wall, lines) = timed_exec(&["--time", "--algo", "all", "10"], |n, algo| {
                if algo == slow {
                    let start = Instant::now();
                    sleep(SLEEP);
                    slept.set(start.elapsed().as_secs_f64() * 1000.0);
                }
                fib_term(n, algo)
            });
            let (name, slept) = (slow.name(), slept.get());
            assert!(slept >= SLEEP.as_secs_f64() * 1000.0 / 2.0, "{name} lent : sommeil de {slept} ms");
            let shown = lines.iter().find(|(l, _)| l == name).map_or(f64::NAN, |l| l.1);
            assert!(shown + ROUNDING >= slept, "{name} lent : {lines:?} pour {slept} ms");
            let sum: f64 = lines.iter().map(|l| l.1).sum();
            assert!(sum <= wall + 3.0 * ROUNDING, "{name} lent : {lines:?} dépasse {wall} ms");
        }
        let (wall, lines) = timed_exec(&["--time", "--list", "20000"], fib_term);
        let ms = lines.first().map_or(f64::NAN, |l| l.1);
        assert!(ms + ROUNDING >= wall / 20.0 && ms <= wall + ROUNDING, "--list : {ms} ms / {wall} ms");
    }

    // PERF-RS-18, hors catalogue : F(1 000 000) en streaming `"FIBC"` v1 par blocs de 64 Kio, en `--exp` et en `--format none`.
    #[test]
    fn perf_rs_18_streaming_fibc_et_exp_sur_grand_terme() {
        const MIN_BLOCK: usize = 32 << 10;
        let n = 1_000_000u64;
        let mut spy = Spy::default();
        let Ok((_, err)) = execute(&args(&["--time", &n.to_string()]), fib_term, &mut spy) else {
            panic!("execute({n}) devait réussir");
        };
        assert!(err.starts_with("fast ") && err.ends_with(" ms\n"));
        let frames = decode_fibc_stream(&mut spy.bytes.as_slice()).expect("FIBC valide");
        assert_eq!(frames.len(), 1);
        assert_eq!(frames[0].0, n);
        assert_eq!(frames[0].1.bit_len(), 694_241);
        let at_most = spy.bytes.len().div_ceil(MIN_BLOCK);
        assert!(spy.writes <= at_most, "{} appels à write, attendu {at_most} au plus", spy.writes);

        let mut spy_exp = Spy::default();
        let Ok((_, _)) = execute(&args(&["--exp", "--precision", "17", &n.to_string()]), fib_term, &mut spy_exp) else {
            panic!("execute(--exp {n}) devait réussir");
        };
        assert_eq!(String::from_utf8(spy_exp.bytes).unwrap(), "1.9532821287077577e+208987\n");

        let mut spy_none = Spy::default();
        let Ok((_, _)) = execute(&args(&["--format", "none", &n.to_string()]), fib_term, &mut spy_none) else {
            panic!("execute(--format none {n}) devait réussir");
        };
        assert!(spy_none.bytes.is_empty());
    }

    // PERF-RS-19, hors catalogue : grammaire complète de `parse` (`--format`, `--exp`, `--precision`, plages,
    // listes arbitraires, précédence, bornes `MAX_TERM`/`MAX_LIST`, erreurs ASCII code 2).
    #[test]
    fn perf_rs_19_grammaire_cli_options_formats_listes_et_bornes() {
        // Précédence dernier gagnant entre `--exp` et `--format`.
        let o1 = parse(&args(&["--exp", "--format", "bin", "10"])).expect("exp puis bin");
        assert_eq!(o1.format, Format::Bin);
        let o2 = parse(&args(&["--format=none", "--exp", "10"])).expect("none puis exp");
        assert_eq!(o2.format, Format::Exp);
        let o3 = parse(&args(&["--precision=1", "--precision", "34", "10"])).expect("precision 34");
        assert_eq!(o3.precision, 34);

        // Bornes terme et liste.
        assert!(parse(&args(&["10000000000"])).is_ok());
        assert_eq!(parse(&args(&["10000000001"])).unwrap_err().0, 2);
        assert!(parse(&args(&["--list", "100000"])).is_ok());
        assert_eq!(parse(&args(&["--list", "100001"])).unwrap_err().0, 2);
        assert_eq!(
            parse(&args(&["--list", "9999900000..10000000000"])).expect("plage max").target,
            Target::Range(9_999_900_000, 10_000_000_000)
        );
        assert_eq!(parse(&args(&["--list", "9999899999..10000000000"])).unwrap_err().0, 2);
        assert_eq!(parse(&args(&["--list", "10..5"])).unwrap_err().0, 2);
        assert_eq!(parse(&args(&["--list", "1..2..3"])).unwrap_err().0, 2);
        assert_eq!(parse(&args(&["--list", "1,,2"])).unwrap_err().0, 2);
        assert_eq!(parse(&args(&["--list", ",1"])).unwrap_err().0, 2);
        assert_eq!(parse(&args(&["--list", "1,"])).unwrap_err().0, 2);
        let max_arb = vec!["0"; MAX_LIST as usize + 1].join(",");
        assert!(
            matches!(parse(&args(&["--list", &max_arb])), Ok(Options { target: Target::Arbitrary(v), .. }) if v.len() == MAX_LIST as usize + 1)
        );
        let too_many_arb = vec!["0"; MAX_LIST as usize + 2].join(",");
        assert_eq!(parse(&args(&["--list", &too_many_arb])).unwrap_err().0, 2);
        assert_eq!(parse(&args(&["--exp=1", "10"])).unwrap_err().0, 2);
        assert_eq!(parse(&args(&["--precision", "0", "10"])).unwrap_err().0, 2);
        assert_eq!(parse(&args(&["--precision", "35", "10"])).unwrap_err().0, 2);
        assert_eq!(parse(&args(&["--format", "dec", "10"])).unwrap_err().0, 2);

        // Aide exacte.
        let mut spy = Spy::default();
        let Ok((_, err)) = execute(&args(&["--precision", "--help"]), fib_term, &mut spy) else {
            panic!("--help devait réussir");
        };
        assert_eq!(spy.bytes, USAGE.as_bytes());
        assert!(err.is_empty());
    }

    // PERF-RS-20 (F6), hors catalogue : la fenêtre `--time` pour un terme unique s'arrête avant la diffusion sur stdout.
    #[test]
    fn perf_rs_20_la_diffusion_streaming_terme_unique_est_hors_fenetre_time() {
        struct SlowWriter(Duration);
        impl Write for SlowWriter {
            fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
                if !self.0.is_zero() {
                    sleep(self.0);
                    self.0 = Duration::ZERO;
                }
                Ok(buf.len())
            }
            fn flush(&mut self) -> std::io::Result<()> {
                Ok(())
            }
        }
        let start = Instant::now();
        let Ok((_, err)) = execute(&args(&["--time", "50"]), fib_term, SlowWriter(Duration::from_millis(25))) else {
            panic!("execute devait réussir");
        };
        let wall_ms = start.elapsed().as_secs_f64() * 1000.0;
        let calc_ms: f64 = err.split_whitespace().nth(1).and_then(|s| s.parse().ok()).expect("durée");
        assert!(wall_ms >= 15.0, "le flux lent devait dormir dans execute ({wall_ms} ms)");
        assert!(calc_ms < wall_ms / 2.0, "la durée {calc_ms} ms ne doit pas englober l'écriture ({wall_ms} ms)");
    }

    // PERF-RS-23 (AUDIT-FIBPOLY-002) : toute erreur I/O sur stdout (BrokenPipe, WriteZero, StorageFull)
    // interrompt immédiatement le calcul/streaming et retourne un code non nul (1) avec message ASCII strict.
    #[test]
    fn perf_rs_23_erreur_ecriture_stdout_interrompt_immediatement_et_rend_code_1_ascii() {
        struct FailAfter {
            limit: usize,
            written: usize,
            calls: usize,
            kind: io::ErrorKind,
            msg: &'static str,
        }
        impl Write for FailAfter {
            fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
                self.calls += 1;
                if self.written >= self.limit {
                    return Err(io::Error::new(self.kind, self.msg));
                }
                let take = (self.limit - self.written).min(buf.len());
                self.written += take;
                if take < buf.len() {
                    return Err(io::Error::new(self.kind, self.msg));
                }
                Ok(take)
            }
            fn flush(&mut self) -> io::Result<()> {
                if self.written >= self.limit {
                    return Err(io::Error::new(self.kind, self.msg));
                }
                Ok(())
            }
        }

        let is_ascii_printable = |s: &str| s.bytes().all(|b| (0x20..=0x7e).contains(&b));

        // 1) Échec immédiat (ENOSPC / WriteZero / BrokenPipe) sur terme unique, aide et listes.
        for (kind, msg) in [
            (io::ErrorKind::BrokenPipe, "tube fermé"),
            (io::ErrorKind::WriteZero, "disque plein (ENOSPC)"),
            (io::ErrorKind::StorageFull, "espace épuisé"),
        ] {
            for argv in [&["10"][..], &["--exp", "10"], &["--help"], &["--list", "10"], &["--list", "0,10"]] {
                let writer = FailAfter { limit: 0, written: 0, calls: 0, kind, msg };
                let Err(CliError(code, err_msg)) = execute(&args(argv), fib_term, writer) else {
                    panic!("{argv:?} ({kind:?}) devait échouer en code 1");
                };
                assert_eq!(code, 1, "{argv:?} ({kind:?})");
                assert!(!err_msg.is_empty() && is_ascii_printable(&err_msg), "stderr non ASCII : {err_msg:?}");
            }
        }

        // 2) BrokenPipe après 64 Kio sur `--list 50000` (bin et exp) : arrêt immédiat sans calculer les 50 000 termes.
        for argv in [&["--list", "50000"][..], &["--list", "--exp", "50000"]] {
            let mut writer = FailAfter {
                limit: STDOUT_BUFFER,
                written: 0,
                calls: 0,
                kind: io::ErrorKind::BrokenPipe,
                msg: "broken pipe",
            };
            let Err(CliError(code, err_msg)) = execute(&args(argv), fib_term, &mut writer) else {
                panic!("{argv:?} devait s'interrompre sur BrokenPipe");
            };
            assert_eq!(code, 1);
            assert!(is_ascii_printable(&err_msg));
            assert!(writer.written <= STDOUT_BUFFER);
            // Au plus 3 appels write : 1er bloc 64 Kio accepté, 2e bloc en BrokenPipe (arrêt immédiat), et 1 flush final dans Drop de BufWriter.
            assert!(
                writer.calls <= 3,
                "{argv:?} a continué à écrire ({} appels) au lieu de s'interrompre dès BrokenPipe",
                writer.calls
            );
        }

        // 3) Liste arbitraire (> 64 Kio) : arrêt dès le premier flush en échec (ne calcule pas les termes restants).
        let calls = Cell::new(0usize);
        let big_arb = vec!["1000"; 1000].join(",");
        let writer = FailAfter { limit: 0, written: 0, calls: 0, kind: io::ErrorKind::BrokenPipe, msg: "broken pipe" };
        let Err(CliError(code, _)) = execute(
            &args(&["--list", &big_arb]),
            |n, algo| {
                calls.set(calls.get() + 1);
                fib_term(n, algo)
            },
            writer,
        ) else {
            panic!("liste arbitraire devait s'interrompre sur BrokenPipe");
        };
        assert_eq!(code, 1);
        assert!(calls.get() < 1000, "la boucle arbitraire a calculé {} termes au lieu de s'arrêter tôt", calls.get());
    }
}
