# ADR-NNNN : [Titre de la décision]

- **Statut** : Proposé | Accepté | Obsolète | Remplacé par ADR-XXXX
- **Date** : AAAA-MM-JJ
- **Décideurs** : [noms]
- **Module Go** : `github.com/agbruneau/Fib/GPU` (`go 1.26.1`, `0` dépendance tierce, `0` `go.sum`)
- **Références normatives** : [commits, ADR ou documents liés]

## 1. Contexte et problème

Quel besoin architectural, quelle limite matérielle (plafond VRAM WDDM, endurance NVMe TBW, filtre `seccomp`, portabilité OS/architecture) ou quel contrat inter-modules motive cette décision ? Citer les fichiers sources et distinguer explicitement les mesures exécutées (`[MESURÉ]`) des projections analytiques (`[PROJETÉ]`).

## 2. Décision

Quelle approche est retenue ? Préciser les types Go, C++20 et CUDA, l'impact éventuel sur la bijection du graphe de dépendances Go (`11` paquets / `13` arêtes / `4` feuilles pures dans [`internal/arch_test.go`](../../internal/arch_test.go)), les formats binaires ou cryptographiques (`FIBC` v1, `LUCC` v1, `TitanCert`, IPC JSONL v4) ainsi que les codes de sortie CLI (`0`/`2`/`3`/`4`/`5`, réf. `ARC-07`) et codes d'erreur structurés (`ErrCode*`) touchés.

## 3. Conséquences

### Positives

- [Effets bénéfiques vérifiables]

### Compromis et contraintes acceptés

- [Coûts, limites ou contraintes assumés]

### Risques et mesures d'atténuation

- [Risques techniques ou matériels et gardes mécaniques associés]

## 4. Options écartées

- **Option A** — écartée car [raison factuelle].
- **Option B** — écartée car [raison factuelle].

## 5. Preuves et vérification

- **Fichiers d'implantation** : [chemins relatifs]
- **Tests et portes mécaniques** : [`internal/arch_test.go`](../../internal/arch_test.go), [`internal/invariants_test.go`](../../internal/invariants_test.go), [`scripts/check.sh`](../../scripts/check.sh), [`scripts/check.ps1`](../../scripts/check.ps1), [`scripts/verify_invariants.go` (racine)](../../../scripts/verify_invariants.go), [`scripts/verify_docs.go` (racine)](../../../scripts/verify_docs.go), [`contracts/`](../../contracts/)
- **ADR liés** : renvois vers les ADR locaux et le registre transversal [`Docs/adr/README.md`](../../../Docs/adr/README.md)

> **Convention de numérotation** : un ADR accepté est un enregistrement historique immuable ; toute réorientation ultérieure fait l'objet d'un nouvel ADR qui le remplace explicitement, sans jamais réutiliser un numéro existant. Prochain numéro libre : `0003`.
