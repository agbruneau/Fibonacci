//! Commande fib : adaptateur mince autour de la bibliothèque fib (PRD § 4, analyse manuelle selon l'ADR-0002).
use fib::{Algo, DECIMAL_NTT_FROM, DecimalTerm, fib, fib_decimal, fib_list};
use num_bigint::BigUint;
use std::{
    env,
    io::{BufWriter, Write},
    process::ExitCode,
    time::Instant,
};

const USAGE: &str = "usage: fib [--algo iterative|matrix|fast|all] [--time] N
       fib --list [--time] N
       fib --help
";
const MAX_TERM: u64 = 10_000_000_000;
const MAX_LIST: u64 = 10_000;
const COMPARISON: [Algo; 3] = [Algo::Fast, Algo::Iterative, Algo::Matrix];
const ONLY_FAST: [Algo; 1] = [Algo::Fast];
const ONLY_ITERATIVE: [Algo; 1] = [Algo::Iterative];
const ONLY_MATRIX: [Algo; 1] = [Algo::Matrix];

/// Code de sortie (2 : erreur d'usage, 3 : discordance) et message, sans le préfixe `fib: `.
struct CliError(u8, String);

fn usage_error(msg: impl Into<String>) -> CliError {
    CliError(2, msg.into())
}

struct Options {
    /// Tranche statique plutôt que `Vec<Algo>` : zéro allocation sur le tas dans `parse`.
    algos: &'static [Algo],
    list: bool,
    time: bool,
    n: u64,
}

/// Applique la grammaire du PRD § 4.
fn parse(args: &[String]) -> Result<Options, CliError> {
    let mut algos: Option<&'static [Algo]> = None;
    let mut list = false;
    let mut time = false;
    // Un seul indice positionnel attendu : un `Option<&str>` évite d'allouer un `Vec` au démarrage.
    let mut index: Option<&str> = None;
    let mut it = args.iter();
    while let Some(a) = it.next() {
        if a == "--algo" || a.starts_with("--algo=") {
            // --algo X : X est l'argument suivant, quel qu'il soit;
            // chaque occurrence doit être valide, la dernière gagne.
            let value = match a.strip_prefix("--algo=") {
                Some(v) => v,
                None => it.next().map(String::as_str).ok_or_else(|| usage_error("--algo demande une valeur"))?,
            };
            algos = Some(if value == "all" {
                &COMPARISON
            } else {
                // L'argument fautif est cité, en ASCII.
                match value
                    .parse::<Algo>()
                    .map_err(|_| usage_error(format!("algorithme inconnu : \"{}\"", value.escape_default())))?
                {
                    Algo::Fast => &ONLY_FAST,
                    Algo::Iterative => &ONLY_ITERATIVE,
                    Algo::Matrix => &ONLY_MATRIX,
                }
            });
        } else if a == "--list" {
            list = true;
        } else if a == "--time" {
            time = true;
        } else if a.starts_with('-') {
            return Err(usage_error(format!("option inconnue : \"{}\"", a.escape_default())));
        } else if index.replace(a.as_str()).is_some() {
            return Err(usage_error("exactement un indice attendu"));
        }
    }
    if list && algos.is_some() {
        return Err(usage_error("--list et --algo s'excluent"));
    }
    let Some(index) = index else { return Err(usage_error("exactement un indice attendu")) };
    // Chiffres ASCII seulement, avant toute conversion : `parse` accepte `+5`.
    if index.is_empty() || !index.bytes().all(|b| b.is_ascii_digit()) {
        return Err(usage_error("indice invalide : chiffres ASCII seulement"));
    }
    let n = index.parse().unwrap_or(u64::MAX); // un débordement de u64 dépasse toute borne
    let bound = if list { MAX_LIST } else { MAX_TERM };
    if n > bound {
        return Err(usage_error(format!("indice hors borne ({bound} au plus)")));
    }
    Ok(Options { algos: algos.unwrap_or(&ONLY_FAST), list, time, n })
}

/// Terme calculé par un algorithme : entier binaire (`BigUint`) ou limbes décimaux 10^18 (`DecimalTerm`).
enum TermValue {
    Big(BigUint),
    Decimal(DecimalTerm),
}

impl PartialEq for TermValue {
    fn eq(&self, other: &Self) -> bool {
        match (self, other) {
            (TermValue::Big(a), TermValue::Big(b)) => a == b,
            (TermValue::Decimal(a), TermValue::Decimal(b)) => a == b,
            (TermValue::Decimal(d), TermValue::Big(b)) | (TermValue::Big(b), TermValue::Decimal(d)) => {
                d.equals_biguint(b)
            }
        }
    }
}

/// Sortie de stdout : lignes texte (usage, liste, petits termes) ou flux décimal direct sans `String` géante.
enum Output {
    Lines(Vec<String>),
    Decimal(DecimalTerm),
}

/// Une ligne « <algo> <durée> ms » par calcul si `measure` est vrai : le chronomètre ne couvre que le calcul,
/// ignore la locale, et n'appelle ni `Instant::now()` ni `format!` lorsque `--time` est absent.
fn timed<T>(measure: bool, name: &str, calc: impl FnOnce() -> T) -> (T, String) {
    if !measure {
        return (calc(), String::new());
    }
    let start = Instant::now();
    let result = calc();
    let ms = start.elapsed().as_secs_f64() * 1000.0;
    (result, format!("{name} {ms:.3} ms\n"))
}

/// Calcul de production de la CLI : bascule vers `DecimalTerm` (base 10^18, NTT 3 premiers) dès `DECIMAL_NTT_FROM`
/// pour `fast` et `matrix`, tout en préservant le calcul propre à chaque algorithme (F2).
fn cli_term(n: u64, algo: Algo) -> TermValue {
    if n >= DECIMAL_NTT_FROM
        && let Some(dec) = fib_decimal(n, algo)
    {
        return TermValue::Decimal(dec);
    }
    TermValue::Big(fib(n, algo))
}

/// Rend la sortie stdout et les lignes de durée; avec `all`, les trois algorithmes doivent concorder.
/// Rien n'est écrit ni formaté dans la fenêtre `--time` : une discordance (F3) laisse stdout vide et sans durée.
fn compute_output(o: &Options, term: impl Fn(u64, Algo) -> TermValue) -> Result<(Output, String), CliError> {
    if o.list {
        let (lines, durations) = timed(o.time, "iterative", || fib_list(o.n));
        return Ok((Output::Lines(lines), durations));
    }
    // Ne conserve que le premier terme et compare chaque suivant immédiatement (pic RAM 2 termes au lieu de 3 sur `all`,
    // sans auto-comparaison `first != first`, tout en exécutant les 3 algorithmes conformément à F3/F6).
    let mut first: Option<TermValue> = None;
    let mut mismatch = false;
    let mut durations = String::new();
    for &algo in o.algos {
        let (val, dur) = timed(o.time, algo.name(), || term(o.n, algo));
        durations.push_str(&dur);
        match &first {
            None => first = Some(val),
            Some(expected) => mismatch |= val != *expected,
        }
    }
    if mismatch {
        return Err(CliError(3, format!("discordance entre les algorithmes pour l'indice {}", o.n)));
    }
    let output = match first.expect("au moins un algorithme") {
        TermValue::Big(val) => Output::Lines(vec![val.to_string()]),
        TermValue::Decimal(dec) => Output::Decimal(dec),
    };
    Ok((output, durations))
}

/// Exécute la CLI avec un fournisseur de terme (`cli_term` pour `main`) et rend la sortie prête à diffuser sur stdout.
fn run_output(args: &[String], term: impl Fn(u64, Algo) -> TermValue) -> Result<(Output, String), CliError> {
    // L'aide l'emporte sur tout le reste, y compris à la place de la valeur de --algo.
    if args.iter().any(|a| a == "--help" || a == "-h") {
        // La sortie ajoute '\n' à chaque ligne : sans trim_end, l'aide finirait par une ligne vide.
        return Ok((Output::Lines(vec![USAGE.trim_end().into()]), String::new()));
    }
    let options = parse(args)?;
    compute_output(&options, term)
}

/// Point d'entrée testable de la CLI : calcule via `run_output`, diffuse sur `stdout` (strictement hors fenêtre
/// `--time`), puis renvoie `(output, err)` afin que `main` puisse oublier `output` avant de sortir.
fn execute<W: Write>(
    args: &[String],
    term: impl Fn(u64, Algo) -> TermValue,
    stdout: W,
) -> Result<(Output, String), CliError> {
    let (output, err) = run_output(args, term)?;
    write_output(stdout, &output);
    Ok((output, err))
}

/// Rend les lignes de stdout et le texte de stderr; `term` calcule un terme `BigUint` (gardé pour PERF-RS-11, 12, 14).
#[cfg(test)]
fn run(args: &[String], term: impl Fn(u64, Algo) -> BigUint) -> Result<(Vec<String>, String), CliError> {
    let (output, err) = run_output(args, |n, algo| TermValue::Big(term(n, algo)))?;
    let lines = match output {
        Output::Lines(lines) => lines,
        Output::Decimal(_) => unreachable!("run ne passe que TermValue::Big"),
    };
    Ok((lines, err))
}

/// Tampon de stdout : les ~10 Mo de `--list 10000` et les 2,09 Go de F(10^10) passent par des écritures de 64 Kio qui
/// réutilisent la même mémoire, plutôt que par un seul texte géant (défauts de page et copie : mesuré 12 % plus lent).
const STDOUT_BUFFER: usize = 1 << 16;

/// Écrit chaque ligne suivie de `\n` par le tampon, puis le vide. `write_all` plutôt que `print!`, et les erreurs sont
/// ignorées : un stdout fermé (hors contrat) ne doit pas faire paniquer.
fn write_lines<W: Write>(w: W, lines: &[String]) {
    let mut out = BufWriter::with_capacity(STDOUT_BUFFER, w);
    for line in lines {
        let _ = out.write_all(line.as_bytes());
        let _ = out.write_all(b"\n");
    }
    let _ = out.flush();
}

/// Écrit `Output` sur `w` : `Lines` par `write_lines`, `Decimal` en streaming direct `&[u8]` par blocs de 64 Kio.
fn write_output<W: Write>(w: W, output: &Output) {
    match output {
        Output::Lines(lines) => write_lines(w, lines),
        Output::Decimal(dec) => {
            let mut out = BufWriter::with_capacity(STDOUT_BUFFER, w);
            let _ = dec.write_to(&mut out);
            let _ = out.write_all(b"\n");
            let _ = out.flush();
        }
    }
}

fn main() -> ExitCode {
    // `args_os` plutôt que `args`, qui paniquerait sur un argument qui n'est pas de l'Unicode valide.
    let args: Vec<String> = env::args_os().skip(1).map(|a| a.to_string_lossy().into_owned()).collect();
    match execute(&args, cli_term, std::io::stdout().lock()) {
        Ok((output, err)) => {
            let _ = std::io::stderr().write_all(err.as_bytes());
            // Le processus se termine : libérer 10 001 chaînes ou ~886 Mio de limbes (F(10^10)) coûterait pour rien.
            std::mem::forget(output);
            ExitCode::SUCCESS
        }
        Err(CliError(code, msg)) => {
            let _ = writeln!(std::io::stderr(), "fib: {msg}");
            ExitCode::from(code)
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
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

    // PERF-RS-8, hors catalogue : garde de l'optimisation « écriture tamponnée de stdout » (ADR-0004). Elle compte les
    // appels à `write` au lieu de chronométrer : un chronomètre serait instable, ce compte est exact. Observé : 162
    // appels avec le tampon de 64 Kio, 1 394 avec `BufWriter::new` (8 Kio), 20 002 sans tampon. La borne ne dérive pas
    // de `STDOUT_BUFFER`, la constante que la garde protège : avec `1 << 4` (16 octets), une borne tirée de la
    // constante grimpe à 1,3 million d'appels et laisse passer le mutant. `MIN_BLOCK` est absolue, la moitié du tampon
    // mesuré (comme `minBlock` de PERF-GO-6) : 320 appels au plus, soit un facteur 2 de marge sur les 162 observés.
    #[test]
    fn perf_rs_8_la_liste_maximale_s_ecrit_par_blocs_du_tampon_sans_perdre_un_octet() {
        const MIN_BLOCK: usize = 32 << 10;
        let lines = fib_list(MAX_LIST);
        let total: usize = lines.iter().map(|l| l.len() + 1).sum();
        let mut spy = Spy::default();
        write_lines(&mut spy, &lines);
        let at_most = total.div_ceil(MIN_BLOCK);
        assert!(spy.writes <= at_most, "{} appels à write, attendu {at_most} au plus", spy.writes);
        assert!(
            spy.bytes == format!("{}\n", lines.join("\n")).as_bytes(),
            "octets écrits différents des lignes jointes"
        );
    }

    fn args(a: &[&str]) -> Vec<String> {
        a.iter().map(|s| s.to_string()).collect()
    }

    // PERF-RS-11 (F3), hors catalogue : garde du code 3, que le contrat ne sait pas provoquer (catalogue § 6). `run`
    // reçoit un terme discordant : le vrai plus 1 pour un algorithme, tour à tour à chacune des trois places. Le test
    // ne recalcule aucun terme. Le type du résultat écarte les lignes de durée (`Err` ne porte que le code et le
    // message), mais pas une durée glissée dans le message : d'où l'absence de `\n` et de ` ms`. Rouge sous
    // `skip(3)`, `any(|_t| false)`, `take(2)`, `CliError(2, …)`, des durées ajoutées au message (une par ligne, ou sur
    // sa ligne) et `fib::fib` en dur dans `compute`; la forme naïve `*t != *t` échoue à clippy (`eq_op`).
    // Survivants connus, laissés à la revue : R7, un `eprint!` des durées avant l'erreur (stderr n'est pas dans le
    // résultat); R8b, `ExitCode::from(code.min(2))` dans `main`; RW, `main` passe une closure qui fait tout par `fast`.
    #[test]
    fn perf_rs_11_si_un_algorithme_differe_des_deux_autres_run_rend_3_sans_duree() {
        for bad in [Algo::Fast, Algo::Iterative, Algo::Matrix] {
            let name = bad.name();
            let result =
                run(&args(&["--time", "--algo", "all", "10"]), |n, algo| fib(n, algo) + u32::from(algo == bad));
            let Err(CliError(code, msg)) = result else {
                panic!("{name} diffère des deux autres : run devait échouer")
            };
            assert_eq!(code, 3, "{name} diffère des deux autres");
            assert!(!msg.is_empty(), "{name} diffère des deux autres : message vide");
            assert!(!msg.contains('\n'), "{name} diffère des deux autres : plusieurs lignes dans le message {msg:?}");
            assert!(!msg.contains(" ms"), "{name} diffère des deux autres : une durée (F6) dans le message {msg:?}");
        }
    }

    // PERF-RS-12 (F2 et F6), hors catalogue : l'algorithme nommé par une ligne de durée est celui qui calcule, un appel
    // chacun et dans l'ordre. Le contrat ne voit que le nom et le format de la ligne (catalogue § 6). Un espion note
    // l'algorithme que `compute` passe à `term` et rend zéro sans calculer, comme PERF-TS-12 et PERF-PY-30 :
    // n = MAX_TERM (la borne F8) ne coûte rien, et stdout ne porte que ce zéro. Mêmes quatre cas que PERF-GO-10,
    // à n = 10 et à n = MAX_TERM. Rouge sous le mutant où un seul algorithme (`--algo iterative` ou `--algo matrix`)
    // est calculé par `fast`, que PERF-RS-11 laisse passer, et sous celui où `compute` passe `Fast` à `term` pour
    // `Matrix` quand n > 10, la ligne gardant son nom (vert à n = 10, rouge à n = MAX_TERM). Survivant connu, laissé à
    // la revue : un aiguillage sur des valeurs de n que la garde ne joue pas, tel que `Matrix` calculé par `Fast` pour
    // 10 < n < MAX_TERM.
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
                let argv = args(&[&["--time"][..], rest, &[&n.to_string()]].concat());
                let shown = argv.join(" ");
                let Ok((lines, durations)) = run(&argv, |_, algo| {
                    calls.borrow_mut().push(algo);
                    BigUint::ZERO
                }) else {
                    panic!("{shown} : run devait réussir")
                };
                let calls = calls.into_inner();
                assert_eq!(calls, expected, "algorithmes calculés pour {shown}");
                let named: Vec<&str> = durations.lines().map(|l| l.split(' ').next().unwrap_or("")).collect();
                let called: Vec<&str> = calls.iter().map(|a| a.name()).collect();
                assert_eq!(named, called, "lignes de durée pour {shown}");
                assert_eq!(lines, ["0"], "stdout pour {shown}");
            }
        }
    }

    /// Rend le temps mural de `run` (ms) et les lignes de durée (nom, ms), lus par l'horloge de `timed`.
    fn timed_run(argv: &[&str], term: impl Fn(u64, Algo) -> BigUint) -> (f64, Vec<(String, f64)>) {
        let owned = args(argv);
        let start = Instant::now();
        let result = run(&owned, term);
        // `run` et `compute` libèrent déjà `Options`, le Vec des termes et les tampons de fib_list dans la fenêtre :
        // seul le Vec<String> rendu par `run` (10 001 chaînes de --list, ~2 ms à libérer) l'est après `wall`.
        let wall = start.elapsed().as_secs_f64() * 1000.0;
        let Ok((_, text)) = result else { panic!("{argv:?} : run devait réussir") };
        let lines = text.lines().map(|l| l.split(' ').collect::<Vec<_>>());
        (wall, lines.map(|f| (f[0].to_string(), f[1].parse().expect("durée en ms"))).collect())
    }

    // PERF-RS-14 (F6), hors catalogue : la durée est mesurée; le contrat ne lit que le format (`0.000 ms` passe). Trois
    // tours de `--time --algo all 10`, un seul algorithme lent par tour : l'espion dort 20 ms, chronomètre son sommeil
    // par `Instant`, l'horloge de `timed`, puis délègue à `fib`. Témoin : ce sommeil chronométré vaut au moins
    // SLEEP / 2 (sinon la garde tourne à vide). Les fenêtres d'horloge (sommeil, `timed`, temps mural de `run`) sont
    // emboîtées sur un fil : la ligne lente, plus l'arrondi de `{:.3}`, vaut au moins le sommeil, et les trois lignes
    // au plus le temps mural de `run`, sans dépendre de la précision du sommeil. Les assertions des trois tours, et le
    // plafond de `--list <MAX_LIST>` (la ligne vaut au plus le temps mural), sont exactes sous toute charge. Le
    // plancher de `--list` ne l'est pas : la ligne vaut au moins le vingtième du temps mural, car fib_list le remplit
    // presque seul, mais ce temps couvre aussi l'analyse des arguments, hors de la fenêtre chronométrée, et une
    // suspension d'environ 19 fois la durée de fib_list hors de cette fenêtre rougirait la garde à tort : il dépend
    // toujours de la charge. Lire le temps mural avant de libérer le Vec de 10 001 chaînes n'y change presque rien :
    // mesuré ~1,3 ms sur une fenêtre de 100 à 134 ms, soit ~1 %. Rouge sous une durée 0.000 ou 1.234, le chronomètre
    // lancé après le calcul, des secondes, des microsecondes, un départ commun (durées cumulées), des durées permutées,
    // fib_list hors du chronomètre, `as_millis` et `subsec_millis`. Survivants connus, laissés à la revue : l'étendue
    // exacte de la fenêtre du chronomètre (englober aussi la mise en forme du terme passerait); une durée qui perd ses
    // secondes entières (`subsec_nanos`), car aucune ligne n'atteint 1 s, et trois sommeils d'une seconde coûteraient
    // 3 s par passe; un facteur 1001 au lieu de 1000, une précision de 0,1 % que l'invariant ne promet pas.
    #[test]
    fn perf_rs_14_la_duree_de_chaque_ligne_est_mesuree() {
        const SLEEP: Duration = Duration::from_millis(20);
        const ROUNDING: f64 = 0.0005;
        for slow in [Algo::Fast, Algo::Iterative, Algo::Matrix] {
            let slept = Cell::new(0.0);
            let (wall, lines) = timed_run(&["--time", "--algo", "all", "10"], |n, algo| {
                if algo == slow {
                    let start = Instant::now();
                    sleep(SLEEP);
                    slept.set(start.elapsed().as_secs_f64() * 1000.0);
                }
                fib(n, algo)
            });
            let (name, slept) = (slow.name(), slept.get());
            assert!(slept >= SLEEP.as_secs_f64() * 1000.0 / 2.0, "{name} lent : sommeil de {slept} ms, garde à vide");
            let shown = lines.iter().find(|(l, _)| l == name).map_or(f64::NAN, |l| l.1);
            assert!(shown + ROUNDING >= slept, "{name} lent : {lines:?} pour {slept} ms de sommeil");
            let sum: f64 = lines.iter().map(|l| l.1).sum();
            assert!(sum <= wall + 3.0 * ROUNDING, "{name} lent : {lines:?} dépasse le temps mural {wall} ms");
        }
        let max = MAX_LIST.to_string();
        let (wall, lines) = timed_run(&["--time", "--list", &max], fib);
        let ms = lines.first().map_or(f64::NAN, |l| l.1);
        assert!(ms + ROUNDING >= wall / 20.0 && ms <= wall + ROUNDING, "--list : {ms} ms sur {wall} ms de temps mural");
    }

    // PERF-RS-18, hors catalogue : le chemin `DecimalTerm` en streaming écrit par blocs de 64 Kio (zéro `String`),
    // produit exactement les mêmes octets ASCII que `fib().to_string()` + `\n` dès `DECIMAL_NTT_FROM` et conserve
    // les repères exacts de F(1 000 000). L'exclusion de la diffusion hors `--time` est gardée par PERF-RS-20.
    #[test]
    fn perf_rs_18_decimal_term_ecrit_en_streaming_par_blocs_de_64_kio_identique_a_fib() {
        const MIN_BLOCK: usize = 32 << 10;
        // Parité octet à octet contre `fib(n, Fast).to_string() + "\n"` dès le seuil `DECIMAL_NTT_FROM`.
        let mut spy_seuil = Spy::default();
        let Ok((out_seuil, _)) = execute(&args(&[&DECIMAL_NTT_FROM.to_string()]), cli_term, &mut spy_seuil) else {
            panic!("execute({DECIMAL_NTT_FROM}) devait réussir");
        };
        assert!(matches!(out_seuil, Output::Decimal(_)), "n = {DECIMAL_NTT_FROM} doit passer par DecimalTerm");
        assert!(
            spy_seuil.bytes == format!("{}\n", fib(DECIMAL_NTT_FROM, Algo::Fast)).as_bytes(),
            "octets diffusés différents de fib({DECIMAL_NTT_FROM}).to_string()"
        );

        // Streaming par blocs de 64 Kio à n = 1 000 000 (208 988 chiffres + '\n').
        let n = 1_000_000u64;
        let mut spy = Spy::default();
        let Ok((output, err)) = execute(&args(&["--time", &n.to_string()]), cli_term, &mut spy) else {
            panic!("execute({n}) devait réussir");
        };
        assert!(matches!(output, Output::Decimal(_)), "n = {n} doit passer par DecimalTerm");
        assert!(err.starts_with("fast ") && err.ends_with(" ms\n"), "ligne de durée invalide : {err:?}");
        let expected_len = 208_988 + 1;
        assert_eq!(spy.bytes.len(), expected_len);
        assert!(spy.bytes[..208_988].iter().all(|b| b.is_ascii_digit()));
        assert_eq!(spy.bytes[0], b'1');
        assert_eq!(*spy.bytes.last().unwrap(), b'\n');
        assert_eq!(&spy.bytes[..20], b"19532821287077577316");
        assert_eq!(&spy.bytes[208_988 - 20..208_988], b"68996526838242546875");
        let at_most = expected_len.div_ceil(MIN_BLOCK);
        assert!(spy.writes <= at_most, "{} appels à write pour DecimalTerm, attendu {at_most} au plus", spy.writes);
    }

    // PERF-RS-19, hors catalogue : concordance et discordance (code 3 sans durée) sur un mélange `DecimalTerm`/`BigUint`
    // (comme `--algo all` au-delà de `DECIMAL_NTT_FROM`), et refus de `MAX_TERM + 1` (10 000 000 001).
    #[test]
    fn perf_rs_19_concordance_discordance_decimal_term_et_borne_10_milliards() {
        // Concordance mixte : Fast/Matrix en DecimalTerm, Iterative en BigUint.
        let Ok((output, _)) = run_output(&args(&["--algo", "all", "100"]), |n, algo| match fib_decimal(n, algo) {
            Some(d) => TermValue::Decimal(d),
            None => TermValue::Big(fib(n, algo)),
        }) else {
            panic!("concordance mixte devait réussir");
        };
        let mut spy = Spy::default();
        write_output(&mut spy, &output);
        assert_eq!(spy.bytes, format!("{}\n", fib(100, Algo::Iterative)).as_bytes());

        // Discordance mixte : tour à tour chacun des trois algorithmes s'écarte d'un rang -> code 3 sans durée.
        for bad in [Algo::Fast, Algo::Iterative, Algo::Matrix] {
            let res = run_output(&args(&["--time", "--algo", "all", "100"]), |n, algo| {
                let target = if algo == bad { n + 1 } else { n };
                match fib_decimal(target, algo) {
                    Some(d) => TermValue::Decimal(d),
                    None => TermValue::Big(fib(target, algo)),
                }
            });
            let Err(CliError(code, msg)) = res else {
                panic!("discordance mixte avec {} devait échouer", bad.name());
            };
            assert_eq!(code, 3);
            assert!(!msg.contains('\n') && !msg.contains(" ms"));
        }

        // Borne 10 000 000 000 acceptée par `parse`, 10 000 000 001 refusée (code 2).
        let ok = parse(&args(&["10000000000"]));
        assert!(ok.is_ok(), "10_000_000_000 doit être accepté");
        let Err(CliError(code, _)) = parse(&args(&["10000000001"])) else {
            panic!("10_000_000_001 devait être refusé");
        };
        assert_eq!(code, 2);
    }

    // PERF-RS-20 (F6), hors catalogue : la fenêtre `--time` de `execute` s'arrête avant la diffusion sur `stdout` :
    // un flux `Write` lent (sommeil de 25 ms) passé directement à `execute` gonfle le temps mural mais PAS la durée
    // rapportée par `--time`. Rouge si `write_output` est déplacé dans `timed`.
    #[test]
    fn perf_rs_20_la_diffusion_streaming_est_hors_fenetre_time() {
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
        let Ok((_, err)) = execute(
            &args(&["--time", "50"]),
            |n, algo| TermValue::Decimal(fib_decimal(n, algo).expect("fast decimal")),
            SlowWriter(Duration::from_millis(25)),
        ) else {
            panic!("execute devait réussir");
        };
        let wall_ms = start.elapsed().as_secs_f64() * 1000.0;
        let calc_ms: f64 = err.split_whitespace().nth(1).and_then(|s| s.parse().ok()).expect("durée");
        assert!(wall_ms >= 15.0, "le flux lent devait dormir dans execute ({wall_ms} ms)");
        assert!(calc_ms < wall_ms / 2.0, "la durée {calc_ms} ms ne doit pas englober l'écriture ({wall_ms} ms)");
    }
}
