# Récurrence de Takahashi, suite de Lucas et Milestone DAG

> **Opérations par bit intérieur** : **2 élévations au carré** + combinaisons linéaires en streaming (`O(1)` RAM en $\mathcal{R}_3$) [[1]](../REFERENCES.md#ref-1)
> **Pas final unifié (`fib`, `lucas`, `pair`)** : **1 seul produit** en mode `fib` ou `lucas`, **2 produits** en mode simultané `pair` ([`ADR-0002`](../adr/0002-lucas-lucc-titancert-v12.md))

## Fondements mathématiques

À partir des identités de doublage de Fibonacci et de Lucas [[1]](../REFERENCES.md#ref-1), [[2]](../REFERENCES.md#ref-2), [[3]](../REFERENCES.md#ref-3), la boucle intérieure maintient une paire $(F(k), F(k+1))$ (ou $(F(k), L(k))$ sous forme équivalente) en n'exécutant que deux carrés par bit de l'indice $m = \lfloor N/2 \rfloor$ :

- Avec $L(k) = 2F(k+1) - F(k)$ et le signe $(-1)^k$ :
  - $F(2k) = F(k) \cdot L(k) = \frac{(F(k) + L(k))^2 - F(k)^2 - L(k)^2}{2}$ ou, sous la forme à 2 carrés purs (`V3`) de Takahashi, via $F(k)^2$ et $L(k)^2$ :
    - $L(2k) = L(k)^2 - 2(-1)^k$
    - $F(2k+1) = \frac{5F(k)^2 + L(k)^2}{2}$ (ou $4F(k)^2 + F(k-1)^2$ selon la paire suivie)
- À chaque étape de doublage, le worker vérifie simultanément :
  - **Témoin de Cassini modulo $M_1 = 2^{63} - 25$** (`parent_cassini_ok`) : $F(k+1)F(k-1) - F(k)^2 \equiv (-1)^k \pmod{M_1}$ ;
  - **Cohérence modulaire de pas** (`step_mod_ok`) contre `fast_doubling_pair_mod_u64` modulo $M_1 = 2^{63} - 25$ et $M_2 = 2^{62} - 57$.

## Pas final unifié à 1 produit (`fib`, `lucas`, `pair`)

À partir de l'état parent au rang $k = \lfloor N/2 \rfloor$ (`engines/common/takahashi_titan.hpp` et `internal/fastpath/lucas.go`) :

### 1. Suite de Fibonacci (`--sequence fib`)

- $N = 2k$ (pair) : $F(2k) = F(k) \cdot (2F(k+1) - F(k))$ (`1` produit).
- $N = 2k + 1$ (impair) : $F(2k+1)$ évalué en `1` produit final combiné + terme constant $2(-1)^k$.

### 2. Suite de Lucas (`--sequence lucas`)

- $N = 2k$ (pair) : $L(2k) = L(k)^2 - 2(-1)^k$ avec $L(k) = 2F(k+1) - F(k)$ (**`1` carré pur** `is_square = true`, permettant de libérer $F(k)$ et $F(k+1)$ avant la multiplication ; le pic disque Out-of-Core est inférieur ou égal à celui de Fibonacci).
- $N = 2k + 1$ (impair) : $L(2k+1) = L(k) \cdot L(k+1) - (-1)^k$ avec $L(k+1) = F(k) + 2F(k+1)$ (**`1` produit** après libération immédiate de $F(k)$ et $F(k+1)$).

### 3. Mode simultané bi-trame (`--sequence pair`)

Évalue $F(N)$ puis $L(N)$ en **`2` produits finaux** en conservant $L(k)$ entre les deux passes. En régime $\mathcal{R}_3$ Out-of-Core (`RSK-PGM-11`), `sysinfo.PlanExecution` comptabilise explicitement la dalle $F(N)$ maintenue vivante durant la passe Lucas ainsi que la taille bi-trame `"FIBC"` + `"LUCC"` dans `ResultBytes`, `PeakDiskBytes` et `EstimatedTBWGiB`.

## Planificateur multi-cibles `Milestone DAG` (`internal/dag`)

Pour la sous-commande `fibtitan list <n1,n2,...>` (jusqu'à `MaxTargets = 100_000`), [`internal/dag/planner.go`](../../internal/dag/planner.go) déduplique et trie les cibles, puis construit un DAG topologique minimal selon l'ordre de priorité suivant :

| Opérateur `OpKind` | Condition d'activation | Coût arithmétique |
|---|---|---|
| `SMALL` | $n \le 93$ (`SmallThreshold`) | Registres `uint64` directs ($O(1)$) |
| `ADD_DELTA` | Un prédécesseur $n - \Delta$ ($1 \le \Delta \le 64$) appartient déjà au plan | $\Delta$ additions linéaires $O(L)$ (**zéro NTT**) |
| `TRIPLE` | $n \equiv 0 \pmod 3$ et $n/3$ appartient déjà au plan | Identité cubique $F(3k) = 5F(k)^3 + 3(-1)^k F(k)$ |
| `DOUBLE` / `DOUBLE_ADD1` | Repli général sur le parent $\lfloor n/2 \rfloor$ | Un pas de doublage de Takahashi depuis $\lfloor n/2 \rfloor$ |

L'analyse de vivacité `computeLiveness` calcule `RefCount`, `PeakLiveNodes` et attache à chaque nœud consommateur la liste exacte `FreeParents` des ancêtres non-cibles à désallouer immédiatement (en RAM $\mathcal{R}_1$ dans `fastpath.ComputeDAG` comme sur dalles $\mathcal{R}_2/\mathcal{R}_3$ dans `engines/common/dag_eval.hpp`).
