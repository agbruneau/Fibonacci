# ADR-NNNN : <titre de la décision>

- **Statut** : Proposé | Accepté | Déprécié | Remplacé par ADR-XXXX
- **Date** : AAAA-MM-JJ
- **Décideurs** : <noms>
- **Source de contexte** : plage de commits, audit ou référence d'incident, le cas échéant

## Contexte

Quel problème technique, quelle limite matérielle ou quel invariant architectural motive cette décision ? Citer les fichiers sources par ancres de symboles (`chemin/fichier.go:Symbole`) plutôt que par numéros de ligne, ainsi que les mesures factuelles pertinentes.

## Décision

Quelle approche est retenue ? Être précis : chemins de fichiers, noms de types/fonctions, contrats modifiés et impact sur le graphe bijectif `internal/arch_test.go` ou les invariants `internal/invariants_test.go`.

## Conséquences

### Positives

- ...

### Compromis et contraintes acceptés

- ...

### Risques et mesures d'atténuation

- ...

## Alternatives considérées

- **Option A** — écartée car ...
- **Option B** — écartée car ...

## Références

- Fichiers d'implémentation :
- Tests / portes mécaniques :
- ADR liés :

<!-- Note de numérotation (révisée 2026-12-31) : la règle « ne jamais réutiliser un
numéro, même pour un ADR supprimé » a été posée le 2026-07-11 (commit 4f4fbb0)
parce que 0010 avait servi à un plan de réécriture annulé
(0010-wave1-rewrite-structural-changes.md, supprimé par la restauration 6da3f3b
du 2026-07-10). Elle n'a pas été tenue : le 2026-09-03 (commit 7106a25) le
numéro 0010 a été réutilisé pour 0010-audit-2026-09-decisions.md, puis 0011
attribué à l'ADR suivant (commit d2aa36a). Deux documents distincts ont donc
porté le numéro 0010 dans l'historique git. Renuméroter l'ADR-0010 courant
casserait ses renvois depuis le CHANGELOG, le README et les ADR 0001/0011 :
décision laissée au mainteneur. Prochain numéro libre : 0020 (révisé 2026-12-31). -->
