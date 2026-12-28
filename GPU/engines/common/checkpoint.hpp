#pragma once

#include <algorithm>
#include <array>
#include <bit>
#include <cctype>
#include <cerrno>
#include <cstdint>
#include <cstring>
#include <limits>
#include <stdexcept>
#include <string>
#include <string_view>
#include <utility>
#include <vector>

#include <fcntl.h>
#include <sys/file.h>
#include <sys/stat.h>
#include <unistd.h>
#ifdef __linux__
#include <linux/falloc.h>
#endif

#include "fast_mod63.hpp"
#include "primes_3p64.hpp"
#include "sha256_sci61.hpp"
#include "slab_file.hpp"
#include "toom_ooc.hpp"

namespace titan::common {

inline constexpr u64 STEP_WITNESS_PRIME_M1 = 0x7fffffffffffffe7ULL;  // 2^63 - 25
inline constexpr u64 STEP_WITNESS_PRIME_M2 = 0x3fffffffffffffc7ULL;  // 2^62 - 57

// Fast doubling Fibonacci pair (F(n) mod p, F(n+1) mod p) for p in [2, 2^63).
[[nodiscard]] inline std::pair<u64, u64> fast_doubling_pair_mod_u64(u64 n, u64 mod) {
    if (mod < 2ULL || mod >= (1ULL << 63U)) {
        throw std::invalid_argument("fast_doubling_mod_u64 modulus must be in [2, 2^63)");
    }
    if (n == 0ULL) {
        return {0ULL, 1ULL};
    }
    u64 a = 0ULL;
    u64 b = 1ULL;
    const u32 bits = 64U - static_cast<u32>(std::countl_zero(n));
    for (u32 i = bits; i > 0U; --i) {
        const u64 two_b = (b >= mod - b) ? (b - (mod - b)) : (b + b);
        const u64 two_b_minus_a = (two_b >= a) ? (two_b - a) : (two_b + (mod - a));
        const u64 c = static_cast<u64>(
            (static_cast<u128>(a) * static_cast<u128>(two_b_minus_a)) % static_cast<u128>(mod));
        const u64 d = static_cast<u64>(
            (static_cast<u128>(a) * static_cast<u128>(a) +
             static_cast<u128>(b) * static_cast<u128>(b)) %
            static_cast<u128>(mod));
        if (((n >> (i - 1U)) & 1ULL) != 0ULL) {
            a = d;
            b = (c >= mod - d) ? (c - (mod - d)) : (c + d);
        } else {
            a = c;
            b = d;
        }
    }
    return {a, b};
}

// Fast doubling Fibonacci modulo any p in [2, 2^63).
[[nodiscard]] inline u64 fast_doubling_mod_u64(u64 n, u64 mod) {
    return fast_doubling_pair_mod_u64(n, mod).first;
}

// Fast doubling Lucas L(n) = 2*F(n+1) - F(n) modulo any p in [2, 2^63).
[[nodiscard]] inline u64 fast_doubling_lucas_mod_u64(u64 n, u64 mod) {
    const auto [a, b] = fast_doubling_pair_mod_u64(n, mod);
    const u64 two_b = (b >= mod - b) ? (b - (mod - b)) : (b + b);
    return (two_b >= a) ? (two_b - a) : (two_b + (mod - a));
}

// Verifies the algebraic Pell identity L(n)^2 - 5*F(n)^2 == 4*(-1)^n (mod p).
[[nodiscard]] inline bool check_pell_identity_mod_u64(u64 n, u64 fn_mod, u64 ln_mod, u64 mod) {
    if (mod < 2ULL || mod >= (1ULL << 63U)) {
        throw std::invalid_argument("check_pell_identity_mod_u64 modulus must be in [2, 2^63)");
    }
    const u64 fn = fn_mod % mod;
    const u64 ln = ln_mod % mod;
    const u64 ln2 = static_cast<u64>((static_cast<u128>(ln) * static_cast<u128>(ln)) % mod);
    const u64 fn2 = static_cast<u64>((static_cast<u128>(fn) * static_cast<u128>(fn)) % mod);
    const u64 five_fn2 = static_cast<u64>((static_cast<u128>(5ULL) * static_cast<u128>(fn2)) % mod);
    const u64 lhs = (ln2 >= five_fn2) ? (ln2 - five_fn2) : (ln2 + (mod - five_fn2));
    const u64 four = 4ULL % mod;
    const u64 rhs = ((n & 1ULL) == 0ULL) ? four : ((four == 0ULL) ? 0ULL : (mod - four));
    return lhs == rhs;
}

class CheckpointVerifyError : public std::runtime_error {
public:
    using std::runtime_error::runtime_error;
};

class CheckpointLockError : public std::runtime_error {
public:
    using std::runtime_error::runtime_error;
};

struct CheckpointManifest {
    std::string checkpoint_version = "fibtitan-ckpt-v1";
    u64 target_n = 0ULL;
    u64 step_m = 0ULL;
    u64 bit_index = 0ULL;
    std::string state_repr = "pair_F_Fp1";
    std::string state_a_sha256;
    std::string state_b_sha256;
    bool parent_cassini_ok = false;
    u64 state_a_mod_m1 = 0ULL;
    u64 state_a_mod_m2 = 0ULL;
    u64 state_b_mod_m1 = 0ULL;
    u64 state_b_mod_m2 = 0ULL;
    std::string manifest_sha256;
    std::string ed25519_pubkey;
    std::string ed25519_sig;
};

[[nodiscard]] inline bool is_unsafe_spill_or_ckpt_path(std::string_view path) noexcept {
    while (!path.empty() && std::isspace(static_cast<unsigned char>(path.front())) != 0) {
        path.remove_prefix(1);
    }
    while (!path.empty() && std::isspace(static_cast<unsigned char>(path.back())) != 0) {
        path.remove_suffix(1);
    }
    if (path.size() >= 2U && (path[0] == 'G' || path[0] == 'g') && path[1] == ':') {
        return true;
    }
    std::string low;
    low.reserve(path.size());
    for (char c : path) {
        low.push_back(c == '\\' ? '/' : static_cast<char>(std::tolower(static_cast<unsigned char>(c))));
    }
    if (low == "/mnt/g" || low.rfind("/mnt/g/", 0) == 0) {
        return true;
    }
    return false;
}

// Normative transcript FIBTITAN-CKPT-V1 aligned byte-for-byte with Go internal/oracle writeStr (LE64 len).
[[nodiscard]] inline std::string compute_checkpoint_manifest_sha256(const CheckpointManifest& m) {
    Sha256 h;
    h.update("FIBTITAN-CKPT-V1");
    h.update_u64_le(m.target_n);
    h.update_u64_le(m.step_m);
    h.update_u64_le(m.bit_index);
    auto write_str = [&](const std::string& s) {
        h.update_u64_le(static_cast<u64>(s.size()));
        h.update(s);
    };
    write_str(m.state_repr);
    write_str(m.state_a_sha256);
    write_str(m.state_b_sha256);
    const uint8_t ok_byte = m.parent_cassini_ok ? 1U : 0U;
    h.update(&ok_byte, 1U);
    h.update_u64_le(m.state_a_mod_m1);
    h.update_u64_le(m.state_a_mod_m2);
    h.update_u64_le(m.state_b_mod_m1);
    h.update_u64_le(m.state_b_mod_m2);
    return Sha256::to_hex(h.finalize());
}

[[nodiscard]] inline std::string serialize_checkpoint_json(const CheckpointManifest& m) {
    std::string out;
    out.reserve(1024);
    out += "{\n";
    out += "  \"checkpoint_version\": \"" + m.checkpoint_version + "\",\n";
    out += "  \"target_n\": " + std::to_string(m.target_n) + ",\n";
    out += "  \"step_m\": " + std::to_string(m.step_m) + ",\n";
    out += "  \"bit_index\": " + std::to_string(m.bit_index) + ",\n";
    out += "  \"state_repr\": \"" + m.state_repr + "\",\n";
    out += "  \"state_a_sha256\": \"" + m.state_a_sha256 + "\",\n";
    out += "  \"state_b_sha256\": \"" + m.state_b_sha256 + "\",\n";
    out += "  \"parent_cassini_ok\": ";
    out += (m.parent_cassini_ok ? "true" : "false");
    out += ",\n";
    out += "  \"state_a_mod_m1\": " + std::to_string(m.state_a_mod_m1) + ",\n";
    out += "  \"state_a_mod_m2\": " + std::to_string(m.state_a_mod_m2) + ",\n";
    out += "  \"state_b_mod_m1\": " + std::to_string(m.state_b_mod_m1) + ",\n";
    out += "  \"state_b_mod_m2\": " + std::to_string(m.state_b_mod_m2) + ",\n";
    out += "  \"manifest_sha256\": \"" + m.manifest_sha256 + "\"";
    if (!m.ed25519_pubkey.empty()) {
        out += ",\n  \"ed25519_pubkey\": \"" + m.ed25519_pubkey + "\"";
    }
    if (!m.ed25519_sig.empty()) {
        out += ",\n  \"ed25519_sig\": \"" + m.ed25519_sig + "\"";
    }
    out += "\n}\n";
    return out;
}

namespace ckpt_detail {

[[nodiscard]] inline bool is_lower_hex(std::string_view s, size_t want_len) noexcept {
    if (s.size() != want_len) {
        return false;
    }
    for (char c : s) {
        if (!((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f'))) {
            return false;
        }
    }
    return true;
}

inline void write_all_fd(int fd, const uint8_t* data, size_t len) {
    size_t done = 0;
    while (done < len) {
        const ssize_t w = ::write(fd, data + done, len - done);
        if (w < 0) {
            if (errno == EINTR) {
                continue;
            }
            throw std::runtime_error("checkpoint: write failed: errno=" + std::to_string(errno));
        }
        if (w == 0) {
            throw std::runtime_error("checkpoint: write returned 0 bytes");
        }
        done += static_cast<size_t>(w);
    }
}

inline void read_exact_fd(int fd, uint8_t* dst, size_t len) {
    size_t done = 0;
    while (done < len) {
        const ssize_t r = ::read(fd, dst + done, len - done);
        if (r < 0) {
            if (errno == EINTR) {
                continue;
            }
            throw CheckpointVerifyError("checkpoint: read failed: errno=" + std::to_string(errno));
        }
        if (r == 0) {
            throw CheckpointVerifyError("checkpoint: unexpected EOF reading state file");
        }
        done += static_cast<size_t>(r);
    }
}

inline void fsync_dir(const std::string& dir) noexcept {
    const int dfd = ::open(dir.c_str(), O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC);
    if (dfd >= 0) {
        (void)::fsync(dfd);
        (void)::close(dfd);
    }
}

inline void punch_and_unlink(const std::string& path) noexcept {
    struct stat st {};
    if (::lstat(path.c_str(), &st) != 0) {
        return;
    }
    if (S_ISREG(st.st_mode) && st.st_size > 0) {
#ifdef __linux__
        const int fd = ::open(path.c_str(), O_RDWR | O_NOFOLLOW | O_CLOEXEC);
        if (fd >= 0) {
            (void)::fallocate(fd, FALLOC_FL_PUNCH_HOLE | FALLOC_FL_KEEP_SIZE, 0, st.st_size);
            (void)::close(fd);
        }
#endif
    }
    (void)::unlink(path.c_str());
}

inline int open_dir_nofollow(const std::string& dir, bool create_if_missing) {
    if (dir.empty()) {
        throw std::invalid_argument("checkpoint: directory path must not be empty");
    }
    if (is_unsafe_spill_or_ckpt_path(dir)) {
        throw std::runtime_error("checkpoint: unsafe checkpoint directory rejected (EF-11)");
    }
    struct stat st {};
    if (::lstat(dir.c_str(), &st) == 0) {
        if (S_ISLNK(st.st_mode)) {
            throw CheckpointVerifyError("checkpoint: directory is a symlink (O_NOFOLLOW)");
        }
        if (!S_ISDIR(st.st_mode)) {
            throw CheckpointVerifyError("checkpoint: path is not a directory");
        }
    } else if (errno == ENOENT && create_if_missing) {
        if (::mkdir(dir.c_str(), 0700) != 0 && errno != EEXIST) {
            throw std::runtime_error("checkpoint: mkdir failed for " + dir +
                                     ": errno=" + std::to_string(errno));
        }
    } else {
        throw CheckpointVerifyError("checkpoint: directory inaccessible: " + dir);
    }

    const int dfd = ::open(dir.c_str(), O_RDONLY | O_DIRECTORY | O_NOFOLLOW | O_CLOEXEC);
    if (dfd < 0) {
        throw CheckpointVerifyError("checkpoint: open(O_NOFOLLOW) failed on directory");
    }
    return dfd;
}

[[nodiscard]] inline u64 get_u32_le(const uint8_t* p) noexcept {
    return static_cast<u64>(p[0]) | (static_cast<u64>(p[1]) << 8U) |
           (static_cast<u64>(p[2]) << 16U) | (static_cast<u64>(p[3]) << 24U);
}

[[nodiscard]] inline u64 get_u64_le(const uint8_t* p) noexcept {
    u64 v = 0ULL;
    for (int i = 0; i < 8; ++i) {
        v |= static_cast<u64>(p[i]) << static_cast<u32>(i * 8);
    }
    return v;
}

inline void put_u32_le(uint8_t* p, uint32_t v) noexcept {
    p[0] = static_cast<uint8_t>(v & 0xffU);
    p[1] = static_cast<uint8_t>((v >> 8U) & 0xffU);
    p[2] = static_cast<uint8_t>((v >> 16U) & 0xffU);
    p[3] = static_cast<uint8_t>((v >> 24U) & 0xffU);
}

inline void put_u64_le(uint8_t* p, u64 v) noexcept {
    for (int i = 0; i < 8; ++i) {
        p[i] = static_cast<uint8_t>((v >> static_cast<u32>(i * 8)) & 0xffULL);
    }
}

struct StateWriteStats {
    std::string sha256_hex;
    u64 mod_m1{0ULL};
    u64 mod_m2{0ULL};
};

inline StateWriteStats write_slab_to_fibc_tmp(const std::string& tmp_path,
                                              u64 n,
                                              const SlabBigInt& s,
                                              size_t win_limbs,
                                              ThreadPool* pool = nullptr) {
    const size_t w = std::max<size_t>(64U, std::min<size_t>(win_limbs, STREAM_WINDOW_LIMBS));
    const u64 num_limbs = s.size_limbs();
    u64 bitlen = 0ULL;
    if (num_limbs > 0ULL) {
        u64 top = 0ULL;
        s.read_window(num_limbs - 1ULL, &top, 1U);
        if (top > 0ULL) {
            bitlen = 64ULL * (num_limbs - 1ULL) +
                     static_cast<u64>(64U - static_cast<u32>(std::countl_zero(top)));
        }
    }

    (void)::unlink(tmp_path.c_str());
    const int fd =
        ::open(tmp_path.c_str(), O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0600);
    if (fd < 0) {
        throw std::runtime_error("checkpoint: failed creating tmp file " + tmp_path +
                                 ": errno=" + std::to_string(errno));
    }

    struct FdGuard {
        int fd;
        ~FdGuard() noexcept {
            if (fd >= 0) {
                (void)::close(fd);
            }
        }
    } guard{fd};

    uint8_t hdr[24];
    hdr[0] = 'F';
    hdr[1] = 'I';
    hdr[2] = 'B';
    hdr[3] = 'C';
    put_u32_le(hdr + 4, 1U);
    put_u64_le(hdr + 8, n);
    put_u64_le(hdr + 16, bitlen);

    Sha256 h;
    h.update(hdr, 24U);
    write_all_fd(fd, hdr, 24U);

    const detail::FastMod63 fm1(STEP_WITNESS_PRIME_M1);
    const detail::FastMod63 fm2(STEP_WITNESS_PRIME_M2);
    const std::vector<u64> witness_primes = {STEP_WITNESS_PRIME_M1, STEP_WITNESS_PRIME_M2};
    u64 pow1 = 1ULL;
    u64 acc1 = 0ULL;
    u64 pow2 = 1ULL;
    u64 acc2 = 0ULL;

    const size_t alloc_w =
        static_cast<size_t>(std::min<u64>(static_cast<u64>(w), std::max<u64>(1ULL, num_limbs)));
    HugeU64Vec limb_buf = HugeU64Vec::alloc_uninit(alloc_w);
    std::vector<uint8_t> byte_buf;
    if constexpr (std::endian::native != std::endian::little) {
        byte_buf.resize(alloc_w * 8U);
    }
    for (u64 off = 0; off < num_limbs; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<u64>(static_cast<u64>(w), num_limbs - off));
        s.read_window(off, limb_buf.data(), batch);
        const auto chunk_res =
            detail::mod_limbs_multi_fast(limb_buf.data(), batch, witness_primes, pool);
        acc1 += fm1.mul(chunk_res[0], pow1);
        if (acc1 >= fm1.p) {
            acc1 -= fm1.p;
        }
        acc2 += fm2.mul(chunk_res[1], pow2);
        if (acc2 >= fm2.p) {
            acc2 -= fm2.p;
        }
        if (off + batch < num_limbs) {
            pow1 = fm1.mul(pow1, fm1.pow(fm1.r1, static_cast<u64>(batch)));
            pow2 = fm2.mul(pow2, fm2.pow(fm2.r1, static_cast<u64>(batch)));
        }
        if constexpr (std::endian::native == std::endian::little) {
            const auto* raw = reinterpret_cast<const uint8_t*>(limb_buf.data());
            h.update(raw, batch * 8U);
            write_all_fd(fd, raw, batch * 8U);
        } else {
            for (size_t i = 0; i < batch; ++i) {
                put_u64_le(byte_buf.data() + i * 8U, limb_buf[i]);
            }
            h.update(byte_buf.data(), batch * 8U);
            write_all_fd(fd, byte_buf.data(), batch * 8U);
        }
    }

    if (::fsync(fd) != 0) {
        throw std::runtime_error("checkpoint: fsync failed on " + tmp_path);
    }
    return StateWriteStats{Sha256::to_hex(h.finalize()), acc1, acc2};
}

inline void stream_verify_and_load_fibc(const std::string& path,
                                        u64 expected_n,
                                        const std::string& expected_sha256,
                                        u64 expected_mod_m1,
                                        u64 expected_mod_m2,
                                        SlabBigInt& out_slab,
                                        const SlabIoConfig* io_cfg,
                                        SlabDiskTracker* tracker,
                                        size_t win_limbs,
                                        ThreadPool* pool = nullptr) {
    const int fd = ::open(path.c_str(), O_RDONLY | O_NOFOLLOW | O_CLOEXEC);
    if (fd < 0) {
        throw CheckpointVerifyError("checkpoint: open(O_NOFOLLOW) failed for " + path);
    }
    struct FdGuard {
        int fd;
        ~FdGuard() noexcept {
            if (fd >= 0) {
                (void)::close(fd);
            }
        }
    } guard{fd};

    struct stat st {};
    if (::fstat(fd, &st) != 0 || !S_ISREG(st.st_mode)) {
        throw CheckpointVerifyError("checkpoint: state file is not a regular file: " + path);
    }
    if (st.st_size < 24) {
        throw CheckpointVerifyError("checkpoint: truncated FIBC header in " + path);
    }

    uint8_t hdr[24];
    read_exact_fd(fd, hdr, 24U);
    if (hdr[0] != 'F' || hdr[1] != 'I' || hdr[2] != 'B' || hdr[3] != 'C') {
        throw CheckpointVerifyError("checkpoint: bad FIBC magic in " + path);
    }
    if (get_u32_le(hdr + 4) != 1ULL) {
        throw CheckpointVerifyError("checkpoint: unsupported FIBC version in " + path);
    }
    const u64 file_n = get_u64_le(hdr + 8);
    const u64 file_bitlen = get_u64_le(hdr + 16);
    if (file_n != expected_n) {
        throw CheckpointVerifyError("checkpoint: FIBC index mismatch in " + path);
    }
    const u64 exact_bl = estimate_fib_bitlen_exact(expected_n);
    if (file_bitlen != exact_bl) {
        throw CheckpointVerifyError("checkpoint: FIBC bitlen mismatch in " + path);
    }
    const u64 num_limbs = (file_bitlen == 0ULL) ? 0ULL : ((file_bitlen - 1ULL) / 64ULL + 1ULL);
    if (static_cast<u64>(st.st_size) != 24ULL + num_limbs * 8ULL) {
        throw CheckpointVerifyError("checkpoint: FIBC file size mismatch in " + path);
    }

    out_slab.clear();
    if (io_cfg != nullptr && !io_cfg->spill_dir.empty() && num_limbs > 0ULL) {
        out_slab.init_disk(*io_cfg, tracker, 0);
    }

    Sha256 h;
    h.update(hdr, 24U);

    const detail::FastMod63 fm1(STEP_WITNESS_PRIME_M1);
    const detail::FastMod63 fm2(STEP_WITNESS_PRIME_M2);
    const std::vector<u64> witness_primes = {STEP_WITNESS_PRIME_M1, STEP_WITNESS_PRIME_M2};
    u64 pow1 = 1ULL;
    u64 acc1 = 0ULL;
    u64 pow2 = 1ULL;
    u64 acc2 = 0ULL;

    const size_t w = std::max<size_t>(64U, std::min<size_t>(win_limbs, STREAM_WINDOW_LIMBS));
    const size_t alloc_w =
        static_cast<size_t>(std::min<u64>(static_cast<u64>(w), std::max<u64>(1ULL, num_limbs)));
    HugeU64Vec limb_buf = HugeU64Vec::alloc_uninit(alloc_w);
    std::vector<uint8_t> byte_buf;
    if constexpr (std::endian::native != std::endian::little) {
        byte_buf.resize(alloc_w * 8U);
    }
    u64 top_limb = 0ULL;

    for (u64 off = 0; off < num_limbs; off += w) {
        const size_t batch =
            static_cast<size_t>(std::min<u64>(static_cast<u64>(w), num_limbs - off));
        if constexpr (std::endian::native == std::endian::little) {
            auto* raw = reinterpret_cast<uint8_t*>(limb_buf.data());
            read_exact_fd(fd, raw, batch * 8U);
            h.update(raw, batch * 8U);
        } else {
            read_exact_fd(fd, byte_buf.data(), batch * 8U);
            h.update(byte_buf.data(), batch * 8U);
            for (size_t i = 0; i < batch; ++i) {
                limb_buf[i] = get_u64_le(byte_buf.data() + i * 8U);
            }
        }
        const auto chunk_res =
            detail::mod_limbs_multi_fast(limb_buf.data(), batch, witness_primes, pool);
        acc1 += fm1.mul(chunk_res[0], pow1);
        if (acc1 >= fm1.p) {
            acc1 -= fm1.p;
        }
        acc2 += fm2.mul(chunk_res[1], pow2);
        if (acc2 >= fm2.p) {
            acc2 -= fm2.p;
        }
        if (off + batch < num_limbs) {
            pow1 = fm1.mul(pow1, fm1.pow(fm1.r1, static_cast<u64>(batch)));
            pow2 = fm2.mul(pow2, fm2.pow(fm2.r1, static_cast<u64>(batch)));
        }
        out_slab.write_window(off, limb_buf.data(), batch);
        if (off + batch == num_limbs) {
            top_limb = limb_buf[batch - 1U];
        }
    }
    out_slab.set_logical_limbs(num_limbs);

    if (num_limbs > 0ULL) {
        const u64 got_bl = 64ULL * (num_limbs - 1ULL) +
                           static_cast<u64>(64U - static_cast<u32>(std::countl_zero(top_limb)));
        if (top_limb == 0ULL || got_bl != file_bitlen) {
            out_slab.clear();
            throw CheckpointVerifyError("checkpoint: FIBC top limb bitlen mismatch");
        }
    }

    if (Sha256::to_hex(h.finalize()) != expected_sha256) {
        out_slab.clear();
        throw CheckpointVerifyError("checkpoint: FIBC SHA-256 mismatch for " + path);
    }
    if (acc1 != expected_mod_m1 || acc2 != expected_mod_m2) {
        out_slab.clear();
        throw CheckpointVerifyError("checkpoint: FIBC witness residue mismatch for " + path);
    }
}

class FlatJsonReader {
public:
    explicit FlatJsonReader(std::string_view src) noexcept : src_(src) {}

    CheckpointManifest parse_manifest() {
        CheckpointManifest m;
        skip_ws();
        expect_char('{');
        skip_ws();
        if (pos_ < src_.size() && src_[pos_] == '}') {
            ++pos_;
            return m;
        }
        while (true) {
            skip_ws();
            const std::string key = parse_str();
            skip_ws();
            expect_char(':');
            skip_ws();
            if (key == "checkpoint_version") {
                m.checkpoint_version = parse_str();
            } else if (key == "target_n") {
                m.target_n = parse_u64();
            } else if (key == "step_m") {
                m.step_m = parse_u64();
            } else if (key == "bit_index") {
                m.bit_index = parse_u64();
            } else if (key == "state_repr") {
                m.state_repr = parse_str();
            } else if (key == "state_a_sha256") {
                m.state_a_sha256 = parse_str();
            } else if (key == "state_b_sha256") {
                m.state_b_sha256 = parse_str();
            } else if (key == "parent_cassini_ok") {
                m.parent_cassini_ok = parse_bool();
            } else if (key == "state_a_mod_m1") {
                m.state_a_mod_m1 = parse_u64();
            } else if (key == "state_a_mod_m2") {
                m.state_a_mod_m2 = parse_u64();
            } else if (key == "state_b_mod_m1") {
                m.state_b_mod_m1 = parse_u64();
            } else if (key == "state_b_mod_m2") {
                m.state_b_mod_m2 = parse_u64();
            } else if (key == "manifest_sha256") {
                m.manifest_sha256 = parse_str();
            } else if (key == "ed25519_pubkey") {
                m.ed25519_pubkey = parse_str();
            } else if (key == "ed25519_sig") {
                m.ed25519_sig = parse_str();
            } else {
                throw CheckpointVerifyError("checkpoint.json: unexpected field '" + key + "'");
            }
            skip_ws();
            if (pos_ >= src_.size()) {
                throw CheckpointVerifyError("checkpoint.json: unterminated object");
            }
            if (src_[pos_] == '}') {
                ++pos_;
                break;
            }
            expect_char(',');
        }
        skip_ws();
        if (pos_ != src_.size()) {
            throw CheckpointVerifyError("checkpoint.json: trailing garbage");
        }
        return m;
    }

private:
    void skip_ws() noexcept {
        while (pos_ < src_.size() &&
               std::isspace(static_cast<unsigned char>(src_[pos_])) != 0) {
            ++pos_;
        }
    }

    void expect_char(char c) {
        if (pos_ >= src_.size() || src_[pos_] != c) {
            throw CheckpointVerifyError("checkpoint.json: malformed syntax");
        }
        ++pos_;
    }

    std::string parse_str() {
        expect_char('"');
        std::string out;
        while (pos_ < src_.size()) {
            const char c = src_[pos_++];
            if (c == '"') {
                return out;
            }
            if (c == '\\') {
                if (pos_ >= src_.size()) {
                    throw CheckpointVerifyError("checkpoint.json: unterminated escape");
                }
                const char e = src_[pos_++];
                if (e == '"' || e == '\\' || e == '/') {
                    out.push_back(e);
                } else {
                    throw CheckpointVerifyError("checkpoint.json: unsupported escape");
                }
            } else {
                out.push_back(c);
            }
        }
        throw CheckpointVerifyError("checkpoint.json: unterminated string");
    }

    u64 parse_u64() {
        if (pos_ >= src_.size() || src_[pos_] < '0' || src_[pos_] > '9') {
            throw CheckpointVerifyError("checkpoint.json: expected uint64");
        }
        u64 val = 0ULL;
        const size_t start = pos_;
        while (pos_ < src_.size() && src_[pos_] >= '0' && src_[pos_] <= '9') {
            const u64 d = static_cast<u64>(src_[pos_++] - '0');
            if (val > (std::numeric_limits<u64>::max() - d) / 10ULL) {
                throw CheckpointVerifyError("checkpoint.json: uint64 overflow");
            }
            val = val * 10ULL + d;
        }
        if (pos_ - start > 1U && src_[start] == '0') {
            throw CheckpointVerifyError("checkpoint.json: leading zero");
        }
        return val;
    }

    bool parse_bool() {
        if (src_.substr(pos_, 4U) == "true") {
            pos_ += 4U;
            return true;
        }
        if (src_.substr(pos_, 5U) == "false") {
            pos_ += 5U;
            return false;
        }
        throw CheckpointVerifyError("checkpoint.json: expected boolean");
    }

    std::string_view src_;
    size_t pos_{0};
};

}  // namespace ckpt_detail

class CheckpointDirLock {
public:
    explicit CheckpointDirLock(const std::string& dir) : dir_(dir) {
        const int dfd = ckpt_detail::open_dir_nofollow(dir_, true);
        (void)::close(dfd);

        lock_path_ = dir_ + "/.fibtitan.lock";
        fd_ = ::open(lock_path_.c_str(), O_CREAT | O_RDWR | O_NOFOLLOW | O_CLOEXEC, 0600);
        if (fd_ < 0) {
            throw CheckpointLockError("checkpoint: unable to open .fibtitan.lock");
        }
        if (::flock(fd_, LOCK_EX | LOCK_NB) != 0) {
            (void)::close(fd_);
            fd_ = -1;
            throw CheckpointLockError("checkpoint: directory is locked by another process");
        }
    }

    CheckpointDirLock(const CheckpointDirLock&) = delete;
    CheckpointDirLock& operator=(const CheckpointDirLock&) = delete;

    CheckpointDirLock(CheckpointDirLock&& other) noexcept
        : dir_(std::move(other.dir_)), lock_path_(std::move(other.lock_path_)), fd_(other.fd_) {
        other.fd_ = -1;
    }

    CheckpointDirLock& operator=(CheckpointDirLock&& other) noexcept {
        if (this != &other) {
            release();
            dir_ = std::move(other.dir_);
            lock_path_ = std::move(other.lock_path_);
            fd_ = other.fd_;
            other.fd_ = -1;
        }
        return *this;
    }

    ~CheckpointDirLock() noexcept {
        release();
    }

    void release() noexcept {
        if (fd_ >= 0) {
            (void)::flock(fd_, LOCK_UN);
            (void)::close(fd_);
            fd_ = -1;
            if (!lock_path_.empty()) {
                (void)::unlink(lock_path_.c_str());
            }
        }
    }

private:
    std::string dir_;
    std::string lock_path_;
    int fd_{-1};
};

[[nodiscard]] inline CheckpointManifest parse_checkpoint_json_file(const std::string& json_path) {
    const int fd = ::open(json_path.c_str(), O_RDONLY | O_NOFOLLOW | O_CLOEXEC);
    if (fd < 0) {
        throw CheckpointVerifyError("checkpoint: unable to open checkpoint.json (O_NOFOLLOW)");
    }
    struct FdGuard {
        int fd;
        ~FdGuard() noexcept {
            if (fd >= 0) {
                (void)::close(fd);
            }
        }
    } guard{fd};

    struct stat st {};
    if (::fstat(fd, &st) != 0 || !S_ISREG(st.st_mode)) {
        throw CheckpointVerifyError("checkpoint: checkpoint.json is not a regular file");
    }
    if (st.st_size <= 0 || st.st_size > 8192) {
        throw CheckpointVerifyError("checkpoint: checkpoint.json size out of bounds");
    }

    std::string content(static_cast<size_t>(st.st_size), '\0');
    ckpt_detail::read_exact_fd(fd, reinterpret_cast<uint8_t*>(content.data()), content.size());
    return ckpt_detail::FlatJsonReader(content).parse_manifest();
}

inline CheckpointManifest write_checkpoint_atomic(const std::string& dir,
                                                  u64 target_n,
                                                  u64 step_m,
                                                  u64 bit_index,
                                                  const SlabBigInt& state_a,
                                                  const SlabBigInt& state_b,
                                                  bool parent_cassini_ok,
                                                  size_t win_limbs = STREAM_WINDOW_LIMBS,
                                                  ThreadPool* pool = nullptr) {
    const int dfd = ckpt_detail::open_dir_nofollow(dir, true);
    (void)::close(dfd);

    const std::string tmp_a = dir + "/state_a.fibc.tmp";
    const std::string tmp_b = dir + "/state_b.fibc.tmp";
    const std::string tmp_j = dir + "/checkpoint.json.tmp";
    const std::string dst_a = dir + "/state_a.fibc";
    const std::string dst_b = dir + "/state_b.fibc";
    const std::string dst_j = dir + "/checkpoint.json";

    struct TmpCleaner {
        std::string a;
        std::string b;
        std::string j;
        bool armed{true};
        ~TmpCleaner() noexcept {
            if (armed) {
                ckpt_detail::punch_and_unlink(a);
                ckpt_detail::punch_and_unlink(b);
                ckpt_detail::punch_and_unlink(j);
            }
        }
    } cleaner{tmp_a, tmp_b, tmp_j, true};

    const auto st_a =
        ckpt_detail::write_slab_to_fibc_tmp(tmp_a, step_m, state_a, win_limbs, pool);
    const auto st_b =
        ckpt_detail::write_slab_to_fibc_tmp(tmp_b, step_m + 1ULL, state_b, win_limbs, pool);

    if (::rename(tmp_a.c_str(), dst_a.c_str()) != 0 ||
        ::rename(tmp_b.c_str(), dst_b.c_str()) != 0) {
        throw std::runtime_error("checkpoint: atomic rename of state files failed");
    }

    CheckpointManifest m;
    m.checkpoint_version = "fibtitan-ckpt-v1";
    m.target_n = target_n;
    m.step_m = step_m;
    m.bit_index = bit_index;
    m.state_repr = "pair_F_Fp1";
    m.state_a_sha256 = st_a.sha256_hex;
    m.state_b_sha256 = st_b.sha256_hex;
    m.parent_cassini_ok = parent_cassini_ok;
    m.state_a_mod_m1 = st_a.mod_m1;
    m.state_a_mod_m2 = st_a.mod_m2;
    m.state_b_mod_m1 = st_b.mod_m1;
    m.state_b_mod_m2 = st_b.mod_m2;
    m.manifest_sha256 = compute_checkpoint_manifest_sha256(m);

    const std::string json = serialize_checkpoint_json(m);
    (void)::unlink(tmp_j.c_str());
    const int jfd =
        ::open(tmp_j.c_str(), O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0600);
    if (jfd < 0) {
        throw std::runtime_error("checkpoint: failed creating checkpoint.json.tmp");
    }
    try {
        ckpt_detail::write_all_fd(jfd, reinterpret_cast<const uint8_t*>(json.data()), json.size());
        if (::fsync(jfd) != 0) {
            throw std::runtime_error("checkpoint: fsync failed on checkpoint.json.tmp");
        }
    } catch (...) {
        (void)::close(jfd);
        throw;
    }
    (void)::close(jfd);

    if (::rename(tmp_j.c_str(), dst_j.c_str()) != 0) {
        throw std::runtime_error("checkpoint: atomic rename of checkpoint.json failed");
    }
    cleaner.armed = false;
    ckpt_detail::fsync_dir(dir);
    return m;
}

inline void load_and_verify_checkpoint(const std::string& dir,
                                       u64 expected_target_n,
                                       SlabBigInt& out_state_a,
                                       SlabBigInt& out_state_b,
                                       CheckpointManifest& out_manifest,
                                       const SlabIoConfig* io_cfg = nullptr,
                                       SlabDiskTracker* tracker = nullptr,
                                       size_t win_limbs = STREAM_WINDOW_LIMBS,
                                       ThreadPool* pool = nullptr) {
    const int dfd = ckpt_detail::open_dir_nofollow(dir, false);
    (void)::close(dfd);

    CheckpointManifest m = parse_checkpoint_json_file(dir + "/checkpoint.json");

    if (m.checkpoint_version != "fibtitan-ckpt-v1") {
        throw CheckpointVerifyError("checkpoint: invalid checkpoint_version");
    }
    if (m.target_n != expected_target_n) {
        throw CheckpointVerifyError("checkpoint: target_n mismatch");
    }
    if (m.bit_index == 0ULL || m.bit_index >= 64ULL || m.step_m == 0ULL ||
        m.step_m != (expected_target_n >> m.bit_index)) {
        throw CheckpointVerifyError("checkpoint: step_m inconsistent with target_n >> bit_index");
    }
    if (m.state_repr != "pair_F_Fp1" && m.state_repr != "pair_F_Fm1" &&
        m.state_repr != "pair_F_L") {
        throw CheckpointVerifyError("checkpoint: unsupported state_repr");
    }
    if (m.state_repr != "pair_F_Fp1") {
        throw CheckpointVerifyError("checkpoint: worker resume requires state_repr pair_F_Fp1");
    }
    if (!m.parent_cassini_ok) {
        throw CheckpointVerifyError("checkpoint: parent_cassini_ok is false");
    }
    if (!ckpt_detail::is_lower_hex(m.state_a_sha256, 64U) ||
        !ckpt_detail::is_lower_hex(m.state_b_sha256, 64U) ||
        !ckpt_detail::is_lower_hex(m.manifest_sha256, 64U)) {
        throw CheckpointVerifyError("checkpoint: invalid hex digest in manifest");
    }
    const bool has_pub = !m.ed25519_pubkey.empty();
    const bool has_sig = !m.ed25519_sig.empty();
    if (has_pub != has_sig) {
        throw CheckpointVerifyError("checkpoint: partial ed25519_pubkey/ed25519_sig pair");
    }
    if (has_pub && (!ckpt_detail::is_lower_hex(m.ed25519_pubkey, 64U) ||
                    !ckpt_detail::is_lower_hex(m.ed25519_sig, 128U))) {
        throw CheckpointVerifyError("checkpoint: invalid ed25519 hex encoding");
    }

    if (compute_checkpoint_manifest_sha256(m) != m.manifest_sha256) {
        throw CheckpointVerifyError("checkpoint: manifest_sha256 mismatch");
    }

    // Verify independent oracle residues mod (M1, M2) and Cassini mod M1
    const u64 exp_a_m1 = fast_doubling_mod_u64(m.step_m, STEP_WITNESS_PRIME_M1);
    const u64 exp_a_m2 = fast_doubling_mod_u64(m.step_m, STEP_WITNESS_PRIME_M2);
    const u64 exp_b_m1 = fast_doubling_mod_u64(m.step_m + 1ULL, STEP_WITNESS_PRIME_M1);
    const u64 exp_b_m2 = fast_doubling_mod_u64(m.step_m + 1ULL, STEP_WITNESS_PRIME_M2);
    if (m.state_a_mod_m1 != exp_a_m1 || m.state_a_mod_m2 != exp_a_m2 ||
        m.state_b_mod_m1 != exp_b_m1 || m.state_b_mod_m2 != exp_b_m2) {
        throw CheckpointVerifyError("checkpoint: state witness residue mismatch mod (M1, M2)");
    }

    const u64 a = m.state_a_mod_m1;
    const u64 b = m.state_b_mod_m1;
    const u64 b_minus_a = (b >= a) ? (b - a) : (b + (STEP_WITNESS_PRIME_M1 - a));
    const u64 p1 = static_cast<u64>(
        (static_cast<u128>(b) * static_cast<u128>(b_minus_a)) %
        static_cast<u128>(STEP_WITNESS_PRIME_M1));
    const u64 p2 = static_cast<u64>(
        (static_cast<u128>(a) * static_cast<u128>(a)) %
        static_cast<u128>(STEP_WITNESS_PRIME_M1));
    const u64 lhs = (p1 >= p2) ? (p1 - p2) : (p1 + (STEP_WITNESS_PRIME_M1 - p2));
    const u64 rhs = ((m.step_m & 1ULL) == 0ULL) ? 1ULL : (STEP_WITNESS_PRIME_M1 - 1ULL);
    if (lhs != rhs) {
        throw CheckpointVerifyError("checkpoint: Cassini identity failed mod M1");
    }

    ckpt_detail::stream_verify_and_load_fibc(
        dir + "/state_a.fibc", m.step_m, m.state_a_sha256, m.state_a_mod_m1, m.state_a_mod_m2,
        out_state_a, io_cfg, tracker, win_limbs, pool);
    try {
        ckpt_detail::stream_verify_and_load_fibc(
            dir + "/state_b.fibc", m.step_m + 1ULL, m.state_b_sha256, m.state_b_mod_m1,
            m.state_b_mod_m2, out_state_b, io_cfg, tracker, win_limbs, pool);
    } catch (...) {
        out_state_a.clear();
        throw;
    }

    out_manifest = std::move(m);
}

inline void cleanup_checkpoint_tmp_and_lock(const std::string& dir) noexcept {
    if (dir.empty()) {
        return;
    }
    ckpt_detail::punch_and_unlink(dir + "/state_a.fibc.tmp");
    ckpt_detail::punch_and_unlink(dir + "/state_b.fibc.tmp");
    ckpt_detail::punch_and_unlink(dir + "/checkpoint.json.tmp");
    ckpt_detail::punch_and_unlink(dir + "/.fibtitan.lock");
    ckpt_detail::fsync_dir(dir);
}

inline void purge_checkpoint_dir(const std::string& dir) noexcept {
    if (dir.empty()) {
        return;
    }
    ckpt_detail::punch_and_unlink(dir + "/state_a.fibc");
    ckpt_detail::punch_and_unlink(dir + "/state_b.fibc");
    ckpt_detail::punch_and_unlink(dir + "/checkpoint.json");
    ckpt_detail::punch_and_unlink(dir + "/.fibtitan.lock");
    ckpt_detail::punch_and_unlink(dir + "/state_a.fibc.tmp");
    ckpt_detail::punch_and_unlink(dir + "/state_b.fibc.tmp");
    ckpt_detail::punch_and_unlink(dir + "/checkpoint.json.tmp");
    ckpt_detail::fsync_dir(dir);
}

}  // namespace titan::common
