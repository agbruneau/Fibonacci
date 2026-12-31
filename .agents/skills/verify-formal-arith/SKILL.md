---
name: verify-formal-arith
description: "Vérifie formellement par Z3 SMT (QF_BV) l'arithmétique modulaire NTT/Montgomery, la reconstruction CRT Garner 192 bits, ExactBitlen/ExactBitlenLucas et les bornes saturantes mémoire dans CPU/."
---

# verify-formal-arith

- **Propriété :** Toutes les constantes modulaires NTT/Montgomery/Garner, les réductions Goldilocks/Solinas/Montgomery, une étape complète de reconstruction CRT Garner 192 bits (`garnerStage1X2Ref`, `garnerCarryPass1ChunkWithCarryRef`, `propagateCarryRange`), les fonctions `ExactBitlen`/`ExactBitlenLucas` sur `[0, MaxSupportedIndex]` et les bornes saturantes mémoire en entier pur `uint64` (`saturatingDouble`, `satAdd`, `satMul`, `saturatingScaleSysBytes`, `computeSafeMemoryLimit`) sont exactes, sans overflow silencieux ni wrap négatif sur toute l'étendue de leurs domaines 64/128/192 bits.
- **Préjudice évité :** Corruption silencieuse d'un produit NTT F(50B)/F(100B) par erreur de retenue Garner ou de réduction modulaire, décalage de ±1 bit sur la taille binaire certifiée par l'oracle, ou basculement négatif / troncature du `GOMEMLIMIT` soft de `GCController` par dépassement `int64`.
- **Outil et version :** `Z3 5.4.1` (`formal/tools.env`, SHA-256 vérifié hors dépôt par `formal/scripts/bootstrap.ps1` / `bootstrap.sh`) + vérificateur AST Go stdlib `formal/smt/gen_smt.go` (`formal/smt/ast_lock.json`, 31 constantes et 18 fonctions verrouillées).

## Périmètre et synchronisation

- **Fichiers et symboles couverts (8 fichiers Go, 31 constantes, 18 fonctions) :**
  - `CPU/internal/arith/ntt_primes.go` :: `nttP1`, `nttEps1`, `nttP2`, `nttEps2`, `nttP3`, `nttEps3`, `nttP3NInv`, `nttP3R2`, `nttP1InvP2`, `nttP12Lo`, `nttP12Hi`, `nttP1ModP3Mont`, `nttP12InvP3Mont`, `nttAddMod`, `nttSubMod`, `nttReduceWord`, `nttMulModP1`, `nttMulModP2`, `nttMulMontP3`, `toMontP3`
  - `CPU/internal/arith/ntt_ref.go` :: `garnerStage1X2Ref`, `garnerCarryPass1ChunkWithCarryRef`
  - `CPU/internal/arith/ntt_3p64.go` :: `propagateCarryRange`
  - `CPU/internal/cert/oracle.go` :: `MaxSupportedIndex`, `log2PhiHi`, `log2PhiLo`, `fracHalfLog2FiveHi`, `fracHalfLog2FiveLo`, `ExactBitlen`, `ExactBitlenLucas`
  - `CPU/internal/fibc/format.go` :: `MaxBitlen`
  - `CPU/internal/fib/types.go` :: `NTTBudgetKneeBytes`, `MaxFibUint64`
  - `CPU/internal/fib/gc_control.go` :: `computeSafeMemoryLimit`, `saturatingScaleSysBytes`, `saturatingDouble`
  - `CPU/internal/fib/budget.go` :: `stateMultiplier`, `fftBufferMultiplier`, `cacheMultiplier`, `cacheMaxBytes`, `overheadLinearMultiplier`, `overheadPoolWarmMultiplier`, `overheadPoolWarmMaxBytes`, `nttStateMultiplier`, `nttFFTMultiplier`, `baselineBytes`, `EstimateMemory`, `satMul`, `satAdd`
  - `formal/smt/gen_smt.go`, `formal/smt/ast_lock.json`, `formal/smt/{ntt_arith,garner_192,oracle_bitlen,memory_sat}.smt2`
- **Commit de synchronisation (`sync_commit`) :** `f17fec444627a1ebeee547152cc8ef0e7582cac9`
- **Contrôle de dérive :**

```powershell
$env:GOTOOLCHAIN = 'local'
go run formal/smt/gen_smt.go --check
git diff f17fec444627a1ebeee547152cc8ef0e7582cac9..HEAD -- CPU/internal/arith/ntt_primes.go CPU/internal/arith/ntt_ref.go CPU/internal/arith/ntt_3p64.go CPU/internal/cert/oracle.go CPU/internal/fibc/format.go CPU/internal/fib/types.go CPU/internal/fib/gc_control.go CPU/internal/fib/budget.go
```

## Exécution

Installer l'outillage épinglé hors dépôt (idempotent), vérifier le verrou AST Go puis exécuter `z3` sur les 4 fichiers `.smt2` (uniquement des lignes `unsat`, `< 10 s` cumulés) :

```powershell
$env:GOTOOLCHAIN = 'local'
powershell -ExecutionPolicy Bypass -File formal\scripts\bootstrap.ps1
go run formal/smt/gen_smt.go --check
$z3 = Join-Path $env:LOCALAPPDATA 'fib-formal-tools\z3\bin\z3.exe'
foreach ($f in 'ntt_arith.smt2','garner_192.smt2','oracle_bitlen.smt2','memory_sat.smt2') {
  $out = @(& $z3 (Join-Path 'formal\smt' $f))
  $lines = @($out | ForEach-Object { "$_".Trim() } | Where-Object { $_ -ne '' })
  if ($LASTEXITCODE -ne 0 -or $lines.Count -eq 0 -or @($lines | Where-Object { $_ -ne 'unsat' }).Count -gt 0) {
    throw "Z3 FAIL on ${f}: $($lines -join ', ')"
  }
}
```

Retourne `0` en succès (4/4 fichiers exclusivement `unsat` — 55 vérifications cumulées, 0 constante morte — et 0 dérive AST) et `!= 0` en échec.

## Bornes et hypothèses

- **Vérifié sous :**
  - `formal/smt/ntt_arith.smt2` (`QF_BV`, 23 `unsat`) : 13 constantes modulaires exactes sur 64/128/192 bits, `nttAddMod` et `nttSubMod` sur `P1/P2/P3`, `nttReduceWord` pour tout `p > 2^63`, décomposition algébrique par témoins linéaires de `nttMulModP1` (Goldilocks), `nttMulModP2` (Solinas), `nttMulMontP3`, `toMontP3` (y compris réduction symbolique universelle `hiProd < P3`) et sortie Montgomery `nttMulMontP3(_, 1)` sans `bvurem` bivarié.
  - `formal/smt/garner_192.smt2` (`QF_BV`, 18 `unsat`, 8/8 constantes actives) : congruences CRT pour `x2`/`x3` (`x1m3`/`v12m3`/`d3` mod `P3`), `garnerStage1X2Ref` (`v12 < P1*P2` et congruences), 4 étages d'accumulation `BV256` de `garnerCarryPass1ChunkWithCarryRef` avec dérivation `s2 <= 3 < 4` et `vHi < 0xffffff0e00000000` par `mul_p12hi` exact, borne canonique `V < P1*P2*P3`, inductivité de la retenue sortante `s2 < 2^64 - 1`, exactitude `BV192` de `propagateCarryRange` et fusion de retenue passe 2.
  - `formal/smt/oracle_bitlen.smt2` (`QF_BV`, 4 `unsat`) : égalité `BV192`, absence d'overflow/underflow, bornes `[1, 2^61]` et monotonie `0 <= f(n+1) - f(n) <= 1` pour `ExactBitlen` (`n` dans `[4, MaxSupportedIndex]`) et `ExactBitlenLucas` (`n` dans `[1, MaxSupportedIndex]`), plus encadrement `ExactBitlen(n) <= ExactBitlenLucas(n) <= ExactBitlen(n) + 2`.
  - `formal/smt/memory_sat.smt2` (`QF_BV` pur, 10 `unsat`, 12/12 constantes actives) : `saturatingDouble`, `satAdd`, `satMul` (universel BV16 + frontières symboliques 64 bits + constantes `budget.go`), cœur entier `EstimateMemory` (dominance des composantes, plafonds et monotonie de régime à travers `NTTBudgetKneeBytes`), `saturatingScaleSysBytes` en arithmétique entière pure `uint64` (`0 <= res <= math.MaxInt64`, égalité exacte `min(3*x, math.MaxInt64)`, non-troncature du masque `& math.MaxInt64` et monotonie globale sur tout `uint64`, zéro `float64`) et dominance/bornes de `computeSafeMemoryLimit`.
- **Hypothèses :**
  - **(H1) Écart diophantien `log2PhiHi:Lo` / `fracHalfLog2FiveHi:Lo` :** Z3 prouve l'exactitude arithmétique par rapport aux constantes 128 bits épinglées dans `CPU/internal/cert/oracle.go` ; la validité exhaustive de ces constantes vis-à-vis de $\log_2(\phi) \in \mathbb{R}$ et $\frac{1}{2}\log_2(5) - 1 \in \mathbb{R}$ sur tout $n \in [1, 2{,}5 \times 10^{18}]$ est prouvée par réduites de fractions continues 1024 bits et théorème des trois distances / Ostrowski dans `CPU/internal/cert/oracle_test.go::TestExactBitlenDiophantineConvergentsProof`.
  - **(H2) Borne de convolution Garner Pass 2 (`CPU/internal/arith/ntt_3p64.go`) :** La preuve `garner_192.smt2` suppose en entrée une somme de convolution reconstruite strictement inférieure à `P1 * P2 * P3`, garantie en exécution par la taille de transformée `nttNext5Smooth` et vérifiée à l'exécution par le contrôle `runLo != 0 || runHi != 0`.
- **Hors portée (chaîne de confiance composée pour les noyaux `.s`) :**
  - Les noyaux assembleur `CPU/internal/arith/ntt_amd64.s`, `CPU/internal/arith/ntt_arm64.s`, `CPU/internal/arith/arith_amd64.s` et `CPU/internal/arith/arith_arm64.s` sont **exclus** de l'encodage Z3. Leur correction repose sur la **chaîne composée** : **(Preuve Z3 exhaustive sur `ntt_ref.go` + `ntt_primes.go`)** + **(Tests de parité différentiels `TestNTTKernelsParity20` et `TestArithKernelsParity` comparant ASM vs PureGo)**.

## Interpréter un échec

1. Si `go run formal/smt/gen_smt.go --check` échoue, le code Go source a divergé de `ast_lock.json` ou d'un bloc `; BEGIN GEN_SMT CONSTANTS` : inspecter le diff Go et resynchroniser le modèle SMT avant de conclure.
2. Si `z3` renvoie `sat` sur une propriété, identifier la clause fautive et vérifier les 5 mutations de référence (`M-SMT-1..5`) :
   - `M-SMT-1` (`CPU/internal/arith/ntt_primes.go::nttAddMod`) : `bw &^ c -> bw` échoue lorsque `a + b >= 2^64` (`c = 1`, `bw = 1`), réinjectant `p` à tort et produisant un résultat hors `[0, p-1]`.
   - `M-SMT-2` (`CPU/internal/arith/ntt_primes.go::nttMulModP1`) : omettre `diff + ((0 - bw2) & nttP1)` retourne `res >= nttP1`.
   - `M-SMT-3` (`CPU/internal/arith/ntt_ref.go::garnerCarryPass1ChunkWithCarryRef`) : omettre `s2 += c` après `bits.Mul64(x3, nttP12Lo)` brise l'égalité `BV256` dès qu'une retenue `c = 1` se propage dans `s2`.
   - `M-SMT-4` (`CPU/internal/cert/oracle.go::ExactBitlen`) : remplacer `w2 - b1` par `w2` produit une erreur de `+1` bit dès que `b1 = 1`.
   - `M-SMT-5` (`CPU/internal/fib/gc_control.go::saturatingScaleSysBytes`) : remplacer `sysBytes > maxThirdInt64` par `sysBytes > maxThirdInt64+1` laisse passer `sysBytes = maxThirdInt64 + 1`, où `((3 * sysBytes) & math.MaxInt64) == 1`, brisant l'exactitude saturante `min(3*x, MaxInt64)` et la monotonie.

```mermaid
stateDiagram-v2
    classDef violation fill:#7f1d1d,stroke:#ef4444,color:#ffffff

    state "ResultatHorsDomaine (res >= p, M-SMT-1)" as HorsDomaine

    [*] --> EntreesValides : "a < p, b < p, p > 2^63"
    EntreesValides --> SommeDebordee : "sum, c := Add64(a, b, 0) [a+b >= 2^64 => c=1]"
    SommeDebordee --> SoustractionSansEmprunt : "diff, bw := Sub64(sum, p, 0) [sum < p => bw=1]"
    SoustractionSansEmprunt --> MasqueFautif : "Mutation M-SMT-1: mask = (0 - bw) & p [ignore c=1]"
    MasqueFautif --> HorsDomaine : "diff + p = (a + b - 2^64) - p + p >= p"

    class HorsDomaine violation
```

| Étape | Action dans le code (`CPU/internal/arith/ntt_primes.go::nttAddMod`) | État après l'étape | Invariant |
| --- | --- | --- | --- |
| 1 | Entrée avec `a = p - 1`, `b = p - 1` (`p > 2^63`) | `a < p`, `b < p`, `a + b = 2p - 2 >= 2^64` | OK |
| 2 | `sum, c := bits.Add64(a, b, 0)` | `c = 1`, `sum = 2p - 2 - 2^64 < p` | OK |
| 3 | `diff, bw := bits.Sub64(sum, p, 0)` | `bw = 1`, `diff = (2p - 2 - 2^64) - p + 2^64 = p - 2` | OK |
| 4 | Sous `M-SMT-1` (`bw &^ c` remplacé par `bw`), ajout de `p` malgré `c = 1` | Résultat `(a + b - p) + p = a + b >= p` | Brisé (`res < p` et `res == (a + b) mod p`) |

3. Corriger la cause racine dans le code Go (sans jamais affaiblir l'assertion SMT pour obtenir `unsat`).

## Mise à jour après changement voulu

1. Après modification voulue d'une constante ou fonction Go couverte, exécuter `go run formal/smt/gen_smt.go --generate` pour régénérer les blocs de constantes dans les `.smt2` et mettre à jour `formal/smt/ast_lock.json`.
2. Adapter l'encodage SMT correspondant dans `formal/smt/*.smt2` si la logique de la fonction a évolué.
3. Rejouer `z3` sur les 4 fichiers (`100 % unsat`, `< 10 s`), vérifier les mutations `M-SMT-1..5` (`sat`), puis avancer `sync_commit`.
