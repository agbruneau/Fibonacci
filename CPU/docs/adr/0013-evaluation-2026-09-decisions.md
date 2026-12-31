# ADR-0013: Évaluation académique 2026-09-15 — décisions D1 à D8

- **Status**: Accepted (2026-09-23 ; créé *Proposed* le même jour, EVAL-00) *(D8 rendue caduque par [ADR-0019](0019-native-uint64-stateless-rewrite.md) D4)*
- **Date**: 2026-09-23
- **Deciders**: André-Guy Bruneau (mainteneur)
- **Context source**: `docs/audits/evaluation-academique-2026-09-15.md`
  (note 82,2/100, A-, recevable sous réserve de R3) et son plan
  `docs/audits/plan-evaluation-2026-09-15.md` *(archivés dans l'historique Git, voir [`docs/audits/INDEX.md`](../audits/INDEX.md))*,
  tâches `EVAL-00` à `EVAL-25`. Base : `main` à `93af525`.

> **Note `v6.0.0` (`2026-12-30`, [ADR-0019](0019-native-uint64-stateless-rewrite.md) D4)** : le backend optionnel `-tags gmp` / `-algo gmp` (`D8`) a été retiré (et `github.com/ncw/gmp` banni par `TestRepoInvariants/DependencyCeiling`). Les autres décisions (`D1` suppression DTM, `D2` règle de langue bilingue, `D4` plancher de couverture `>= 90,0 %`, attribution `NOTICE`) restent en vigueur ; la borne asymptotique `EVAL-02` ($\Theta(n^{1,585})$) a par ailleurs été dépassée par la FFT négacyclique récursive (`ADR-0015`) puis la NTT `3×64` (`ADR-0017`). Le corps historique ci-dessous est conservé intact.

## Context

L'évaluation note le dépôt contre une grille universitaire de dix critères. Elle
le déclare recevable **sous réserve** : `internal/bigfft` dérive de
`github.com/remyoudompheng/bigfft` (BSD-3-Clause) sans en conserver la notice
(constat P1). Elle relève en outre une borne de complexité fausse à six endroits
(P2), des fonctions inexistantes au CHANGELOG 1.0.0 (P3), des tableaux de
performance sans artefact (P6), un gestionnaire de seuils dynamiques mesuré
neutre et conservé (P7), l'absence de bibliographie et de mesure externe (P8),
et une couverture gardée à 80 % pour 96 % mesurés (P9).

Huit décisions conditionnaient le plan (§ 2). Elles sont tranchées ici.

## Decision

| # | Question | Décision |
|---|---|---|
| D1 | Sort du DTM | **(a)** supprimer le paquet `threshold`, le drapeau `-dynamic-thresholds`, `FIBCALC_DYNAMIC_THRESHOLDS` et la plomberie ; ADR-0001 passe en *Superseded* |
| D2 | Règle de langue | **(b)** amender la règle : narratif (README, CHANGELOG, ADR, `docs/audits/`) en français, référence technique (`docs/*.md`, `docs/algorithms/`, `docs/architecture/`) en anglais ; `docs/ARCH.md` rendu monolingue |
| D3 | CHANGELOG 1.0.0 | **(b)** retirer les quatre lignes réfutées, marquer 0.1.0 et 1.0.0 « préhistoire » |
| D4 | Plancher de couverture | **92 %**, sous réserve du relevé CI Ubuntu |
| D5 | Étiquettes `rewrite/*` | **(a)** supprimer, après sauvegarde ; sur `origin` avec l'accord explicite du mainteneur au moment de l'exécution |
| D6 | *Worktree* `lucid-nightingale-3e810f` | **(a)** retirer si propre et sans commit non fusionné utile ; sinon rapporter et conserver |
| D7 | Version de clôture | **`v5.0.0`** (D1 = a retire un drapeau et une variable d'environnement) |
| D8 | Mesure externe | **(a)** brancher `-algo gmp` sous le tag et mesurer dans le job CI `gmp` |

Tâches écartées, avec leur motif :

- **EVAL-11** — job CI de non-régression : le bruit des *runners* partagés dépasse
  le seuil de 5 %. À revoir si un *runner* dédié devient disponible.
- **EVAL-15** — couverture de `internal/testutil` : aide de test de 51 lignes.
- **EVAL-18** — entrées CHANGELOG `v2.x` / `v3.0.0` : la note en tête de 4.0.0
  dit déjà qu'elles n'existent pas et pourquoi.
- **EVAL-24** — unification des deux sémaphores : aucune mesure de contention.
  À revoir si un profil montre du sur-abonnement.

## Exécution et écarts (2026-09-23)

Toutes les tâches non écartées sont faites, optionnelles comprises (EVAL-20,
EVAL-21, EVAL-22) ; suivi détaillé au § 8 du plan. Écarts à la décision :

- **D4** : plancher fixé à **90 %**, non 92 %. La réserve de D4 a joué : la CI
  Ubuntu mesure 94,0 % (run du 2026-09-21), et 92 % n'aurait laissé que 2 points
  sous la plateforme la plus basse.
- **D5** : étiquettes supprimées **localement** (18, non 15 ; sauvegarde
  `for-each-ref` et `git bundle`). Suppression sur `origin` en attente de
  l'accord explicite du mainteneur.
- **D6** : le *worktree* n'est **pas propre** (une modification non commitée de
  `internal/progress/progress_test.go`, six lignes de commentaires retirées) ; sa
  branche n'a aucun commit hors de `main`. Laissé en place, décision rendue au
  mainteneur.
- **D8 / EVAL-07** : le premier relevé GMP archivé est local (WSL2, même CPU),
  pas un run CI ; le job `gmp` rejoue la même commande à chaque poussée.
- **EVAL-02** : la correction prévue (O(n log n log log n)) était elle-même
  inexacte pour ce code ; la documentation énonce Θ(n^1,585) à constante réduite
  pour une FFT à un seul niveau.
- **EVAL-19** : au-delà d'`ARCH.md`, quinze documents de référence encore en
  français ont été traduits, sans quoi la règle amendée n'aurait pas décrit le
  corpus.

Mesures : suppression du DTM neutre en sec/op, `FastDoubling/1M` −21,9 %
d'allocations (`docs/audits/bench-dtm-removal-2026-09.txt`, historique Git — voir [`INDEX.md`](../audits/INDEX.md)) ;
courbe d'échelle et référence GMP dans `docs/audits/bench-{scale,gmp}-2026-09.txt`.

## Consequences

### Positive

- La condition de recevabilité R3 est levée par EVAL-01.
- Les mesures publiées par ce plan renvoient à un artefact archivé (`docs/audits/`),
  sauf les micro-mesures des seuils d'EVAL-08 (`CALIBRATION.md` § Measurement),
  dont le protocole est décrit mais la sortie non archivée.

### Negative / Trade-offs

- D1 est une rupture d'interface (drapeau et variable retirés), d'où D7.
- D2 fige une documentation bilingue par genre plutôt qu'une langue unique.

### Risks and Mitigations

- Voir le plan, § 5.

## Alternatives Considered

- Options (b) de D1, (a) de D2, (a) de D3 et (b) de D5 à D8 : voir le plan, § 2,
  qui en donne le coût.

## References

- Évaluation : `docs/audits/evaluation-academique-2026-09-15.md` *(historique Git, [`docs/audits/INDEX.md`](../audits/INDEX.md))*
- Plan : `docs/audits/plan-evaluation-2026-09-15.md` *(historique Git, [`docs/audits/INDEX.md`](../audits/INDEX.md))*
- Related ADR(s) : [ADR-0001](0001-dtm-decision.md) (remplacé), [ADR-0012](0012-audit-2026-09-livre-decisions.md) (D4 amendée)
