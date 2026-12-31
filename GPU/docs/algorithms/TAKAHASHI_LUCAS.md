# Récurrence de Takahashi, suite de Lucas et Milestone DAG

> **Opérations par bit intérieur** : **2 élévations au carré** + combinaisons linéaires sans emprunt négatif ($O(1)$ RAM en $\mathcal{R}_3$) [[1]](../REFERENCES.md#ref-1)
> **Pas final unifié (`fib`, `lucas`, `pair`)** : **1 seul produit** en mode `fib` ou `lucas`, **2 produits** en mode simultané `pair` ([ADR-0002](../adr/0002-lucas-lucc-titancert-v12.md))
> **Implantation** : [`internal/fastpath/fastpath.go`](../../internal/fastpath/fastpath.go), [`internal/fastpath/lucas.go`](../../internal/fastpath/lucas.go), [`internal/dag/planner.go`](../../internal/dag/planner.go), [`engines/common/takahashi_titan.hpp`](../../engines/common/takahashi_titan.hpp), [`engines/common/dag_eval.hpp`](../../engines/common/dag_eval.hpp)

## 1. Fondements mathématiques et boucle intérieure à 2 carrés purs

À partir de la matrice $Q$ de Fibonacci [[2]](../REFERENCES.md#ref-2) et de la récurrence de Takahashi [[1]](../REFERENCES.md#ref-1), `FibTitan` maintient la paire $(F(m), F(m+1))$ sur les bits de l'indice parent $k = \lfloor N/2 \rfloor$ après un préfixe glouton en registres `uint64` ($m \le 92$ dans `internal/fastpath` pour que $F(m)$ et $F(m+1)$ tiennent chacun sur 64 bits ; $m \le 93$ dans `takahashi_titan.hpp` où $F(94)$ est initialisé sur 2 limbes).

À chaque bit intérieur de $k$, la formulation de doublage **Takahashi à 2 carrés purs** (nommée `doubleTakahashiV3` / `takahashi_v3_double_pair_huge` dans le code) calcule $A = F(m)^2$ et $B = F(m+1)^2$, puis en déduit $(F(2m), F(2m+1))$ sans aucune multiplication supplémentaire :

$$F(2m+1) = B + A = F(m+1)^2 + F(m)^2$$

$$F(2m) = 2B - 3A - 2(-1)^m = \begin{cases} (2B + 2) - 3A & \text{si } m \text{ est impair,} \\ 2B - (3A + 2) & \text{si } m \text{ est pair.} \end{cases}$$

**Dérivation et absence d'emprunt négatif** : comme $F(m-1) = F(m+1) - F(m)$, l'identité de Cassini $F(m+1)F(m-1) - F(m)^2 = (-1)^m$ implique $F(m)F(m+1) = B - A - (-1)^m$. En substituant dans $F(2m) = F(m)\bigl(2F(m+1) - F(m)\bigr) = 2F(m)F(m+1) - A$, on obtient exactement $F(2m) = 2B - 3A - 2(-1)^m$, toujours positif ou nul sans emprunt négatif pour tout $m \ge 1$. Si le bit courant de $k$ vaut `1`, l'état avance à $\bigl(F(2m+1), F(2m+1) + F(2m)\bigr)$ ; sinon il conserve $\bigl(F(2m), F(2m+1)\bigr)$.

Optimisations implantées dans le moteur natif ([`takahashi_titan.hpp`](../../engines/common/takahashi_titan.hpp), [`toom_ooc.hpp`](../../engines/common/toom_ooc.hpp)) :
- **Libération immédiate des parents** (`takahashi_v3_double_pair_huge_consume`) : $F(m)$ est libéré dès le calcul de $A = F(m)^2$ et $F(m+1)$ dès celui de $B = F(m+1)^2$. En RAM, $F(2m)$ écrase $B$ sur place (`linear_comb_inplace_huge`, puisque $F(2m) \le F(m+1)^2$).
- **Combinaison fusionnée Out-of-Core** (`takahashi_v3_fused_ooc`) : en $\mathcal{R}_3$, $F(2m+1)$ et $F(2m)$ sont produits en une seule passe streaming par fenêtres de `32 MiB` en perforant $A$ et $B$ à la volée (`PUNCH_HOLE`).

**Bornes de registre $\mathcal{R}_0$ et complexité asymptotique** :
- En mode `fib`, $F(93) = 12\,200\,160\,415\,121\,876\,738 < 2^{64} < F(94)$ fixe $\mathcal{R}_0$ à $N \le 93$.
- En modes `lucas` et `pair`, $L(92) = 16\,860\,207\,025\,497\,407\,047 < 2^{64} < L(93)$ (`65` bits, `2` limbes) fixe $\mathcal{R}_0$ à $N \le 92$.
- Les tailles d'opérandes doublant à chaque bit, la série géométrique des $O(\log N)$ étapes donne une complexité binaire totale $\Theta(M(N))$ (environ $\le \frac{7}{6} M(\gamma N)$ dans le modèle FFT avec $\gamma = \log_2 \varphi \approx 0{,}694242$).

## 2. Témoins algébriques internes (Cassini, $M_1/M_2$ et Pell)

Deux familles de témoins modulaires 63 bits verrouillent l'intégrité arithmétique avant même le protocole de défi interactif (`CHALLENGE_ITEM`) :

- **Témoin parent de Cassini modulo $M_1 = 2^{63} - 25$** (`parent_cassini_ok`) : vérifié sur l'état parent au rang $k = \lfloor N/2 \rfloor$ (ainsi qu'avant l'écriture de chaque checkpoint $\mathcal{R}_3$ et à chaque nœud `DOUBLE`/`DOUBLE_ADD1`/`TRIPLE` du DAG) sous la forme équivalente sans sous-indice négatif :
  $$F(k+1)\bigl(F(k+1) - F(k)\bigr) - F(k)^2 \equiv (-1)^k \pmod{M_1}.$$
- **Cohérence modulaire de sortie** (`step_mod_ok` et `lucas_identity_ok`) : calculée en une seule passe durant l'engagement final (`commit_frame_single_pass` / `stream_final_frame` / `checkStepWitnesses`) contre l'oracle $O(\log N)$ modulo $M_1 = 2^{63} - 25$ (`0x7fffffffffffffe7`) et $M_2 = 2^{62} - 57$ (`0x3fffffffffffffc7`), complétée en modes `lucas` et `pair` par l'identité de Pell $L(N)^2 - 5F(N)^2 \equiv 4(-1)^N \pmod{M_1, M_2}$ [[2]](../REFERENCES.md#ref-2), [[3]](../REFERENCES.md#ref-3).

## 3. Pas final unifié à 1 produit (`fib`, `lucas`, `pair`)

À partir de l'état parent $\bigl(F(k), F(k+1)\bigr)$ au rang $k = \lfloor N/2 \rfloor$ ([`takahashi_titan.hpp`](../../engines/common/takahashi_titan.hpp), [`internal/fastpath/fastpath.go`](../../internal/fastpath/fastpath.go), [`internal/fastpath/lucas.go`](../../internal/fastpath/lucas.go)), on prépare d'abord $L(k) = 2F(k+1) - F(k)$ (en une passe fusionnée avec le témoin de Cassini en $\mathcal{R}_3$) :

### Suite de Fibonacci (`--sequence fib`)

- **$N = 2k$ (pair)** : $F(2k) = F(k) \cdot L(k)$ (**`1` produit** ; $F(k+1)$ est libéré avant la multiplication).
- **$N = 2k + 1$ (impair)** : $F(2k+1) = F(k+1) \cdot L(k) - (-1)^k$ (**`1` produit** ; $F(k)$ est libéré avant la multiplication ; soustraction de `1` si $k$ pair, addition de `1` si $k$ impair).
  - *Identité vérifiée* : $F(k+1)\bigl(2F(k+1) - F(k)\bigr) - (-1)^k = F(k+1)^2 + \bigl[F(k+1)^2 - F(k+1)F(k) - (-1)^k\bigr] = F(k+1)^2 + F(k)^2 = F(2k+1)$.

### Suite de Lucas (`--sequence lucas`)

- **$N = 2k$ (pair)** : $L(2k) = L(k)^2 - 2(-1)^k$ (**`1` carré pur** `is_square = true`, permettant de libérer $F(k)$ et $F(k+1)$ avant la multiplication ; le pic disque Out-of-Core reste inférieur ou égal à celui de Fibonacci).
- **$N = 2k + 1$ (impair)** : $L(2k+1) = L(k) \cdot L(k+1) - (-1)^k$ avec **$L(k+1) = 2F(k) + F(k+1)$** (`1` produit après libération immédiate de $F(k)$ et $F(k+1)$ ; puisque $L(k+1) = F(k) + F(k+2) = 2F(k) + F(k+1)$).

### Mode simultané bi-trame (`--sequence pair`)

Évalue $F(N)$ puis $L(N)$ en **`2` produits finaux** en conservant $L(k)$ entre les deux passes (et $L(k+1)$ si $N$ est impair). En régime $\mathcal{R}_3$ Out-of-Core, le planificateur `sysinfo.PlanExecution` comptabilise explicitement la dalle $F(N)$ maintenue vivante durant la passe Lucas ainsi que la taille bi-trame `"FIBC"` + `"LUCC"` dans `ResultBytes`, `PeakDiskBytes` et `EstimatedTBWGiB` (mitigation du risque de dépassement disque en mode `pair`, renvoi `RSK-PGM-11`).

## 4. Planificateur multi-cibles `Milestone DAG` (`internal/dag`)

Pour la sous-commande `fibtitan list <n1,n2,...>` (jusqu'à `MaxTargets = 100 000`), [`internal/dag/planner.go`](../../internal/dag/planner.go) (et son homologue C++ [`engines/common/dag_eval.hpp`](../../engines/common/dag_eval.hpp)) déduplique et trie les cibles, puis construit un DAG topologique selon l'ordre de priorité strict suivant :

| Priorité & opérateur `OpKind` | Condition d'activation | Évaluation arithmétique |
|---|---|---|
| 1. `SMALL` | $n \le 93$ (`SmallThreshold`) | Registres `uint64` directs ($O(1)$) |
| 2. `ADD_DELTA` | Un prédécesseur déjà planifié $p = n - \Delta$ existe avec $1 \le \Delta \le 64$ (`MaxAddDelta`) | $\Delta$ additions linéaires $O(L)$ (**zéro NTT**) |
| 3. `TRIPLE` | $n \equiv 0 \pmod 3$ et $n/3$ appartient déjà au plan (ou aux cibles en C++) | Identité cubique $F(3k) = F(k)\bigl(5F(k)^2 + 3(-1)^k\bigr)$ pour une feuille `fib` C++ ; complétée par $F(3k+1) = F(2k+1)F(k+1) + F(2k)F(k)$ si la paire est requise (`dag_eval.hpp`), ou paire via doublage + 4 produits sans emprunt dans `fastpath.evalTriplePair` ($\mathcal{R}_1$) |
| 4. `DOUBLE` / `DOUBLE_ADD1` | Repli général sur le parent $k = \lfloor n/2 \rfloor$ | Pas final 1 produit si feuille `fib`, sinon pas de doublage Takahashi à 2 carrés purs sur la paire $(F(k), F(k+1))$ |

En mode `list` pour `lucas` ou `pair`, chaque nœud cible conserve sa paire $(F(n), F(n+1))$ afin de dériver $L(n) = 2F(n+1) - F(n)$ en temps linéaire $O(L)$ sans produit supplémentaire. L'analyse de vivacité `computeLiveness` calcule `RefCount`, `PeakLiveNodes` et attache à chaque nœud consommateur la liste exacte `FreeParents` des ancêtres non cibles à libérer immédiatement après usage (aussi bien dans `fastpath.ComputeDAG` en $\mathcal{R}_1$ que dans `engines/common/dag_eval.hpp` côté worker natif, où la voie rapide mono-cible `targets.size() == 1` contourne le stockage de paires en table pour les grands paliers $\mathcal{R}_2/\mathcal{R}_3$).
