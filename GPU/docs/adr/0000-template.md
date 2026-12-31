# ADR-NNNN : <titre de la décision>

- **Statut** : Proposé | Accepté | Déprécié | Remplacé par ADR-XXXX
- **Date** : AAAA-MM-JJ
- **Décideurs** : <noms>
- **Module Go** : `github.com/agbruneau/Fib/GPU` (`go 1.26.1`, `0` dépendance tierce)
- **Références normatives** : <commits, ADRs ou documents liés>

## 1. Contexte et problème

Quel besoin architectural, quelle limite matérielle (VRAM WDDM, NVMe TBW, `seccomp`, portabilité) ou quel contrat inter-modules motive cette décision ? Citer les fichiers sources et mesures factuelles.

## 2. Décision

Quelle approche est retenue ? Préciser les types Go/C++20/CUDA, les invariants du DAG `internal/arch_test.go`, les formats (`FIBC` v1, `LUCC` v1, `TitanCert`, JSONL v4) et les codes de sortie `ARC-07` touchés.

## 3. Conséquences

### Positives

- ...

### Compromis et contraintes acceptés

- ...

### Risques et mesures d'atténuation

- ...

## 4. Options écartées

- **Option A** — écartée car ...
- **Option B** — écartée car ...

## 5. Preuves et vérification

- Fichiers d'implantation :
- Tests / portes mécaniques (`arch_test.go`, `verify_invariants.go`, `verify_docs.go`, `contracts/`) :
