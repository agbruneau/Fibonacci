# Références architecturales, normatives et scientifiques — Plateforme `Fib`

Bibliographie de haut niveau soutenant l'architecture de solution globale ([`Docs/`](README.md)). Les bibliographies algorithmiques détaillées propres aux moteurs de calcul résident dans [`CPU/docs/REFERENCES.md`](../CPU/docs/REFERENCES.md) et [`GPU/docs/REFERENCES.md`](../GPU/docs/REFERENCES.md).

## Architecture de solution et modélisation

<a id="ref-1"></a>**[1]** S. Shrivastava et N. Srivastav, *Solutions Architect's Handbook : Design agentic AI, cloud-native, and resilient enterprise architectures from strategy to production*, 4e éd., Packt Publishing, novembre 2026, 816 p. ISBN 978-1-80611-413-9.
Cadre directeur du répertoire `Docs/` : responsabilités et NFRs (ch. 1), positionnement déterministe vs GenAI/Agentic AI (ch. 2, 4, 8), principes de conception (ch. 3), architecture hybride et CloudOps (ch. 5), patrons d'architecture et cloud-native (ch. 6–7), 5 piliers Well-Architected (ch. 9–13), ingénierie de plateforme et DevSecOps (ch. 14), gouvernance des données (ch. 15) et structure multi-vues / cycle de vie AI-DLC du *Solution Architecture Document* (ch. 17–18).

<a id="ref-2"></a>**[2]** P. B. Kruchten, « The 4+1 View Model of Architecture », *IEEE Software* 12(6), novembre 1995, p. 42–50. DOI [10.1109/52.469759](https://doi.org/10.1109/52.469759).
Séparation entre vues Logique, Implantation (Développement), Processus, Déploiement et Scénarios (`+1`) articulée dans [`SAD.md` §0.2](SAD.md#02-matrice-des-vues-du-sad-kruchten-41--chapitre-17) et [`architecture/`](architecture/README.md).

<a id="ref-3"></a>**[3]** S. Brown, *The C4 Model for Visualising Software Architecture*, Leanpub / <https://c4model.com/>.
Hiérarchie de représentation Contexte système (C4-1) → Conteneurs (C4-2) → Composants (C4-3) commune à [`Docs/architecture/`](architecture/README.md), [`CPU/docs/architecture/`](../CPU/docs/architecture/README.md) et [`GPU/docs/architecture/`](../GPU/docs/architecture/README.md).

<a id="ref-4"></a>**[4]** M. Nygard, « Documenting Architecture Decisions », Cognitect Blog, novembre 2011. <https://cognitect.com/blog/2011/11/15/documenting-architecture-decisions>.
Format d'enregistrement immuable des *Architecture Decision Records* (ADR) appliqué au registre transversal [`adr/README.md`](adr/README.md) (`ADR-001`..`ADR-010`) et aux `21` ADRs locales numérotées du dépôt (`19` dans [`CPU/docs/adr/README.md`](../CPU/docs/adr/README.md) et `2` dans [`GPU/docs/adr/`](../GPU/docs/adr/)).

## Sécurité, cryptographie et normes Web

<a id="ref-5"></a>**[5]** B. Laurie, A. Langley et E. Kasper, *Certificate Transparency*, IETF RFC 6962, juin 2013. <https://www.rfc-editor.org/rfc/rfc6962>.
Séparation de domaine feuille/nœud des arbres de Merkle en streaming (`16 MiB` par défaut) partagée entre `CPU/`, `GPU/`, `Cockpit/` (`MerkleProofTree`) et `titancert-wasm`.

<a id="ref-6"></a>**[6]** S. Josefsson et I. Liusvaara, *Edwards-Curve Digital Signature Algorithm (EdDSA)*, IETF RFC 8032, janvier 2017. <https://www.rfc-editor.org/rfc/rfc8032>.
Signature Ed25519 déterministe appliquée à `TitanCert v1.1/v1.2` (`FIBTITAN-SIG-V1`) et aux checkpoints signés Out-of-Core (`FIBTITAN-CKPT-SIG-V1`).

<a id="ref-7"></a>**[7]** NIST, *Secure Hash Standard (SHS)*, FIPS PUB 180-4 (SHA-256), août 2015, DOI [10.6028/NIST.FIPS.180-4](https://doi.org/10.6028/NIST.FIPS.180-4) ; NIST FIPS PUB 204 (*ML-DSA*) et FIPS PUB 205 (*SLH-DSA*), août 2024.
Fondement SHA-256 des empreintes `FIBC`/`LUCC`/`TitanCert` et cible d'agilité cryptographique post-quantique ([`QUALITY_PILLARS.md` §2.1](QUALITY_PILLARS.md#21-principes-de-sécurité-appliqués)).

<a id="ref-8"></a>**[8]** OWASP Foundation, *Application Security Verification Standard (ASVS) 4.0.3* & *OWASP Top 10 API Security Risks*, <https://owasp.org/www-project-application-security-verification-standard/>.
Contrôles d'authentification en temps constant, anti-CSRF (`CrossOriginProtection`), confinement de chemins (`*os.Root`), bornes de charge utile et neutralisation CSV CWE-1236 (RFC 4180).

<a id="ref-9"></a>**[9]** W3C, *Web Content Accessibility Guidelines (WCAG) 2.1 / 2.2*, <https://www.w3.org/TR/WCAG21/>.
Exigences de contraste AA/AAA (`> 17:1` en thème `dark`, `21:1` en `high-contrast`), navigation clavier et annonces `aria-live` de `FibCockpit` et du portail WASM.

## Vérification formelle et génie logiciel Go

<a id="ref-10"></a>**[10]** L. Lamport, *Specifying Systems : The TLA+ Language and Tools for Hardware and Software Engineers*, Addison-Wesley, 2002. ISBN 0-321-14306-X.
Cadre de spécification temporelle et de model checking `TLC` (`1.8.0`, sans `-deadlock`) appliqué aux trois modèles concurrents de [`formal/tla/`](../formal/tla/) (`GCController.tla`, `CockpitScheduler.tla`, `ProcessSupervision.tla`).

<a id="ref-11"></a>**[11]** L. de Moura et N. Bjørner, « Z3: An Efficient SMT Solver », *TACAS 2008*, LNCS 4963, Springer, 2008, p. 337–340. DOI [10.1007/978-3-540-78800-3_24](https://doi.org/10.1007/978-3-540-78800-3_24).
Solveur SMT (`Z3 5.4.1`) utilisé en logique de vecteurs de bits `QF_BV` pure dans [`formal/smt/`](../formal/smt/) (`4` spécifications `.smt2`, `55` preuves `unsat`) pour certifier l'arithmétique modulaire 64/192 bits, `ExactBitlen`/`ExactBitlenLucas` et les bornes saturantes mémoire de `Fib`.

<a id="ref-12"></a>**[12]** Bibliographies algorithmiques spécialisées des moteurs :
- **Moteur `CPU/` (*FibCalc v6.0.0*, `23` références)** : [`../CPU/docs/REFERENCES.md`](../CPU/docs/REFERENCES.md) (Schönhage–Strassen, Karatsuba, Cooley–Tukey, Strassen–Winograd, Takahashi, Knuth, Brent–Zimmermann, Bailey 4-step, Montgomery, Garner, Lucas, Shahsavan Go Enterprise 2026).
- **Moteur `GPU/` (*FibTitan*, `14` références)** : [`../GPU/docs/REFERENCES.md`](../GPU/docs/REFERENCES.md) (Takahashi, Knuth, Lucas, Bailey 4-step, Winograd DFT, Montgomery, Garner CRT, Toom–Cook, Bodrato, Brent–Zimmermann, primalité déterministe Sinclair-7).
