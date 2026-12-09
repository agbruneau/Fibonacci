#ifndef FIBCUDA_CARRY_CUB_CUH
#define FIBCUDA_CARRY_CUB_CUH

#include <algorithm>
#include <cmath>
#include <cstddef>
#include <cstdint>
#include <ctime>
#include <vector>

#ifdef __CUDACC__
#define FIB_HD_INLINE __host__ __device__ __forceinline__
#else
#define FIB_HD_INLINE inline
#endif

namespace fibcuda {

constexpr uint8_t INIT_SIGNED = 0x24u; // 0b00_10_01_00: identity {-1->-1, 0->0, +1->+1}
constexpr uint8_t INIT_CARRY = 0x01u;  // 0b01: Propagate identity
constexpr uint64_t SIGNED_CARRY_GUARD_WORDS = 6ULL;
constexpr double MAX_ACCEPTED_ROE = 0.40;
constexpr double MAX_ACCEPTED_ABS_VAL = static_cast<double>(1ULL << 52);
constexpr int MIN_CUFFT_BITS_PER_WORD = 10;
constexpr int MAX_ROE_RETRIES = 3;
constexpr uint64_t VRAM_GUARD_BYTES = 1073741824ULL; // 1 GiB

// Associative non-commutative operator for signed carry resolution {-1, 0, +1}.
// left covers lower indices, right covers higher index: composition is right(left(c)).
struct SignedCarryOp {
    FIB_HD_INLINE
    uint8_t operator()(uint8_t left, uint8_t right) const {
        uint8_t o0 = (right >> (2u * ( left       & 3u))) & 3u;
        uint8_t o1 = (right >> (2u * ((left >> 2) & 3u))) & 3u;
        uint8_t o2 = (right >> (2u * ((left >> 4) & 3u))) & 3u;
        return static_cast<uint8_t>(o0 | (o1 << 2) | (o2 << 4));
    }
};

// Associative non-commutative (G, P) carry operator: bit 0 = P, bit 1 = G.
struct CarryOp {
    FIB_HD_INLINE
    uint8_t operator()(uint8_t left, uint8_t right) const {
        uint8_t lg = (left  >> 1) & 1u;
        uint8_t lp =  left        & 1u;
        uint8_t rg = (right >> 1) & 1u;
        uint8_t rp =  right       & 1u;
        uint8_t g  = rg | (rp & lg);
        uint8_t p  = rp & lp;
        return static_cast<uint8_t>((g << 1) | p);
    }
};

FIB_HD_INLINE int64_t floor_rshift64(int64_t x, unsigned int shift) {
    if (shift >= 64u) {
        return (x < 0) ? -1LL : 0LL;
    }
    return x >> shift;
}

FIB_HD_INLINE uint8_t encode_signed_carry_op(int64_t e_i, int b) {
    auto code_of = [&](int c_in) -> uint8_t {
        int64_t s = e_i + static_cast<int64_t>(c_in);
        int64_t carry = floor_rshift64(s, static_cast<unsigned int>(b));
        return static_cast<uint8_t>(carry + 1LL);
    };
    uint8_t c_neg = code_of(-1);
    uint8_t c_zer = code_of(0);
    uint8_t c_pos = code_of(1);
    return static_cast<uint8_t>(c_neg | (c_zer << 2) | (c_pos << 4));
}

// Normative bits-per-word table b(N_fft) from PRD 3.3.
inline int cufft_nominal_bits_per_word(uint64_t n_fft) {
    if (n_fft <= (1ULL << 18)) {
        return 18;
    }
    if (n_fft <= (1ULL << 22)) {
        return 17;
    }
    if (n_fft <= (1ULL << 26)) {
        return 16;
    }
    if (n_fft <= (1ULL << 29)) {
        return 15;
    }
    if (n_fft <= (1ULL << 30)) {
        return 14;
    }
    return 13;
}

// L = ceil((B_x + 1) / b), with L = 1 when B_x == 0.
inline uint64_t cufft_num_words(uint64_t bitlen, int b) {
    if (bitlen == 0ULL) {
        return 1ULL;
    }
    uint64_t ub = static_cast<uint64_t>(b);
    return (bitlen + ub) / ub;
}

inline uint64_t cufft_next_fft_len(uint64_t l_words) {
    uint64_t need = (l_words == 0ULL) ? 2ULL : (l_words * 2ULL);
    uint64_t n_fft = 8ULL;
    while (n_fft < need && n_fft < (1ULL << 63)) {
        n_fft <<= 1;
    }
    return n_fft;
}

inline uint64_t align256_u64(uint64_t v) {
    return ((v + 255ULL) / 256ULL) * 256ULL;
}

inline uint64_t cufft_w_carry_bytes(uint64_t n_ext, size_t cub_temp_bytes) {
    return 10ULL * n_ext + static_cast<uint64_t>(cub_temp_bytes);
}

inline uint64_t cufft_vram_alloc_bytes(uint64_t n_fft, uint64_t s_bytes,
                                       size_t work_size_fwd, size_t work_size_inv,
                                       size_t cub_temp_bytes) {
    uint64_t n_ext = n_fft + SIGNED_CARRY_GUARD_WORDS;
    uint64_t fft_bufs = 2ULL * (8ULL * n_fft + 16ULL);
    uint64_t max_work = static_cast<uint64_t>(std::max(work_size_fwd, work_size_inv));
    uint64_t operand_pool = align256_u64((3ULL * s_bytes + 1ULL) / 2ULL);
    uint64_t w_carry = cufft_w_carry_bytes(n_ext, cub_temp_bytes);
    return fft_bufs + max_work + operand_pool + w_carry;
}

inline constexpr uint64_t NTT_B_TILE = 256ULL;

inline uint64_t ntt_num_tiles(uint64_t n_fft) {
    return (n_fft + NTT_B_TILE - 1ULL) / NTT_B_TILE;
}

inline uint64_t ntt_halo_bytes(uint64_t n_fft) {
    return 16ULL * ntt_num_tiles(n_fft);
}

inline uint64_t ntt_w_cub_bytes(uint64_t n_fft, size_t cub_temp_bytes) {
    uint64_t num_tiles = ntt_num_tiles(n_fft);
    return 2ULL * num_tiles + ntt_halo_bytes(n_fft) + static_cast<uint64_t>(cub_temp_bytes);
}

inline uint64_t ntt_vram_alloc_bytes(uint64_t n_fft, uint64_t s_bytes,
                                     uint64_t w_twiddles_bytes, size_t cub_temp_bytes) {
    uint64_t operand_pool = align256_u64((3ULL * s_bytes + 1ULL) / 2ULL);
    return 16ULL * n_fft + operand_pool + w_twiddles_bytes + ntt_w_cub_bytes(n_fft, cub_temp_bytes);
}

inline uint64_t ntt_midloop_vram_req_bytes(uint64_t n_fft, uint64_t s_final_bytes,
                                           uint64_t active_operand_bytes,
                                           uint64_t w_twiddles_bytes, size_t cub_temp_bytes) {
    uint64_t pool_est = std::max(align256_u64((3ULL * s_final_bytes + 1ULL) / 2ULL),
                                 align256_u64(active_operand_bytes));
    return 16ULL * n_fft + pool_est + w_twiddles_bytes + ntt_w_cub_bytes(n_fft, cub_temp_bytes);
}

FIB_HD_INLINE constexpr uint32_t carry_reduce_first_stride() {
    return 1u;
}

FIB_HD_INLINE constexpr bool carry_reduce_done(uint32_t stride) {
    return stride >= static_cast<uint32_t>(NTT_B_TILE);
}

FIB_HD_INLINE constexpr uint32_t carry_reduce_next_stride(uint32_t stride) {
    return stride << 1u;
}

FIB_HD_INLINE void carry_reduce_combine_at(uint8_t* s_op, uint32_t tid, uint32_t stride) {
    if ((tid & ((stride << 1u) - 1u)) == 0u) {
        s_op[tid] = CarryOp{}(s_op[tid], s_op[tid + stride]);
    }
}

inline constexpr uint64_t P_INT_MOD = 2305843009213693951ULL; // 2^61 - 1

FIB_HD_INLINE uint64_t ntt_pint_reduce_u64(uint64_t x) {
    uint64_t v = (x & P_INT_MOD) + (x >> 61);
    return (v >= P_INT_MOD) ? (v - P_INT_MOD) : v;
}

FIB_HD_INLINE uint64_t ntt_pint_add(uint64_t a, uint64_t b) {
    uint64_t s = a + b;
    if (s >= P_INT_MOD) {
        s -= P_INT_MOD;
    }
    return s;
}

FIB_HD_INLINE uint64_t ntt_pint_mul(uint64_t a, uint64_t b) {
    __extension__ unsigned __int128 prod =
        static_cast<unsigned __int128>(a) * static_cast<unsigned __int128>(b);
    uint64_t lo = static_cast<uint64_t>(prod) & P_INT_MOD;
    uint64_t hi = static_cast<uint64_t>(prod >> 61);
    uint64_t s = lo + hi;
    s = (s & P_INT_MOD) + (s >> 61);
    return (s >= P_INT_MOD) ? (s - P_INT_MOD) : s;
}

FIB_HD_INLINE uint64_t ntt_pint_mul_pow2exp(uint64_t val_mod_p, uint32_t exp_mod_61) {
    return ((val_mod_p << exp_mod_61) & P_INT_MOD) | (val_mod_p >> (61u - exp_mod_61));
}

FIB_HD_INLINE uint64_t ntt_pint_mul_pow8(uint64_t val_mod_p, uint32_t idx_in_block) {
    return ntt_pint_mul_pow2exp(val_mod_p, (3u * idx_in_block) % 61u);
}

inline uint64_t ntt_combine_block_mods_pint_stride(const uint64_t* block_mods, size_t num_blocks, uint64_t stride_factor) {
    uint64_t acc = 0ULL;
    for (size_t b = num_blocks; b > 0; --b) {
        acc = ntt_pint_add(ntt_pint_mul(acc, stride_factor), block_mods[b - 1] % P_INT_MOD);
    }
    return acc;
}

inline uint64_t ntt_combine_block_mods_pint(const uint64_t* block_mods, size_t num_blocks) {
    // Each 256-limb block shifts by 8^256 == 2^(3*256) == 2^(768 % 61) == 2^36 (mod 2^61 - 1).
    return ntt_combine_block_mods_pint_stride(block_mods, num_blocks, 1ULL << 36);
}

inline uint64_t ntt_reduce_mod_pint_host_impl(const uint64_t* limbs, uint64_t len) {
    if (len == 0ULL) {
        return 0ULL;
    }
    uint64_t num_blocks = ntt_num_tiles(len);
    std::vector<uint64_t> block_mods(static_cast<size_t>(num_blocks), 0ULL);
    for (uint64_t bid = 0ULL; bid < num_blocks; ++bid) {
        uint64_t acc = 0ULL;
        uint64_t base = bid * NTT_B_TILE;
        for (uint32_t tid = 0u; tid < static_cast<uint32_t>(NTT_B_TILE); ++tid) {
            uint64_t idx = base + tid;
            uint64_t val = (idx < len) ? (limbs[idx] % P_INT_MOD) : 0ULL;
            acc = ntt_pint_add(acc, ntt_pint_mul_pow8(val, tid));
        }
        block_mods[static_cast<size_t>(bid)] = acc;
    }
    if (num_blocks <= 256ULL) {
        return ntt_combine_block_mods_pint(block_mods.data(), block_mods.size());
    }
    uint64_t b2 = ntt_num_tiles(num_blocks);
    std::vector<uint64_t> l2_mods(static_cast<size_t>(b2), 0ULL);
    for (uint64_t bid2 = 0ULL; bid2 < b2; ++bid2) {
        uint64_t acc = 0ULL;
        uint64_t base2 = bid2 * NTT_B_TILE;
        for (uint32_t tid = 0u; tid < static_cast<uint32_t>(NTT_B_TILE); ++tid) {
            uint64_t idx2 = base2 + tid;
            uint64_t val = (idx2 < num_blocks) ? (block_mods[static_cast<size_t>(idx2)] % P_INT_MOD) : 0ULL;
            acc = ntt_pint_add(acc, ntt_pint_mul_pow2exp(val, (36u * tid) % 61u));
        }
        l2_mods[static_cast<size_t>(bid2)] = acc;
    }
    // 2^(36 * 256) == 2^(9216 % 61) == 2^5 == 32 (mod 2^61 - 1).
    return ntt_combine_block_mods_pint_stride(l2_mods.data(), l2_mods.size(), 1ULL << 5);
}

inline bool cufft_vram_fits(uint64_t alloc_bytes, uint64_t free_bytes) {
    if (free_bytes <= VRAM_GUARD_BYTES) {
        return false;
    }
    __extension__ unsigned __int128 pct92 = (static_cast<unsigned __int128>(free_bytes) * 92ULL) / 100ULL;
    uint64_t cap92 = static_cast<uint64_t>(pct92);
    uint64_t cap_guard = free_bytes - VRAM_GUARD_BYTES;
    uint64_t budget = std::min(cap92, cap_guard);
    return alloc_bytes <= budget;
}

inline bool ntt_vram_fits(uint64_t alloc_bytes, uint64_t free_bytes) {
    return cufft_vram_fits(alloc_bytes, free_bytes);
}

inline bool evaluate_fp64_perf_guard(int perf_ratio, bool allow_slow_fp64) {
    if (perf_ratio <= 0) {
        return false;
    }
    if (perf_ratio > 8 && !allow_slow_fp64) {
        return false;
    }
    return true;
}

enum class RoeAction {
    Accept = 0,
    RetryLowerB = 1,
    AbortExit3 = 2
};

// Always check !isfinite(max_roe) || !isfinite(max_abs_val) FIRST before any retry (PRD 3.3).
inline RoeAction evaluate_roe_guard(double max_roe, double max_abs_val, int current_b, int retries_used) {
    if (!std::isfinite(max_roe) || !std::isfinite(max_abs_val)) {
        return RoeAction::AbortExit3;
    }
    if (max_roe < 0.0 || max_abs_val < 0.0) {
        return RoeAction::AbortExit3;
    }
    if (max_roe < MAX_ACCEPTED_ROE && max_abs_val < MAX_ACCEPTED_ABS_VAL) {
        return RoeAction::Accept;
    }
    if (current_b > MIN_CUFFT_BITS_PER_WORD && retries_used < MAX_ROE_RETRIES) {
        return RoeAction::RetryLowerB;
    }
    return RoeAction::AbortExit3;
}

inline uint64_t extract_b_bits_from_u64_limbs(const uint64_t* limbs, size_t num_limbs, uint64_t word_idx, int b) {
    uint64_t bit_pos = word_idx * static_cast<uint64_t>(b);
    size_t limb_idx = static_cast<size_t>(bit_pos / 64ULL);
    unsigned int bit_off = static_cast<unsigned int>(bit_pos % 64ULL);
    uint64_t mask = (1ULL << b) - 1ULL;
    if (limb_idx >= num_limbs) {
        return 0ULL;
    }
    uint64_t val = limbs[limb_idx] >> bit_off;
    if (bit_off + static_cast<unsigned int>(b) > 64u && (limb_idx + 1) < num_limbs) {
        val |= (limbs[limb_idx + 1] << (64u - bit_off));
    }
    return val & mask;
}

// Strict balanced signed split in [-2^(b-1) + 1, 2^(b-1)] via w_i = x_i + c_i > 2^(b-1).
inline void signed_carry_host_split(const uint64_t* limbs, size_t num_limbs, uint64_t bitlen, int b,
                                    std::vector<int64_t>& d_out, int& carry_out) {
    uint64_t l_words = cufft_num_words(bitlen, b);
    d_out.resize(static_cast<size_t>(l_words));
    int64_t base = 1LL << b;
    int64_t half = 1LL << (b - 1);
    int64_t carry = 0;

    for (uint64_t i = 0; i < l_words; ++i) {
        int64_t x_i = static_cast<int64_t>(extract_b_bits_from_u64_limbs(limbs, num_limbs, i, b));
        int64_t w_i = x_i + carry;
        if (w_i > half) {
            d_out[static_cast<size_t>(i)] = w_i - base;
            carry = 1;
        } else {
            d_out[static_cast<size_t>(i)] = w_i;
            carry = 0;
        }
    }
    carry_out = static_cast<int>(carry);
}

// Host reference for 6-slice SignedCarryOp resolution over N_ext = n_fft + 6 positions.
inline void signed_carry_host_resolve(const int64_t* r, size_t n_fft, int b,
                                      std::vector<uint64_t>& out_words, int& final_carry, bool& guards_zero) {
    size_t n_ext = n_fft + SIGNED_CARRY_GUARD_WORDS;
    uint64_t mask = (1ULL << b) - 1ULL;
    std::vector<int64_t> hi(n_ext, 0);
    std::vector<int64_t> e(n_ext, 0);
    std::vector<uint8_t> ops(n_ext, INIT_SIGNED);

    for (size_t i = 0; i < n_ext; ++i) {
        int64_t s_i = 0;
        for (int k = 0; k < 6; ++k) {
            if (i >= static_cast<size_t>(k) && (i - static_cast<size_t>(k)) < n_fft) {
                int64_t rv = r[i - static_cast<size_t>(k)];
                int64_t r_k = (k < 5)
                    ? (floor_rshift64(rv, static_cast<unsigned int>(k * b)) & static_cast<int64_t>(mask))
                    : floor_rshift64(rv, static_cast<unsigned int>(5 * b));
                s_i += r_k;
            }
        }
        int64_t lo_i = s_i & static_cast<int64_t>(mask);
        hi[i] = floor_rshift64(s_i, static_cast<unsigned int>(b));
        int64_t hi_prev = (i > 0) ? hi[i - 1] : 0LL;
        e[i] = lo_i + hi_prev;
        ops[i] = encode_signed_carry_op(e[i], b);
    }

    SignedCarryOp op{};
    uint8_t prefix = INIT_SIGNED;
    out_words.resize(n_ext);
    for (size_t i = 0; i < n_ext; ++i) {
        int c_in = static_cast<int>((prefix >> 2) & 3u) - 1;
        out_words[i] = static_cast<uint64_t>(e[i] + static_cast<int64_t>(c_in)) & mask;
        prefix = op(prefix, ops[i]);
    }

    final_carry = static_cast<int>((prefix >> 2) & 3u) - 1;
    guards_zero = true;
    for (size_t i = n_fft; i < n_ext; ++i) {
        if (out_words[i] != 0ULL) {
            guards_zero = false;
            break;
        }
    }
}

inline void pack_b_words_to_u64_limbs(const uint64_t* words, size_t n_words, int b, std::vector<uint64_t>& limbs) {
    uint64_t total_bits = static_cast<uint64_t>(n_words) * static_cast<uint64_t>(b);
    size_t n_limbs = (total_bits == 0ULL) ? 0 : static_cast<size_t>((total_bits - 1ULL) / 64ULL + 1ULL);
    limbs.assign(n_limbs, 0ULL);

    for (size_t j = 0; j < n_limbs; ++j) {
        uint64_t bit_lo = static_cast<uint64_t>(j) * 64ULL;
        uint64_t bit_hi = bit_lo + 63ULL;
        size_t w_start = static_cast<size_t>(bit_lo / static_cast<uint64_t>(b));
        size_t w_end = std::min(n_words - 1, static_cast<size_t>(bit_hi / static_cast<uint64_t>(b)));
        uint64_t acc = 0ULL;
        for (size_t w = w_start; w <= w_end; ++w) {
            uint64_t w_bit = static_cast<uint64_t>(w) * static_cast<uint64_t>(b);
            if (w_bit >= bit_lo) {
                unsigned int sh = static_cast<unsigned int>(w_bit - bit_lo);
                if (sh < 64u) {
                    acc |= (words[w] << sh);
                }
            } else {
                unsigned int sh = static_cast<unsigned int>(bit_lo - w_bit);
                if (sh < 64u) {
                    acc |= (words[w] >> sh);
                }
            }
        }
        limbs[j] = acc;
    }
    while (!limbs.empty() && limbs.back() == 0ULL) {
        limbs.pop_back();
    }
}

struct CufftComputeResult {
    std::vector<uint64_t> fn;
    std::vector<uint64_t> fnm1;
    uint64_t bitlen = 0ULL;
    double max_roe = 0.0;
    bool doubling_ok = false;
    int exit_code = 0; // 0 = OK, 3 = verify/ROE/carry failure, 4 = infra/FP64/VRAM
};

// Implemented across takahashi.cu and cufft_fp64.cu.
CufftComputeResult run_takahashi_cufft(uint64_t n, bool allow_slow_fp64);
int run_takahashi_cufft_streaming(uint64_t n,
                                  bool allow_slow_fp64,
                                  int precision,
                                  const char* export_bin,
                                  bool use_zstd,
                                  const struct timespec& t_start);
int check_cufft_device_preflight(bool allow_slow_fp64);
uint64_t estimate_fib_bitlen(uint64_t n);

// Executes all remaining Takahashi steps i = start_bit..0 entirely in VRAM with a single H2D
// upload of (a_init, c_init) and a single D2H download of (fn, fnm1) at the end.
int cufft_run_gpu_takahashi(uint64_t n,
                            int start_bit,
                            int s_init,
                            const std::vector<uint64_t>& a_init,
                            const std::vector<uint64_t>& c_init,
                            CufftComputeResult& out_res);

int cufft_run_gpu_takahashi_streaming(uint64_t n,
                                      int start_bit,
                                      int s_init,
                                      const std::vector<uint64_t>& a_init,
                                      const std::vector<uint64_t>& c_init,
                                      int precision,
                                      const char* export_bin,
                                      bool use_zstd,
                                      const struct timespec& t_start);

// Shared GPU reduction, norm-length, and pinned double-buffered streaming helpers (implemented in crt_carry.cu).
int gpu_find_norm_len_and_top(const uint64_t* d_limbs, uint64_t cap,
                              unsigned long long* d_scalar,
                              uint64_t& out_len, uint64_t& out_top_limb);
int gpu_reduce_mod_pint_dev(const uint64_t* d_limbs, uint64_t len,
                            uint64_t* d_scratch, uint64_t scratch_u64_cap,
                            uint64_t& out_mod);
int gpu_reduce_mod_u64_dev(const uint64_t* d_limbs, uint64_t len, uint64_t mod,
                           uint64_t* d_scratch, uint64_t scratch_u64_cap,
                           uint64_t& out_mod);
int gpu_reduce_mod_u64_batch8_dev(const uint64_t* d_limbs, uint64_t len,
                                  const uint64_t primes[8],
                                  uint64_t* d_scratch, uint64_t scratch_u64_cap,
                                  uint64_t out_mods[8]);
bool gpu_stream_sha256_pinned(const uint64_t* d_limbs, uint64_t n, uint64_t bitlen,
                              size_t num_limbs, char hex_out[65]);
bool gpu_stream_write_fibc_pinned(const char* path, const uint64_t* d_limbs,
                                  uint64_t n, uint64_t bitlen, size_t num_limbs,
                                  bool use_zstd);

// Single-operand GPU squaring helper exposed for test_cufft_gpu.cu.
int cufft_square_limbs_gpu(const std::vector<uint64_t>& in_limbs,
                           std::vector<uint64_t>& out_limbs,
                           double& out_max_roe);

struct NttComputeResult {
    std::vector<uint64_t> fn;
    std::vector<uint64_t> fnm1;
    uint64_t bitlen = 0ULL;
    bool doubling_ok = false;
    int exit_code = 0; // 0 = OK, 3 = verify/carry/fault failure, 4 = infra/VRAM/unsupported
};

// Implemented across takahashi.cu and crt_carry.cu.
NttComputeResult run_takahashi_ntt(uint64_t n);
NttComputeResult run_takahashi_ntt_ex(uint64_t n, bool inject_fault);
NttComputeResult run_takahashi_host_only_for_test(uint64_t n, bool inject_fault);
int run_takahashi_ntt_streaming(uint64_t n,
                                int precision,
                                const char* export_bin,
                                bool use_zstd,
                                bool inject_fault,
                                const struct timespec& t_start);
int run_cuda_list_range(const char* mode,
                        uint64_t start_n,
                        uint64_t end_n,
                        int list_fmt,
                        int precision,
                        const char* export_bin,
                        bool allow_slow_fp64);
int run_cuda_list_stdin(const char* mode,
                        int list_fmt,
                        int precision,
                        const char* export_bin,
                        bool allow_slow_fp64);
int check_ntt_device_preflight();
uint64_t ntt_max_supported_n_for_vram(uint64_t free_bytes, size_t cub_temp_bytes);

int ntt_run_gpu_takahashi(uint64_t n,
                          int start_bit,
                          int s_init,
                          const std::vector<uint64_t>& a_init,
                          const std::vector<uint64_t>& c_init,
                          bool inject_fault,
                          NttComputeResult& out_res);

int ntt_run_gpu_takahashi_streaming(uint64_t n,
                                    int start_bit,
                                    int s_init,
                                    const std::vector<uint64_t>& a_init,
                                    const std::vector<uint64_t>& c_init,
                                    bool inject_fault,
                                    int precision,
                                    const char* export_bin,
                                    bool use_zstd,
                                    const struct timespec& t_start);

int ntt_square_limbs_gpu(const std::vector<uint64_t>& in_limbs,
                         std::vector<uint64_t>& out_limbs);

// Host CRT + CarryOp + Takahashi linear combination reference/test seams (0 CU).
void ntt_crt_carry_host_resolve(const uint64_t* r1,
                                const uint64_t* r2,
                                size_t n_fft,
                                std::vector<uint64_t>& out_words,
                                int& out_final_carry);

int ntt_takahashi_linear_host(const std::vector<uint64_t>& sa,
                              const std::vector<uint64_t>& sc,
                              int s_in,
                              int bit_i,
                              std::vector<uint64_t>& out_a_next,
                              std::vector<uint64_t>& out_c_next);

} // namespace fibcuda

#endif // FIBCUDA_CARRY_CUB_CUH
