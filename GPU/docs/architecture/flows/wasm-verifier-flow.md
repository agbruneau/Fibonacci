# Flux du vérificateur public WebAssembly hors-ligne (`titancert-wasm`)

Architecture zéro-serveur de [`cmd/titancert-wasm/verifier.go`](../../../cmd/titancert-wasm/verifier.go) et du portail statique [`web/verifier/`](../../../web/verifier/index.html) (`0` `package.json`, `0` CDN, `0` requête réseau externe, CSP `'self' 'wasm-unsafe-eval'`).

```mermaid
flowchart LR
    U["Navigateur local (fichiers déposés hors-ligne)"] --> K{"Type d'artefact ?"}
    K -- ".cert.json seul" --> V1["VerifyCertJSON (<= 4096 o / <= 6144 o pair) : ExactBitlen Q128, Binet 832b, sci61, Pell, M1/M2, 16..32 résidus, Ed25519"]
    V1 --> R1["Statut honnête : CERT_CONSISTENT_NOT_E2E_PROOF"]
    K -- "2 x .cert.json" --> V2["CompareCertsJSON (CPU vs GPU / local vs Colab, uint64 -> string)"]
    V2 --> R2["MATCH ou liste structurée CertDiff"]
    K -- ".fibc / .lucc / flux pair" --> V3["Boucle File.slice() par tranches de 16 MiB -> FrameVerifier.PushChunk (RAM O(1))"]
    V3 --> V4["FrameVerifier.Finish : SHA-256 complet, BoundarySHA256, Merkle RFC 6962 + merkle_proof, défis CSPRNG frais, Pell"]
    V4 --> R3["Statut complet : VERIFIED_END_TO_END"]
```

---
[← Retour au hub d'architecture](../README.md) · Légende narrative : [`ARCH.md` §7D](../../ARCH.md#7d-protocole-ipc-jsonl-v4-titancert-et-vérificateur-wasm).
