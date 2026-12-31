# Flux du vérificateur public WebAssembly hors-ligne (`titancert-wasm`)

Architecture zéro-serveur de [`cmd/titancert-wasm/verifier.go`](../../../cmd/titancert-wasm/verifier.go), [`main_wasm.go`](../../../cmd/titancert-wasm/main_wasm.go) et du portail statique `web/verifier/` ([`index.html`](../../../web/verifier/index.html)) — `0` `package.json`, `0` CDN, `0` requête réseau externe, CSP `'self' 'wasm-unsafe-eval'`. Les modules témoins fixes sont $M_1 = 2^{63}-25$ et $M_2 = 2^{62}-57$.

```mermaid
flowchart LR
    U["Navigateur local (fichiers déposés hors-ligne)"] --> K{"Type d'artefact ou de vérification ?"}
    K -- ".cert.json seul" --> V1["VerifyCertJSON (<= 4096 o fib/lucas, <= 6144 o pair) : ExactBitlen Q128, Binet 832b, sci61, Pell, modules témoins M1/M2, 16..32 résidus, Ed25519"]
    V1 --> R1["Statut honnête distinguant cohérence et preuve E2E (SEC-CERT-01) : CERT_CONSISTENT_NOT_E2E_PROOF"]
    K -- "2 × .cert.json" --> V2["CompareCertsJSON (CPU vs GPU / local vs Colab, uint64 sérialisés en string)"]
    V2 --> R2["CERT_COMPARE_MATCH ou CERT_COMPARE_MISMATCH (liste structurée CertDiff)"]
    K -- ".fibc / .lucc / flux pair" --> V3["Boucle File.slice() par tranches de 16 MiB -> NewFrameVerifier + FrameVerifier.PushChunk (RAM O(1))"]
    V3 --> V4["FrameVerifier.Finish(challengePrimes) : ExactBitlen/Lucas Q128, low_limbs, Binet 832b, sci61, SHA-256, BoundarySHA256, Merkle RFC 6962 + merkle_proof, 16..32 défis CSPRNG frais, Pell"]
    V4 --> R3["Statut complet : VERIFIED_END_TO_END"]
    K -- "Tranche + preuve Merkle JSON" --> V5["VerifyMerkleInclusionJSON(chunkData, proofJSON, expectedRootHex)"]
    V5 --> R4["MerkleInclusionResult (inclusion RFC 6962 vérifiée + root_sha256)"]
```

---
[← Retour au hub d'architecture](../README.md) · Légende narrative : [`ARCH.md` §7D](../../ARCH.md#7d-protocole-ipc-jsonl-v4-titancert-et-vérificateur-wasm).
