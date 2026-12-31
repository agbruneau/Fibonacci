export interface CertVerifyResult {
  ok: boolean;
  status: string;
  error?: string;
  cert_version?: string;
  sequence?: string;
  engine?: string;
  regime?: string;
  n?: string;
  bitlen?: string;
  limbs?: string;
  fibc_sha256?: string;
  boundary_sha256?: string;
  sci?: string;
  sci_precision?: number;
  lucas_bitlen?: string;
  lucas_limbs?: string;
  lucc_sha256?: string;
  lucas_boundary_sha256?: string;
  lucas_sci?: string;
  lucas_identity_ok?: boolean;
  parent_cassini_ok?: boolean;
  step_mod_ok?: boolean;
  challenge_primes_count?: number;
  merkle_chunk_bytes?: string;
  merkle_root_sha256?: string;
  lucas_merkle_root_sha256?: string;
  cert_sha256?: string;
  ed25519_present?: boolean;
  ed25519_verified?: boolean;
  ed25519_pubkey?: string;
  notice?: string;
}

export interface CertDiff {
  field: string;
  left: string;
  right: string;
}

export interface CompareCertsResult {
  ok: boolean;
  match: boolean;
  status: string;
  error?: string;
  sequence?: string;
  n?: string;
  bitlen?: string;
  limbs?: string;
  lucas_bitlen?: string;
  lucas_limbs?: string;
  engine_left?: string;
  engine_right?: string;
  shared_challenge_primes?: number;
  diffs?: CertDiff[];
}

export interface MerkleSibling {
  hash: string;
  side: string;
}

export interface MerkleProof {
  chunk_index: string;
  chunk_len: string;
  total_chunks: string;
  chunk_bytes: string;
  leaf_sha256: string;
  root_sha256: string;
  siblings: MerkleSibling[];
  verified: boolean;
}

export interface FrameVerifyResult {
  ok: boolean;
  status: string;
  error?: string;
  target_kind?: string;
  sequence?: string;
  items?: number;
  n?: string;
  bitlen?: string;
  limbs?: string;
  fibc_sha256?: string;
  boundary_sha256?: string;
  sci?: string;
  lucas_bitlen?: string;
  lucas_limbs?: string;
  lucc_sha256?: string;
  lucas_boundary_sha256?: string;
  lucas_sci?: string;
  lucas_identity_ok?: boolean;
  challenge_primes_count?: number;
  merkle_chunk_bytes?: string;
  merkle_root_sha256?: string;
  lucas_merkle_root_sha256?: string;
  merkle_verified?: boolean;
  merkle_proof?: MerkleProof;
  merkle_proof_omitted_reason?: string;
  bytes_processed?: string;
}

export interface WasmPushAck {
  ok: boolean;
  error?: string;
}

export interface WasmFrameVerifierHandle {
  ok: boolean;
  error?: string;
  pushChunk?: (chunk: Uint8Array) => string;
  finish?: (challengePrimes: number) => string;
  dispose?: () => void;
}

export interface GoWasmRuntime {
  importObject: WebAssembly.Imports;
  run(instance: WebAssembly.Instance): Promise<void>;
}

declare global {
  interface Window {
    Go?: new () => GoWasmRuntime;
    __titancertWasmReady?: boolean;
    verifyCertJSON?: (jsonStr: string, pubkeyHex: string, requireEd25519: boolean) => string;
    compareCertsJSON?: (leftJSON: string, rightJSON: string) => string;
    newFrameVerifier?: (expectedKind: string, merkleChunkBytes: number, expectedRootHex: string) => WasmFrameVerifierHandle;
    verifyMerkleInclusionJSON?: (chunk: Uint8Array, proofJSON: string, expectedRootHex: string) => string;
  }
}
