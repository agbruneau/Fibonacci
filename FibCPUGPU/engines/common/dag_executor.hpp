#pragma once

#include <algorithm>
#include <array>
#include <bit>
#include <cctype>
#include <cerrno>
#include <chrono>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <exception>
#include <fstream>
#include <functional>
#include <iostream>
#include <memory>
#include <new>
#include <sstream>
#include <stdexcept>
#include <string>
#include <thread>
#include <type_traits>
#include <unordered_map>
#include <utility>
#include <vector>

#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#include <sys/stat.h>
#else
#include <fcntl.h>
#include <sys/stat.h>
#include <unistd.h>
#if defined(__linux__)
#include <sys/mman.h>
#include <sys/vfs.h>
#endif
#endif

#include "fibc_io.hpp"
#include "garner_192.hpp"
#include "mul_sub.hpp"
#include "ntt_cpu_3p64.hpp"
#include "protocol_jsonl.hpp"
#include "sha256_cpuid.hpp"
#include "transform_cache.hpp"

namespace fib::common {

inline constexpr uint64_t kMaxDagSmallN = 93ULL;
inline constexpr uint64_t kMaxDagAddDelta = 64ULL;

enum class DagOp {
    Small,
    Double,
    DoubleAdd1,
    AddDelta,
    Triple,
    Quintuple,
};

[[nodiscard]] inline const char* dag_op_name(DagOp op) noexcept {
    switch (op) {
    case DagOp::Small:
        return "SMALL";
    case DagOp::Double:
        return "DOUBLE";
    case DagOp::DoubleAdd1:
        return "DOUBLE_ADD1";
    case DagOp::AddDelta:
        return "ADD_DELTA";
    case DagOp::Triple:
        return "TRIPLE";
    case DagOp::Quintuple:
        return "QUINTUPLE";
    }
    return "UNKNOWN";
}

struct DagNode {
    int id = 0;
    uint64_t n = 0ULL;
    DagOp op = DagOp::Small;
    int parent = -1;
    uint64_t delta = 0ULL;
    int ref_count = 0;
    uint64_t expected_bitlen = 0ULL;
    bool is_target = false;
    std::vector<int> target_slots;
    std::vector<uint64_t> out_offsets;
};

struct DagOutputItem {
    int request_index = 0;
    uint64_t n = 0ULL;
    uint64_t bitlen = 0ULL;
    uint64_t limbs = 0ULL;
    uint64_t frame_bytes = 0ULL;
    uint64_t offset = 0ULL;
};

struct DagPlan {
    int schema_version = 0;
    bool preserve_order = true;
    int requested_count = 0;
    uint64_t total_bytes = 0ULL;
    uint64_t total_bits = 0ULL;
    int max_live_nodes = 0;
    std::vector<DagNode> nodes;
    std::vector<DagOutputItem> output_items;
    std::string plan_sha256;
};

struct LocalFFTCacheStats {
    uint64_t forward_transforms = 0ULL;
    uint64_t inverse_transforms = 0ULL;
    uint64_t cache_hits = 0ULL;
};

// Allocator for multi-GiB DAG limb vectors:
// - Uses mmap + MADV_HUGEPAGE on Linux (>= 2 MiB) so large buffers fault 2 MiB THPs in parallel
//   and return physical memory immediately on munmap without glibc arena fragmentation.
// - Default-constructs uint64_t without zero-fill (0.02 ms vs 2.23 s for 8.68 GiB std::vector!).
template <typename T>
class MmapThpNoInitAlloc {
public:
    using value_type = T;

    template <typename U>
    struct rebind {
        using other = MmapThpNoInitAlloc<U>;
    };

    MmapThpNoInitAlloc() noexcept = default;
    template <typename U>
    MmapThpNoInitAlloc(const MmapThpNoInitAlloc<U>&) noexcept {}

    [[nodiscard]] T* allocate(size_t n) {
        if (n == 0ULL) {
            return nullptr;
        }
        if (n > static_cast<size_t>(-1) / sizeof(T)) {
            throw std::bad_alloc();
        }
        const size_t bytes = n * sizeof(T);
#if defined(__linux__)
        if (bytes >= 2ULL * 1024ULL * 1024ULL) {
            const size_t aligned = ((bytes + size_t{4095}) / size_t{4096}) * size_t{4096};
            void* p = ::mmap(nullptr, aligned, PROT_READ | PROT_WRITE,
                             MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
            if (p == MAP_FAILED) {
                throw std::bad_alloc();
            }
#if defined(MADV_HUGEPAGE)
            (void)::madvise(p, aligned, MADV_HUGEPAGE);
#endif
            return static_cast<T*>(p);
        }
#endif
        return static_cast<T*>(::operator new(bytes));
    }

    void deallocate(T* p, size_t n) noexcept {
        if (p == nullptr) {
            return;
        }
#if defined(__linux__)
        const size_t bytes = n * sizeof(T);
        if (bytes >= 2ULL * 1024ULL * 1024ULL) {
            const size_t aligned = ((bytes + size_t{4095}) / size_t{4096}) * size_t{4096};
            (void)::munmap(p, aligned);
            return;
        }
#else
        (void)n;
#endif
        ::operator delete(p);
    }

    template <typename U>
    void construct(U* ptr) noexcept(std::is_nothrow_default_constructible_v<U>) {
        ::new (static_cast<void*>(ptr)) U;
    }

    template <typename U, typename... Args>
    void construct(U* ptr, Args&&... args) {
        ::new (static_cast<void*>(ptr)) U(std::forward<Args>(args)...);
    }

    template <typename U>
    bool operator==(const MmapThpNoInitAlloc<U>&) const noexcept {
        return true;
    }
    template <typename U>
    bool operator!=(const MmapThpNoInitAlloc<U>&) const noexcept {
        return false;
    }
};

using DagVec = std::vector<uint64_t, MmapThpNoInitAlloc<uint64_t>>;

struct DagPairState {
    DagVec f;
    DagVec l;
};

// -----------------------------------------------------------------------------
// Minimal strict JSON reader for --plan wire files (zero third-party deps).
// -----------------------------------------------------------------------------

namespace detail_json {

struct JsonValue {
    enum class Kind { Null, Bool, Number, String, Array, Object };
    Kind kind = Kind::Null;
    bool bool_val = false;
    uint64_t uint_val = 0ULL;
    int64_t int_val = 0LL;
    bool is_signed_neg = false;
    std::string str_val;
    std::vector<JsonValue> arr_val;
    std::unordered_map<std::string, JsonValue> obj_val;

    [[nodiscard]] const JsonValue* find(const char* key) const noexcept {
        if (kind != Kind::Object) {
            return nullptr;
        }
        auto it = obj_val.find(key);
        return (it == obj_val.end()) ? nullptr : &it->second;
    }
};

class Parser {
public:
    explicit Parser(const std::string& s) noexcept : s_(s) {}

    [[nodiscard]] bool parse_root(JsonValue& out, std::string& err) {
        skip_ws();
        if (!parse_value(out, 0, err)) {
            return false;
        }
        skip_ws();
        if (pos_ != s_.size()) {
            err = "trailing bytes in JSON plan";
            return false;
        }
        return true;
    }

private:
    void skip_ws() noexcept {
        while (pos_ < s_.size() && std::isspace(static_cast<unsigned char>(s_[pos_]))) {
            ++pos_;
        }
    }

    bool parse_value(JsonValue& out, int depth, std::string& err) {
        if (depth > 32) {
            err = "JSON plan nesting too deep";
            return false;
        }
        skip_ws();
        if (pos_ >= s_.size()) {
            err = "unexpected EOF in JSON plan";
            return false;
        }
        const char ch = s_[pos_];
        if (ch == '{') {
            return parse_object(out, depth + 1, err);
        }
        if (ch == '[') {
            return parse_array(out, depth + 1, err);
        }
        if (ch == '"') {
            out.kind = JsonValue::Kind::String;
            return parse_string(out.str_val, err);
        }
        if (ch == 't' && s_.compare(pos_, 4ULL, "true") == 0) {
            pos_ += 4ULL;
            out.kind = JsonValue::Kind::Bool;
            out.bool_val = true;
            return true;
        }
        if (ch == 'f' && s_.compare(pos_, 5ULL, "false") == 0) {
            pos_ += 5ULL;
            out.kind = JsonValue::Kind::Bool;
            out.bool_val = false;
            return true;
        }
        if (ch == 'n' && s_.compare(pos_, 4ULL, "null") == 0) {
            pos_ += 4ULL;
            out.kind = JsonValue::Kind::Null;
            return true;
        }
        if (ch == '-' || (ch >= '0' && ch <= '9')) {
            return parse_number(out, err);
        }
        err = std::string("unexpected char in JSON plan: ") + ch;
        return false;
    }

    bool parse_string(std::string& out, std::string& err) {
        if (s_[pos_] != '"') {
            err = "expected JSON string";
            return false;
        }
        ++pos_;
        out.clear();
        while (pos_ < s_.size()) {
            const char c = s_[pos_++];
            if (c == '"') {
                return true;
            }
            if (c == '\\') {
                if (pos_ >= s_.size()) {
                    err = "unterminated escape in JSON string";
                    return false;
                }
                const char esc = s_[pos_++];
                switch (esc) {
                case '"':
                case '\\':
                case '/':
                    out.push_back(esc);
                    break;
                case 'b':
                    out.push_back('\b');
                    break;
                case 'f':
                    out.push_back('\f');
                    break;
                case 'n':
                    out.push_back('\n');
                    break;
                case 'r':
                    out.push_back('\r');
                    break;
                case 't':
                    out.push_back('\t');
                    break;
                default:
                    err = "unsupported JSON string escape";
                    return false;
                }
                continue;
            }
            out.push_back(c);
        }
        err = "unterminated JSON string";
        return false;
    }

    bool parse_number(JsonValue& out, std::string& err) {
        const size_t start = pos_;
        bool neg = false;
        if (s_[pos_] == '-') {
            neg = true;
            ++pos_;
        }
        if (pos_ >= s_.size() || !std::isdigit(static_cast<unsigned char>(s_[pos_]))) {
            err = "invalid JSON number";
            return false;
        }
        while (pos_ < s_.size() && std::isdigit(static_cast<unsigned char>(s_[pos_]))) {
            ++pos_;
        }
        bool is_float = false;
        if (pos_ < s_.size() && s_[pos_] == '.') {
            is_float = true;
            ++pos_;
            while (pos_ < s_.size() && std::isdigit(static_cast<unsigned char>(s_[pos_]))) {
                ++pos_;
            }
        }
        if (pos_ < s_.size() && (s_[pos_] == 'e' || s_[pos_] == 'E')) {
            is_float = true;
            ++pos_;
            if (pos_ < s_.size() && (s_[pos_] == '+' || s_[pos_] == '-')) {
                ++pos_;
            }
            while (pos_ < s_.size() && std::isdigit(static_cast<unsigned char>(s_[pos_]))) {
                ++pos_;
            }
        }
        const std::string tok = s_.substr(start, pos_ - start);
        out.kind = JsonValue::Kind::Number;
        out.is_signed_neg = neg;
        if (is_float) {
            out.uint_val = 0ULL;
            out.int_val = 0LL;
            return true;
        }
        errno = 0;
        if (neg) {
            char* endp = nullptr;
            const long long iv = std::strtoll(tok.c_str(), &endp, 10);
            if (errno != 0 || endp != tok.c_str() + tok.size()) {
                err = "signed JSON integer out of range";
                return false;
            }
            out.int_val = static_cast<int64_t>(iv);
            out.uint_val = 0ULL;
        } else {
            char* endp = nullptr;
            const unsigned long long uv = std::strtoull(tok.c_str(), &endp, 10);
            if (errno != 0 || endp != tok.c_str() + tok.size()) {
                err = "unsigned JSON integer out of range";
                return false;
            }
            out.uint_val = static_cast<uint64_t>(uv);
            out.int_val = (uv <= static_cast<unsigned long long>(INT64_MAX)) ? static_cast<int64_t>(uv) : 0LL;
        }
        return true;
    }

    bool parse_array(JsonValue& out, int depth, std::string& err) {
        out.kind = JsonValue::Kind::Array;
        ++pos_;
        skip_ws();
        if (pos_ < s_.size() && s_[pos_] == ']') {
            ++pos_;
            return true;
        }
        while (true) {
            JsonValue elem;
            if (!parse_value(elem, depth, err)) {
                return false;
            }
            out.arr_val.push_back(std::move(elem));
            skip_ws();
            if (pos_ >= s_.size()) {
                err = "unterminated JSON array";
                return false;
            }
            if (s_[pos_] == ']') {
                ++pos_;
                return true;
            }
            if (s_[pos_] != ',') {
                err = "expected ',' or ']' in JSON array";
                return false;
            }
            ++pos_;
        }
    }

    bool parse_object(JsonValue& out, int depth, std::string& err) {
        out.kind = JsonValue::Kind::Object;
        ++pos_;
        skip_ws();
        if (pos_ < s_.size() && s_[pos_] == '}') {
            ++pos_;
            return true;
        }
        while (true) {
            skip_ws();
            std::string key;
            if (!parse_string(key, err)) {
                return false;
            }
            skip_ws();
            if (pos_ >= s_.size() || s_[pos_] != ':') {
                err = "expected ':' after JSON object key";
                return false;
            }
            ++pos_;
            JsonValue val;
            if (!parse_value(val, depth, err)) {
                return false;
            }
            out.obj_val.emplace(std::move(key), std::move(val));
            skip_ws();
            if (pos_ >= s_.size()) {
                err = "unterminated JSON object";
                return false;
            }
            if (s_[pos_] == '}') {
                ++pos_;
                return true;
            }
            if (s_[pos_] != ',') {
                err = "expected ',' or '}' in JSON object";
                return false;
            }
            ++pos_;
        }
    }

    const std::string& s_;
    size_t pos_ = 0ULL;
};

[[nodiscard]] inline bool get_u64(const JsonValue& obj, const char* key, uint64_t& out) noexcept {
    const JsonValue* v = obj.find(key);
    if (v == nullptr || v->kind != JsonValue::Kind::Number || v->is_signed_neg) {
        return false;
    }
    out = v->uint_val;
    return true;
}

[[nodiscard]] inline bool get_i32(const JsonValue& obj, const char* key, int& out) noexcept {
    const JsonValue* v = obj.find(key);
    if (v == nullptr || v->kind != JsonValue::Kind::Number) {
        return false;
    }
    if (v->is_signed_neg) {
        if (v->int_val < INT32_MIN || v->int_val > INT32_MAX) {
            return false;
        }
        out = static_cast<int>(v->int_val);
        return true;
    }
    if (v->uint_val > static_cast<uint64_t>(INT32_MAX)) {
        return false;
    }
    out = static_cast<int>(v->uint_val);
    return true;
}

[[nodiscard]] inline bool get_bool(const JsonValue& obj, const char* key, bool& out, bool required) noexcept {
    const JsonValue* v = obj.find(key);
    if (v == nullptr) {
        return !required;
    }
    if (v->kind != JsonValue::Kind::Bool) {
        return false;
    }
    out = v->bool_val;
    return true;
}

[[nodiscard]] inline bool parse_dag_op(const std::string& op_str, DagOp& out) noexcept {
    if (op_str == "SMALL") {
        out = DagOp::Small;
        return true;
    }
    if (op_str == "DOUBLE") {
        out = DagOp::Double;
        return true;
    }
    if (op_str == "DOUBLE_ADD1") {
        out = DagOp::DoubleAdd1;
        return true;
    }
    if (op_str == "ADD_DELTA") {
        out = DagOp::AddDelta;
        return true;
    }
    if (op_str == "TRIPLE") {
        out = DagOp::Triple;
        return true;
    }
    if (op_str == "QUINTUPLE") {
        out = DagOp::Quintuple;
        return true;
    }
    return false;
}

} // namespace detail_json

[[nodiscard]] inline bool parse_dag_plan_bytes(const std::string& raw, DagPlan& out, std::string& err) {
    detail_json::JsonValue root;
    detail_json::Parser parser(raw);
    if (!parser.parse_root(root, err)) {
        return false;
    }
    if (root.kind != detail_json::JsonValue::Kind::Object) {
        err = "DAG plan root must be a JSON object";
        return false;
    }
    if (!detail_json::get_i32(root, "schema_version", out.schema_version) || out.schema_version != 1) {
        err = "unsupported DAG plan schema_version";
        return false;
    }
    if (!detail_json::get_bool(root, "preserve_order", out.preserve_order, false)) {
        err = "invalid preserve_order field";
        return false;
    }
    (void)detail_json::get_i32(root, "requested_count", out.requested_count);
    (void)detail_json::get_u64(root, "total_bytes", out.total_bytes);
    (void)detail_json::get_u64(root, "total_bits", out.total_bits);
    (void)detail_json::get_i32(root, "max_live_nodes", out.max_live_nodes);

    const auto digest = Sha256::hash(raw.data(), raw.size());
    out.plan_sha256 = std::string(Sha256::to_hex(digest).data());

    const auto* nodes_v = root.find("nodes");
    if (nodes_v == nullptr || nodes_v->kind != detail_json::JsonValue::Kind::Array) {
        err = "missing nodes array in DAG plan";
        return false;
    }
    out.nodes.clear();
    out.nodes.reserve(nodes_v->arr_val.size());

    for (size_t i = 0ULL; i < nodes_v->arr_val.size(); ++i) {
        const auto& nv = nodes_v->arr_val[i];
        if (nv.kind != detail_json::JsonValue::Kind::Object) {
            err = "DAG node entry must be an object";
            return false;
        }
        DagNode node{};
        if (!detail_json::get_i32(nv, "id", node.id) || static_cast<size_t>(node.id) != i) {
            err = "DAG node id mismatch";
            return false;
        }
        if (!detail_json::get_u64(nv, "n", node.n)) {
            err = "missing node n";
            return false;
        }
        const auto* op_v = nv.find("op");
        if (op_v == nullptr || op_v->kind != detail_json::JsonValue::Kind::String ||
            !detail_json::parse_dag_op(op_v->str_val, node.op)) {
            err = "invalid node op";
            return false;
        }
        if (!detail_json::get_i32(nv, "parent", node.parent)) {
            err = "missing node parent";
            return false;
        }
        (void)detail_json::get_u64(nv, "delta", node.delta);
        if (!detail_json::get_i32(nv, "ref_count", node.ref_count) || node.ref_count <= 0) {
            err = "invalid node ref_count";
            return false;
        }
        if (!detail_json::get_u64(nv, "expected_bitlen", node.expected_bitlen)) {
            err = "missing expected_bitlen";
            return false;
        }
        if (!detail_json::get_bool(nv, "is_target", node.is_target, false)) {
            err = "invalid is_target";
            return false;
        }
        if (const auto* slots_v = nv.find("target_slots")) {
            if (slots_v->kind == detail_json::JsonValue::Kind::Array) {
                for (const auto& sv : slots_v->arr_val) {
                    if (sv.kind != detail_json::JsonValue::Kind::Number || sv.is_signed_neg) {
                        err = "invalid target_slots element";
                        return false;
                    }
                    node.target_slots.push_back(static_cast<int>(sv.uint_val));
                }
            }
        }
        if (const auto* offs_v = nv.find("out_offsets")) {
            if (offs_v->kind == detail_json::JsonValue::Kind::Array) {
                for (const auto& ov : offs_v->arr_val) {
                    if (ov.kind != detail_json::JsonValue::Kind::Number || ov.is_signed_neg) {
                        err = "invalid out_offsets element";
                        return false;
                    }
                    node.out_offsets.push_back(ov.uint_val);
                }
            }
        }
        if (node.op == DagOp::Small) {
            if (node.parent != -1 || node.n > kMaxDagSmallN) {
                err = "invalid SMALL node invariants";
                return false;
            }
        } else {
            if (node.parent < 0 || node.parent >= node.id) {
                err = "invalid non-topological DAG parent";
                return false;
            }
            if (node.op == DagOp::AddDelta && (node.delta == 0ULL || node.delta > kMaxDagAddDelta)) {
                err = "invalid ADD_DELTA offset";
                return false;
            }
        }
        out.nodes.push_back(std::move(node));
    }
    return true;
}

[[nodiscard]] inline bool parse_dag_plan_file(const std::string& path, DagPlan& out, std::string& err) {
    std::ifstream ifs(path, std::ios::binary);
    if (!ifs.is_open()) {
        err = "failed to open plan file " + path;
        return false;
    }
    std::ostringstream ss;
    ss << ifs.rdbuf();
    if (ifs.bad()) {
        err = "failed to read plan file " + path;
        return false;
    }
    return parse_dag_plan_bytes(ss.str(), out, err);
}

// -----------------------------------------------------------------------------
// Arbitrary-precision unsigned helpers and SMALL(<= 93) exact generator.
// -----------------------------------------------------------------------------

inline void fast_resize_u64_vec(DagVec& v, size_t n) {
    v.resize(n);
}

inline void trim_vec(DagVec& v) noexcept {
    while (!v.empty() && v.back() == 0ULL) {
        v.pop_back();
    }
}

[[nodiscard]] inline int cmp_vec(const DagVec& a, const DagVec& b) noexcept {
    return cmp_limbs(a.data(), a.size(), b.data(), b.size());
}

[[nodiscard]] inline DagVec add_vec(const DagVec& a, const DagVec& b, size_t num_threads = 1ULL) {
    const size_t n = std::max(a.size(), b.size());
    if (n == 0ULL) {
        return {};
    }
    DagVec out;
    fast_resize_u64_vec(out, n + size_t{1});
    if (num_threads <= 1ULL || n < 65536ULL) {
        const size_t len = add_limbs(a.data(), a.size(), b.data(), b.size(), out.data());
        out.resize(len);
        trim_vec(out);
        return out;
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (n + kBlock - 1ULL) / kBlock;
    std::vector<uint8_t> carries(nblk, 0U);
    parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(n, lo + kBlock);
            uint64_t c = 0ULL;
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t av = (i < a.size()) ? a[i] : 0ULL;
                const uint64_t bv = (i < b.size()) ? b[i] : 0ULL;
                const uint64_t s1 = av + bv;
                const uint64_t c1 = (s1 < av) ? 1ULL : 0ULL;
                const uint64_t s2 = s1 + c;
                const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
                out[i] = s2;
                c = c1 + c2;
            }
            carries[blk] = static_cast<uint8_t>(c);
        }
    });
    uint64_t run = 0ULL;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(n, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0ULL; ++i) {
            const uint64_t cur = out[i];
            const uint64_t nxt = cur + run;
            run = (nxt < cur) ? 1ULL : 0ULL;
            out[i] = nxt;
        }
        run += carries[blk];
    }
    out[n] = run;
    trim_vec(out);
    return out;
}

[[nodiscard]] inline DagVec sub_vec(const DagVec& a, const DagVec& b, size_t num_threads = 1ULL) {
    if (cmp_vec(a, b) < 0) {
        throw std::runtime_error("sub_vec underflow");
    }
    if (a.empty()) {
        return {};
    }
    DagVec out;
    fast_resize_u64_vec(out, a.size());
    if (num_threads <= 1ULL || a.size() < 65536ULL) {
        const size_t len = sub_limbs(a.data(), a.size(), b.data(), b.size(), out.data());
        out.resize(len);
        trim_vec(out);
        return out;
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t n = a.size();
    const size_t nblk = (n + kBlock - 1ULL) / kBlock;
    std::vector<uint8_t> borrows(nblk, 0U);
    parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(n, lo + kBlock);
            uint64_t bw = 0ULL;
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t av = a[i];
                const uint64_t bv = (i < b.size()) ? b[i] : 0ULL;
                const uint64_t d1 = av - bv;
                const uint64_t b1 = (av < bv) ? 1ULL : 0ULL;
                const uint64_t d2 = d1 - bw;
                const uint64_t b2 = (d1 < bw) ? 1ULL : 0ULL;
                out[i] = d2;
                bw = b1 + b2;
            }
            borrows[blk] = static_cast<uint8_t>(bw);
        }
    });
    uint64_t run = 0ULL;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(n, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0ULL; ++i) {
            const uint64_t cur = out[i];
            out[i] = cur - run;
            run = (cur < run) ? 1ULL : 0ULL;
        }
        run += borrows[blk];
    }
    trim_vec(out);
    return out;
}

// Computes dst[0..m-1] = (a[0..a_len-1] - dst[0..m-1]) mod 2^(64*m) in-place inside `dst`,
// trims trailing zeros, and returns the borrow out of limb m-1 (0 or 1).
[[nodiscard]] inline int sub_mod_limbs_inplace_parallel(const uint64_t* a, size_t a_len,
                                                        DagVec& dst, size_t m,
                                                        size_t num_threads = 1ULL) {
    if (m == 0ULL) {
        dst.clear();
        return 0;
    }
    if (dst.size() < m) {
        dst.resize(m, 0ULL);
    } else if (dst.size() > m) {
        dst.resize(m);
    }
    a_len = std::min(a_len, m);
    if (num_threads <= 1ULL || m < 65536ULL) {
        uint64_t bw = 0ULL;
        for (size_t i = 0ULL; i < m; ++i) {
            const uint64_t av = (i < a_len) ? a[i] : 0ULL;
            const uint64_t bv = dst[i];
            const uint64_t d1 = av - bv;
            const uint64_t b1 = (av < bv) ? 1ULL : 0ULL;
            const uint64_t d2 = d1 - bw;
            const uint64_t b2 = (d1 < bw) ? 1ULL : 0ULL;
            dst[i] = d2;
            bw = b1 + b2;
        }
        trim_vec(dst);
        return static_cast<int>(bw);
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (m + kBlock - 1ULL) / kBlock;
    std::vector<uint8_t> borrows(nblk, 0U);
    parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(m, lo + kBlock);
            uint64_t bw = 0ULL;
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t av = (i < a_len) ? a[i] : 0ULL;
                const uint64_t bv = dst[i];
                const uint64_t d1 = av - bv;
                const uint64_t b1 = (av < bv) ? 1ULL : 0ULL;
                const uint64_t d2 = d1 - bw;
                const uint64_t b2 = (d1 < bw) ? 1ULL : 0ULL;
                dst[i] = d2;
                bw = b1 + b2;
            }
            borrows[blk] = static_cast<uint8_t>(bw);
        }
    });
    uint64_t run = 0ULL;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(m, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0ULL; ++i) {
            const uint64_t cur = dst[i];
            dst[i] = cur - run;
            run = (cur < run) ? 1ULL : 0ULL;
        }
        run += borrows[blk];
    }
    trim_vec(dst);
    return static_cast<int>(run);
}

// Computes dst[0..m-1] = (a[0..a_len-1] + dst[0..m-1]) mod 2^(64*m) in-place inside `dst`,
// trims trailing zeros, and returns the carry out of limb m-1 (0 or 1).
[[nodiscard]] inline int add_mod_limbs_inplace_parallel(const uint64_t* a, size_t a_len,
                                                        DagVec& dst, size_t m,
                                                        size_t num_threads = 1ULL) {
    if (m == 0ULL) {
        dst.clear();
        return 0;
    }
    if (dst.size() < m) {
        dst.resize(m, 0ULL);
    } else if (dst.size() > m) {
        dst.resize(m);
    }
    a_len = std::min(a_len, m);
    if (num_threads <= 1ULL || m < 65536ULL) {
        uint64_t c = 0ULL;
        for (size_t i = 0ULL; i < m; ++i) {
            const uint64_t av = (i < a_len) ? a[i] : 0ULL;
            const uint64_t bv = dst[i];
            const uint64_t s1 = av + bv;
            const uint64_t c1 = (s1 < av) ? 1ULL : 0ULL;
            const uint64_t s2 = s1 + c;
            const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
            dst[i] = s2;
            c = c1 + c2;
        }
        trim_vec(dst);
        return static_cast<int>(c);
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (m + kBlock - 1ULL) / kBlock;
    std::vector<uint8_t> carries(nblk, 0U);
    parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(m, lo + kBlock);
            uint64_t c = 0ULL;
            for (size_t i = lo; i < hi; ++i) {
                const uint64_t av = (i < a_len) ? a[i] : 0ULL;
                const uint64_t bv = dst[i];
                const uint64_t s1 = av + bv;
                const uint64_t c1 = (s1 < av) ? 1ULL : 0ULL;
                const uint64_t s2 = s1 + c;
                const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
                dst[i] = s2;
                c = c1 + c2;
            }
            carries[blk] = static_cast<uint8_t>(c);
        }
    });
    uint64_t run = 0ULL;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(m, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0ULL; ++i) {
            const uint64_t cur = dst[i];
            const uint64_t nxt = cur + run;
            run = (nxt < cur) ? 1ULL : 0ULL;
            dst[i] = nxt;
        }
        run += carries[blk];
    }
    trim_vec(dst);
    return static_cast<int>(run);
}

inline void add_u64_inplace_vec(DagVec& a, uint64_t val) {
    if (val == 0ULL) {
        return;
    }
    uint64_t carry = val;
    for (size_t i = 0ULL; i < a.size() && carry != 0ULL; ++i) {
        const uint64_t sum = a[i] + carry;
        carry = (sum < a[i]) ? 1ULL : 0ULL;
        a[i] = sum;
    }
    if (carry != 0ULL) {
        a.push_back(carry);
    }
    trim_vec(a);
}

inline void sub_u64_inplace_vec(DagVec& a, uint64_t val) {
    if (val == 0ULL) {
        return;
    }
    uint64_t borrow = val;
    for (size_t i = 0ULL; i < a.size() && borrow != 0ULL; ++i) {
        const uint64_t prev = a[i];
        a[i] = prev - borrow;
        borrow = (prev < borrow) ? 1ULL : 0ULL;
    }
    if (borrow != 0ULL) {
        throw std::runtime_error("sub_u64_inplace_vec underflow");
    }
    trim_vec(a);
}

inline void scale_u64_inplace_parallel(DagVec& a, uint64_t factor, size_t num_threads = 1ULL) {
    if (a.empty() || factor == 1ULL) {
        return;
    }
    if (factor == 0ULL) {
        a.clear();
        return;
    }
    const size_t n = a.size();
    if (num_threads <= 1ULL || n < 65536ULL) {
        uint64_t carry = 0ULL;
        for (size_t i = 0ULL; i < n; ++i) {
#if defined(_MSC_VER) && !defined(__clang__)
            uint64_t hi = 0ULL;
            const uint64_t lo = _umul128(a[i], factor, &hi);
            const uint64_t lo2 = lo + carry;
            a[i] = lo2;
            carry = hi + ((lo2 < lo) ? 1ULL : 0ULL);
#else
            const unsigned __int128 p =
                static_cast<unsigned __int128>(a[i]) * static_cast<unsigned __int128>(factor) + carry;
            a[i] = static_cast<uint64_t>(p);
            carry = static_cast<uint64_t>(p >> 64U);
#endif
        }
        if (carry != 0ULL) {
            a.push_back(carry);
        }
        trim_vec(a);
        return;
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (n + kBlock - 1ULL) / kBlock;
    std::vector<uint64_t> carries(nblk, 0ULL);
    parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(n, lo + kBlock);
            uint64_t carry = 0ULL;
            for (size_t i = lo; i < hi; ++i) {
#if defined(_MSC_VER) && !defined(__clang__)
                uint64_t hiw = 0ULL;
                const uint64_t low = _umul128(a[i], factor, &hiw);
                const uint64_t lo2 = low + carry;
                a[i] = lo2;
                carry = hiw + ((lo2 < low) ? 1ULL : 0ULL);
#else
                const unsigned __int128 p =
                    static_cast<unsigned __int128>(a[i]) * static_cast<unsigned __int128>(factor) +
                    carry;
                a[i] = static_cast<uint64_t>(p);
                carry = static_cast<uint64_t>(p >> 64U);
#endif
            }
            carries[blk] = carry;
        }
    });
    uint64_t run = 0ULL;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(n, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0ULL; ++i) {
            const uint64_t cur = a[i];
            const uint64_t nxt = cur + run;
            run = (nxt < cur) ? 1ULL : 0ULL;
            a[i] = nxt;
        }
        run += carries[blk];
    }
    if (run != 0ULL) {
        a.push_back(run);
    }
    trim_vec(a);
}

inline void add_or_sub_scaled_inplace_parallel(DagVec& dst, const DagVec& src, uint64_t factor,
                                               bool is_add, size_t num_threads = 1ULL) {
    if (src.empty() || factor == 0ULL) {
        return;
    }
    const size_t m = src.size();
    const size_t n = std::max<size_t>(dst.size(), m + size_t{1});
    if (dst.size() < n + size_t{1}) {
        dst.resize(n + size_t{1}, 0ULL);
    }
    if (num_threads <= 1ULL || m < 65536ULL) {
        __int128_t carry = 0;
        for (size_t i = 0ULL; i < m; ++i) {
            const unsigned __int128 sv = static_cast<unsigned __int128>(src[i]) * factor;
            const __int128_t term = is_add ? static_cast<__int128_t>(sv)
                                           : -static_cast<__int128_t>(sv);
            const __int128_t val =
                static_cast<__int128_t>(static_cast<unsigned __int128>(dst[i])) + term + carry;
            const uint64_t lo64 = static_cast<uint64_t>(val);
            dst[i] = lo64;
            carry = (val - static_cast<__int128_t>(static_cast<unsigned __int128>(lo64))) >> 64;
        }
        for (size_t i = m; i < n && carry != 0; ++i) {
            const __int128_t val =
                static_cast<__int128_t>(static_cast<unsigned __int128>(dst[i])) + carry;
            const uint64_t lo64 = static_cast<uint64_t>(val);
            dst[i] = lo64;
            carry = (val - static_cast<__int128_t>(static_cast<unsigned __int128>(lo64))) >> 64;
        }
        if (carry < 0) {
            throw std::runtime_error("add_or_sub_scaled_inplace_parallel underflow");
        }
        dst[n] = static_cast<uint64_t>(carry);
        trim_vec(dst);
        return;
    }
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (m + kBlock - 1ULL) / kBlock;
    std::vector<int64_t> carries(nblk, 0LL);
    parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(m, lo + kBlock);
            __int128_t carry = 0;
            for (size_t i = lo; i < hi; ++i) {
                const unsigned __int128 sv = static_cast<unsigned __int128>(src[i]) * factor;
                const __int128_t term = is_add ? static_cast<__int128_t>(sv)
                                               : -static_cast<__int128_t>(sv);
                const __int128_t val =
                    static_cast<__int128_t>(static_cast<unsigned __int128>(dst[i])) + term + carry;
                const uint64_t lo64 = static_cast<uint64_t>(val);
                dst[i] = lo64;
                carry = (val - static_cast<__int128_t>(static_cast<unsigned __int128>(lo64))) >> 64;
            }
            carries[blk] = static_cast<int64_t>(carry);
        }
    });
    __int128_t run = 0;
    for (size_t blk = 0ULL; blk < nblk; ++blk) {
        const size_t lo = blk * kBlock;
        const size_t hi = std::min(m, lo + kBlock);
        for (size_t i = lo; i < hi && run != 0; ++i) {
            const __int128_t val =
                static_cast<__int128_t>(static_cast<unsigned __int128>(dst[i])) + run;
            const uint64_t lo64 = static_cast<uint64_t>(val);
            dst[i] = lo64;
            run = (val - static_cast<__int128_t>(static_cast<unsigned __int128>(lo64))) >> 64;
        }
        run += static_cast<__int128_t>(carries[blk]);
    }
    for (size_t i = m; i < n && run != 0; ++i) {
        const __int128_t val =
            static_cast<__int128_t>(static_cast<unsigned __int128>(dst[i])) + run;
        const uint64_t lo64 = static_cast<uint64_t>(val);
        dst[i] = lo64;
        run = (val - static_cast<__int128_t>(static_cast<unsigned __int128>(lo64))) >> 64;
    }
    if (run < 0) {
        throw std::runtime_error("add_or_sub_scaled_inplace_parallel underflow");
    }
    dst[n] = static_cast<uint64_t>(run);
    trim_vec(dst);
}

[[nodiscard]] inline DagVec scale_u64_vec(const DagVec& a, uint64_t factor,
                                          size_t num_threads = 1ULL) {
    if (a.empty() || factor == 0ULL) {
        return {};
    }
    DagVec out;
    fast_resize_u64_vec(out, a.size());
    if (num_threads > 1ULL && a.size() >= 65536ULL) {
        parallel_steal(a.size(), 32768ULL, num_threads, [&](size_t s_lo, size_t s_hi) {
            std::memcpy(out.data() + s_lo, a.data() + s_lo, (s_hi - s_lo) * sizeof(uint64_t));
        });
    } else {
        std::memcpy(out.data(), a.data(), a.size() * sizeof(uint64_t));
    }
    scale_u64_inplace_parallel(out, factor, num_threads);
    return out;
}

inline void shr1_vec(DagVec& a, size_t num_threads = 1ULL) noexcept {
    if (a.empty()) {
        return;
    }
    if (num_threads <= 1ULL || a.size() < 65536ULL) {
        const size_t n = shr1_inplace(a.data(), a.size());
        a.resize(n);
        trim_vec(a);
        return;
    }
    const size_t n = a.size();
    constexpr size_t kBlock = 65536ULL;
    const size_t nblk = (n + kBlock - 1ULL) / kBlock;
    std::vector<uint64_t> next_bits(nblk, 0ULL);
    for (size_t blk = 0ULL; blk + 1ULL < nblk; ++blk) {
        next_bits[blk] = a[(blk + 1ULL) * kBlock] << 63U;
    }
    parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
        for (size_t blk = b_lo; blk < b_hi; ++blk) {
            const size_t lo = blk * kBlock;
            const size_t hi = std::min(n, lo + kBlock);
            for (size_t i = lo; i + 1ULL < hi; ++i) {
                a[i] = (a[i] >> 1U) | (a[i + 1ULL] << 63U);
            }
            a[hi - 1ULL] = (a[hi - 1ULL] >> 1U) | next_bits[blk];
        }
    });
    trim_vec(a);
}

[[nodiscard]] inline DagVec shl1_vec(const DagVec& a, size_t num_threads = 1ULL) {
    if (a.empty()) {
        return {};
    }
    const size_t n = a.size();
    DagVec out;
    fast_resize_u64_vec(out, n + size_t{1});
    if (num_threads <= 1ULL || n < 65536ULL) {
        const size_t len = shl_small(a.data(), n, 1U, out.data());
        out.resize(len);
        trim_vec(out);
        return out;
    }
    parallel_steal(n, 32768ULL, num_threads, [&](size_t lo, size_t hi) {
        for (size_t i = lo; i < hi; ++i) {
            const uint64_t prev = (i > 0ULL) ? (a[i - 1ULL] >> 63U) : 0ULL;
            out[i] = (a[i] << 1U) | prev;
        }
    });
    out[n] = a[n - 1ULL] >> 63U;
    trim_vec(out);
    return out;
}

inline void split_at_limbs(const DagVec& a, size_t m_limbs, DagVec& out_lo, DagVec& out_hi,
                           size_t num_threads = 1ULL) {
    const size_t take_lo = std::min(m_limbs, a.size());
    fast_resize_u64_vec(out_lo, take_lo);
    if (num_threads > 1ULL && take_lo >= 65536ULL) {
        parallel_steal(take_lo, 32768ULL, num_threads, [&](size_t s_lo, size_t s_hi) {
            std::memcpy(out_lo.data() + s_lo, a.data() + s_lo, (s_hi - s_lo) * sizeof(uint64_t));
        });
    } else if (take_lo > 0ULL) {
        std::memcpy(out_lo.data(), a.data(), take_lo * sizeof(uint64_t));
    }
    trim_vec(out_lo);
    if (a.size() > m_limbs) {
        const size_t take_hi = a.size() - m_limbs;
        fast_resize_u64_vec(out_hi, take_hi);
        if (num_threads > 1ULL && take_hi >= 65536ULL) {
            parallel_steal(take_hi, 32768ULL, num_threads, [&](size_t s_lo, size_t s_hi) {
                std::memcpy(out_hi.data() + s_lo, a.data() + m_limbs + s_lo,
                            (s_hi - s_lo) * sizeof(uint64_t));
            });
        } else {
            std::memcpy(out_hi.data(), a.data() + m_limbs, take_hi * sizeof(uint64_t));
        }
        trim_vec(out_hi);
    } else {
        out_hi.clear();
    }
}

[[nodiscard]] inline DagVec assemble_shifted(const DagVec& lo, const DagVec& hi, size_t shift_limbs,
                                             size_t num_threads = 1ULL) {
    if (hi.empty()) {
        return lo;
    }
    const size_t hi_end = shift_limbs + hi.size();
    const size_t out_sz = std::max(lo.size(), hi_end) + size_t{1};
    DagVec out;
    fast_resize_u64_vec(out, out_sz);

    // Copy non-overlapping low prefix [0 .. min(lo.size(), shift_limbs)) and zero gap if any.
    const size_t lo_prefix = std::min(lo.size(), shift_limbs);
    if (num_threads > 1ULL && lo_prefix >= 65536ULL) {
        parallel_steal(lo_prefix, 32768ULL, num_threads, [&](size_t s_lo, size_t s_hi) {
            std::memcpy(out.data() + s_lo, lo.data() + s_lo, (s_hi - s_lo) * sizeof(uint64_t));
        });
    } else if (lo_prefix > 0ULL) {
        std::memcpy(out.data(), lo.data(), lo_prefix * sizeof(uint64_t));
    }
    if (lo.size() < shift_limbs) {
        const size_t gap = shift_limbs - lo.size();
        if (num_threads > 1ULL && gap >= 65536ULL) {
            parallel_steal(gap, 32768ULL, num_threads, [&](size_t g_lo, size_t g_hi) {
                std::memset(out.data() + lo.size() + g_lo, 0, (g_hi - g_lo) * sizeof(uint64_t));
            });
        } else {
            std::memset(out.data() + lo.size(), 0, gap * sizeof(uint64_t));
        }
    }
    for (size_t pos = hi_end; pos < out_sz; ++pos) {
        out[pos] = (pos < lo.size()) ? lo[pos] : 0ULL;
    }

    if (num_threads > 1ULL && hi.size() >= 65536ULL) {
        constexpr size_t kBlock = 65536ULL;
        const size_t nblk = (hi.size() + kBlock - 1ULL) / kBlock;
        std::vector<uint8_t> carries(nblk, 0U);
        parallel_steal(nblk, 1ULL, num_threads, [&](size_t b_lo, size_t b_hi) {
            for (size_t blk = b_lo; blk < b_hi; ++blk) {
                const size_t bl = blk * kBlock;
                const size_t bh = std::min(hi.size(), bl + kBlock);
                uint64_t carry = 0ULL;
                for (size_t i = bl; i < bh; ++i) {
                    const size_t pos = shift_limbs + i;
                    const uint64_t dst = (pos < lo.size()) ? lo[pos] : 0ULL;
                    const uint64_t s1 = dst + hi[i];
                    const uint64_t c1 = (s1 < dst) ? 1ULL : 0ULL;
                    const uint64_t s2 = s1 + carry;
                    const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
                    out[pos] = s2;
                    carry = c1 + c2;
                }
                carries[blk] = static_cast<uint8_t>(carry);
            }
        });
        uint64_t run = 0ULL;
        for (size_t blk = 0ULL; blk < nblk; ++blk) {
            const size_t bl = blk * kBlock;
            const size_t bh = std::min(hi.size(), bl + kBlock);
            for (size_t i = bl; i < bh && run != 0ULL; ++i) {
                const uint64_t cur = out[shift_limbs + i];
                out[shift_limbs + i] = cur + run;
                run = (out[shift_limbs + i] < cur) ? 1ULL : 0ULL;
            }
            run += carries[blk];
        }
        for (size_t idx = hi_end; run != 0ULL && idx < out.size(); ++idx) {
            const uint64_t cur = out[idx];
            out[idx] = cur + run;
            run = (out[idx] < cur) ? 1ULL : 0ULL;
        }
        trim_vec(out);
        return out;
    }
    uint64_t carry = 0ULL;
    for (size_t i = 0ULL; i < hi.size(); ++i) {
        const size_t pos = shift_limbs + i;
        const uint64_t dst = (pos < lo.size()) ? lo[pos] : 0ULL;
        const uint64_t s1 = dst + hi[i];
        const uint64_t c1 = (s1 < dst) ? 1ULL : 0ULL;
        const uint64_t s2 = s1 + carry;
        const uint64_t c2 = (s2 < s1) ? 1ULL : 0ULL;
        out[pos] = s2;
        carry = c1 + c2;
    }
    for (size_t idx = hi_end; carry != 0ULL && idx < out.size(); ++idx) {
        const uint64_t cur = out[idx];
        out[idx] = cur + carry;
        carry = (out[idx] < cur) ? 1ULL : 0ULL;
    }
    trim_vec(out);
    return out;
}

// Compute exact (F(n), L(n)) for n <= 93 without ever materializing F(94) in u64.
inline void small_fib_lucas(uint64_t n, DagPairState& out) {
    if (n > kMaxDagSmallN) {
        throw std::invalid_argument("small_fib_lucas index exceeds MaxSmallN=93");
    }
    if (n == 0ULL) {
        out.f.clear();
        out.l = {2ULL};
        return;
    }
    uint64_t prev = 0ULL;
    uint64_t cur = 1ULL;
    for (uint64_t i = 1ULL; i < n; ++i) {
        const uint64_t next = prev + cur;
        prev = cur;
        cur = next;
    }
    out.f = {cur};
    // L(n) = F(n) + 2*F(n-1): L(92) and L(93) require 2 uint64_t limbs cleanly.
    const uint64_t two_prev_lo = prev << 1U;
    const uint64_t two_prev_hi = prev >> 63U;
    const uint64_t l_lo = two_prev_lo + cur;
    const uint64_t l_hi = two_prev_hi + ((l_lo < two_prev_lo) ? 1ULL : 0ULL);
    if (l_hi != 0ULL) {
        out.l = {l_lo, l_hi};
    } else {
        out.l = {l_lo};
    }
}

// -----------------------------------------------------------------------------
// Backend interface + CPU TransformCache backend.
// -----------------------------------------------------------------------------

class IDagBackend {
public:
    virtual ~IDagBackend() = default;

    [[nodiscard]] virtual const char* engine_name() const noexcept = 0;
    [[nodiscard]] virtual std::string vram_tier_name() const { return {}; }

    virtual void reset_tail_zero_status() noexcept {}
    [[nodiscard]] virtual bool last_tail_zero_ok() const noexcept { return true; }

    virtual void mul_bigint(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                            DagVec& out, LocalFFTCacheStats* stats = nullptr) = 0;

    // Optional streaming-hash variant for leaf target products (e.g. 50B -> 100B):
    // may populate `out_sha256` iff actual bitlen matches `expected_bitlen`.
    virtual void mul_bigint_hashed(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                                   DagVec& out, uint64_t /*target_n*/, uint64_t /*expected_bitlen*/,
                                   std::string& out_sha256, LocalFFTCacheStats* stats = nullptr) {
        out_sha256.clear();
        mul_bigint(a, na, b, nb, out, stats);
    }

    virtual void sqr_bigint(const uint64_t* a, size_t na, DagVec& out,
                            LocalFFTCacheStats* stats = nullptr) = 0;

    // Computes out_aa = a^2 and out_ab = a * b while caching forward NTT(a).
    virtual void sqr_and_mul_shared(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                                    DagVec& out_aa, DagVec& out_ab,
                                    LocalFFTCacheStats* stats = nullptr) {
        sqr_bigint(a, na, out_aa, stats);
        mul_bigint(a, na, b, nb, out_ab, stats);
    }

    // Computes out1 = a1 * B1 and out2 = a2 * B2 where B_shifted = base_b + shift_c (add at limb 0).
    virtual void mul_pair_const_shift(const uint64_t* a1, size_t na1, const uint64_t* a2, size_t na2,
                                      const uint64_t* base_b, size_t nbase, uint64_t shift_c,
                                      bool second_gets_shift, DagVec& out1, DagVec& out2,
                                      LocalFFTCacheStats* stats = nullptr) {
        DagVec shifted(base_b, base_b + nbase);
        add_u64_inplace_vec(shifted, shift_c);
        if (second_gets_shift) {
            mul_bigint(a1, na1, base_b, nbase, out1, stats);
            mul_bigint(a2, na2, shifted.data(), shifted.size(), out2, stats);
        } else {
            mul_bigint(a1, na1, shifted.data(), shifted.size(), out1, stats);
            mul_bigint(a2, na2, base_b, nbase, out2, stats);
        }
    }

    // Batch 4 products reusing forward transforms of F, L, and P_hi_F across N3.
    virtual void quintuple_batch_4muls(const uint64_t* f, size_t nf, const uint64_t* l, size_t nl,
                                       const uint64_t* p_lo_f, size_t np_lo_f,
                                       const uint64_t* p_hi_f, size_t np_hi_f,
                                       const uint64_t* p_lo_l, size_t np_lo_l,
                                       DagVec& out_f_plo, DagVec& out_f_phi, DagVec& out_l_plo,
                                       DagVec& out_l_phi, LocalFFTCacheStats* stats = nullptr) {
        mul_bigint(f, nf, p_lo_f, np_lo_f, out_f_plo, stats);
        mul_bigint(f, nf, p_hi_f, np_hi_f, out_f_phi, stats);
        mul_bigint(l, nl, p_lo_l, np_lo_l, out_l_plo, stats);
        mul_bigint(l, nl, p_hi_f, np_hi_f, out_l_phi, stats);
    }

    // Optional fused direct-to-output quintuple (F(5k), L(5k)) + overlapped SHA-NI.
    // Returns true if handled; default returns false to fall back to quintuple_batch_4muls.
    virtual bool quintuple_assemble_direct(
        const uint64_t* /*f*/, size_t /*nf*/, const uint64_t* /*l*/, size_t /*nl*/,
        const uint64_t* /*p_lo_f*/, size_t /*np_lo_f*/, const uint64_t* /*p_hi_f*/,
        size_t /*np_hi_f*/, const uint64_t* /*p_lo_l*/, size_t /*np_lo_l*/, size_t /*m_limbs*/,
        int /*borrow*/, bool /*k_even*/, DagVec& /*out_f*/, DagVec& /*out_l*/,
        uint64_t /*target_n*/, uint64_t /*expected_bitlen*/, std::string* /*out_sha256*/,
        LocalFFTCacheStats* /*stats*/ = nullptr) {
        return false;
    }

    // Optional GPU-accelerated 8-prime Montgomery reduction for overlapping parent/Lucas
    // challenge verification with CPU reduction; default returns false to run on CPU.
    [[nodiscard]] virtual bool supports_gpu_verify() const noexcept { return false; }

    virtual bool reduce_pair_mod8_gpu(const uint64_t* /*a*/, size_t /*na*/,
                                      const uint64_t* /*b*/, size_t /*nb*/,
                                      const std::array<uint64_t, 8>& /*primes*/,
                                      std::array<uint64_t, 8>& /*out_a*/,
                                      std::array<uint64_t, 8>& /*out_b*/) {
        return false;
    }

    // Optional hook to release reusable host scratch buffers (e.g. multi-GiB r2 workspace)
    // once the final DAG node has been computed and verified.
    virtual void release_scratch() noexcept {}
};

class CpuDagBackend final : public IDagBackend {
public:
    explicit CpuDagBackend(size_t num_threads = 0ULL, size_t toom3_limbs = 384ULL,
                           size_t ntt_limbs = 8192ULL)
        : num_threads_(num_threads == 0ULL ? StealPool::default_hw_threads() : num_threads),
          toom3_limbs_(std::max<size_t>(64ULL, toom3_limbs)),
          ntt_limbs_(std::max<size_t>(16ULL, ntt_limbs)) {}

    [[nodiscard]] const char* engine_name() const noexcept override { return "cpu-c2"; }
    [[nodiscard]] size_t ntt_threshold_limbs() const noexcept { return ntt_limbs_; }
    [[nodiscard]] size_t toom3_threshold_limbs() const noexcept { return toom3_limbs_; }

    void reset_tail_zero_status() noexcept override { last_tail_zero_ok_ = true; }
    [[nodiscard]] bool last_tail_zero_ok() const noexcept override { return last_tail_zero_ok_; }

    void mul_bigint(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                    DagVec& out, LocalFFTCacheStats* stats = nullptr) override {
        na = trim_limbs(a, na);
        nb = trim_limbs(b, nb);
        if (na == 0ULL || nb == 0ULL) {
            out.clear();
            return;
        }
        if (should_use_ntt(na, nb)) {
            out.assign(na + nb, 0ULL);
            const size_t written = ntt_mul_3p64(a, na, b, nb, out.data(), num_threads_);
            check_vec_tail_zero(out, written);
            out.resize(written);
            trim_vec(out);
            if (stats != nullptr) {
                stats->forward_transforms += 6ULL;
                stats->inverse_transforms += 3ULL;
            }
            return;
        }
        out.assign(na + nb + 4ULL, 0ULL);
        BumpArena arena(std::max<size_t>(16384ULL, (na + nb) * 24ULL));
        const size_t written = mul_dispatch(a, na, b, nb, out.data(), arena, num_threads_, nullptr,
                                            nullptr, toom3_limbs_);
        check_vec_tail_zero(out, written);
        out.resize(written);
        trim_vec(out);
    }

    void sqr_bigint(const uint64_t* a, size_t na, DagVec& out,
                    LocalFFTCacheStats* stats = nullptr) override {
        na = trim_limbs(a, na);
        if (na == 0ULL) {
            out.clear();
            return;
        }
        if (should_use_ntt(na, na)) {
            out.reserve(2ULL * na + 4ULL);
            out.assign(2ULL * na, 0ULL);
            const size_t written = ntt_mul_3p64(a, na, a, na, out.data(), num_threads_);
            check_vec_tail_zero(out, written);
            out.resize(written);
            trim_vec(out);
            if (stats != nullptr) {
                stats->forward_transforms += 3ULL;
                stats->inverse_transforms += 3ULL;
            }
            return;
        }
        out.assign(2ULL * na + 4ULL, 0ULL);
        BumpArena arena(std::max<size_t>(16384ULL, na * 32ULL));
        const size_t written = sqr_dispatch(a, na, out.data(), arena, num_threads_, nullptr,
                                            nullptr, toom3_limbs_);
        check_vec_tail_zero(out, written);
        out.resize(written);
        trim_vec(out);
    }

    void sqr_and_mul_shared(const uint64_t* a, size_t na, const uint64_t* b, size_t nb,
                            DagVec& out_aa, DagVec& out_ab,
                            LocalFFTCacheStats* stats = nullptr) override {
        na = trim_limbs(a, na);
        nb = trim_limbs(b, nb);
        if (na == 0ULL || nb == 0ULL || !should_use_ntt(na, std::max(na, nb))) {
            IDagBackend::sqr_and_mul_shared(a, na, b, nb, out_aa, out_ab, stats);
            return;
        }
        const size_t coeff_aa = 2ULL * na * 2ULL;
        const size_t coeff_ab = 2ULL * (na + nb);
        const size_t n_ntt = std::bit_ceil(std::max(coeff_aa, coeff_ab));

        std::vector<uint64_t> aa_p0, aa_p1, aa_p2;
        std::vector<uint64_t> ab_p0, ab_p1, ab_p2;
        TransformCache cache;
        const uint64_t tag = ++step_tag_;

        auto run_prime = [&]<int Idx>(std::vector<uint64_t>& out_sq, std::vector<uint64_t>& out_mul) {
            cache.clear();
            auto e_a = fetch_spectrum<Idx>(cache, tag, 1ULL, a, na, n_ntt, stats);
            std::vector<uint64_t> tmp;

            out_sq.resize(n_ntt);
            detail::pointwise_sqr_internal<Idx>(e_a->data(), out_sq.data(), n_ntt, num_threads_);
            detail::ntt_inverse_4step<Idx>(out_sq.data(), n_ntt, num_threads_, tmp);
            if (stats != nullptr) {
                ++stats->inverse_transforms;
            }

            // Cache hit on a (0 second forward transform!) + forward b
            auto e_a_hit = fetch_spectrum<Idx>(cache, tag, 1ULL, a, na, n_ntt, stats);
            auto e_b = fetch_spectrum<Idx>(cache, tag, 2ULL, b, nb, n_ntt, stats);
            out_mul.resize(n_ntt);
            detail::pointwise_mul_internal<Idx>(e_a_hit->data(), e_b->data(), out_mul.data(), n_ntt,
                                                num_threads_);
            detail::ntt_inverse_4step<Idx>(out_mul.data(), n_ntt, num_threads_, tmp);
            if (stats != nullptr) {
                ++stats->inverse_transforms;
            }
        };

        run_prime.template operator()<0>(aa_p0, ab_p0);
        run_prime.template operator()<1>(aa_p1, ab_p1);
        run_prime.template operator()<2>(aa_p2, ab_p2);

        garner_to_vec(aa_p0, aa_p1, aa_p2, coeff_aa, 2ULL * na, out_aa);
        garner_to_vec(ab_p0, ab_p1, ab_p2, coeff_ab, na + nb, out_ab);
    }

    void mul_pair_const_shift(const uint64_t* a1, size_t na1, const uint64_t* a2, size_t na2,
                              const uint64_t* base_b, size_t nbase, uint64_t shift_c,
                              bool second_gets_shift, DagVec& out1, DagVec& out2,
                              LocalFFTCacheStats* stats = nullptr) override {
        na1 = trim_limbs(a1, na1);
        na2 = trim_limbs(a2, na2);
        nbase = trim_limbs(base_b, nbase);
        if (na1 == 0ULL || na2 == 0ULL || nbase == 0ULL || !should_use_ntt(std::max(na1, na2), nbase)) {
            IDagBackend::mul_pair_const_shift(a1, na1, a2, na2, base_b, nbase, shift_c, second_gets_shift,
                                              out1, out2, stats);
            return;
        }
        const size_t coeff1 = 2ULL * (na1 + nbase + 1ULL);
        const size_t coeff2 = 2ULL * (na2 + nbase + 1ULL);
        const size_t n_ntt = std::bit_ceil(std::max(coeff1, coeff2));

        std::vector<uint64_t> r1_p0, r1_p1, r1_p2;
        std::vector<uint64_t> r2_p0, r2_p1, r2_p2;
        TransformCache cache;
        const uint64_t tag = ++step_tag_;

        auto run_prime = [&]<int Idx>(std::vector<uint64_t>& o1, std::vector<uint64_t>& o2) {
            cache.clear();
            auto e_base = fetch_spectrum<Idx>(cache, tag, 10ULL, base_b, nbase, n_ntt, stats);
            std::vector<uint64_t> shifted_spec = *e_base;
            const uint64_t c_dom = detail::PrimeOps<Idx>::to_domain(shift_c);
            for (size_t i = 0ULL; i < n_ntt; ++i) {
                shifted_spec[i] = detail::PrimeOps<Idx>::add(shifted_spec[i], c_dom);
            }
            if (stats != nullptr) {
                ++stats->cache_hits;
            }
            auto e_a1 = fetch_spectrum<Idx>(cache, tag, 11ULL, a1, na1, n_ntt, stats);
            auto e_a2 = fetch_spectrum<Idx>(cache, tag, 12ULL, a2, na2, n_ntt, stats);

            const uint64_t* spec_b1 = second_gets_shift ? e_base->data() : shifted_spec.data();
            const uint64_t* spec_b2 = second_gets_shift ? shifted_spec.data() : e_base->data();

            std::vector<uint64_t> tmp;
            o1.resize(n_ntt);
            detail::pointwise_mul_internal<Idx>(e_a1->data(), spec_b1, o1.data(), n_ntt, num_threads_);
            detail::ntt_inverse_4step<Idx>(o1.data(), n_ntt, num_threads_, tmp);

            o2.resize(n_ntt);
            detail::pointwise_mul_internal<Idx>(e_a2->data(), spec_b2, o2.data(), n_ntt, num_threads_);
            detail::ntt_inverse_4step<Idx>(o2.data(), n_ntt, num_threads_, tmp);
            if (stats != nullptr) {
                stats->inverse_transforms += 2ULL;
            }
        };

        run_prime.template operator()<0>(r1_p0, r2_p0);
        run_prime.template operator()<1>(r1_p1, r2_p1);
        run_prime.template operator()<2>(r1_p2, r2_p2);

        garner_to_vec(r1_p0, r1_p1, r1_p2, coeff1, na1 + nbase + 1ULL, out1);
        garner_to_vec(r2_p0, r2_p1, r2_p2, coeff2, na2 + nbase + 1ULL, out2);
    }

    void quintuple_batch_4muls(const uint64_t* f, size_t nf, const uint64_t* l, size_t nl,
                               const uint64_t* p_lo_f, size_t np_lo_f,
                               const uint64_t* p_hi_f, size_t np_hi_f,
                               const uint64_t* p_lo_l, size_t np_lo_l,
                               DagVec& out_f_plo, DagVec& out_f_phi, DagVec& out_l_plo,
                               DagVec& out_l_phi, LocalFFTCacheStats* stats = nullptr) override {
        nf = trim_limbs(f, nf);
        nl = trim_limbs(l, nl);
        np_lo_f = trim_limbs(p_lo_f, np_lo_f);
        np_hi_f = trim_limbs(p_hi_f, np_hi_f);
        np_lo_l = trim_limbs(p_lo_l, np_lo_l);
        const size_t max_b = std::max({np_lo_f, np_hi_f, np_lo_l});
        if (nf == 0ULL || max_b == 0ULL || !should_use_ntt(std::max(nf, nl), max_b)) {
            IDagBackend::quintuple_batch_4muls(f, nf, l, nl, p_lo_f, np_lo_f, p_hi_f, np_hi_f,
                                               p_lo_l, np_lo_l, out_f_plo, out_f_phi,
                                               out_l_plo, out_l_phi, stats);
            return;
        }
        const size_t c_f_plo = 2ULL * (nf + np_lo_f);
        const size_t c_f_phi = 2ULL * (nf + np_hi_f);
        const size_t c_l_plo = 2ULL * (nl + np_lo_l);
        const size_t c_l_phi = 2ULL * (nl + np_hi_f);
        const size_t n_ntt = std::bit_ceil(std::max({c_f_plo, c_f_phi, c_l_plo, c_l_phi, size_t(16)}));

        std::array<std::vector<uint64_t>, 3> p_a, p_b, p_c, p_d;
        TransformCache cache;
        const uint64_t tag = ++step_tag_;

        auto run_prime = [&]<int Idx>(int slot) {
            cache.clear();
            std::vector<uint64_t> tmp;
            auto mul_cached = [&](uint64_t ka, const uint64_t* pa, size_t n_a, uint64_t kb,
                                  const uint64_t* pb, size_t n_b, std::vector<uint64_t>& dst) {
                if (n_a == 0ULL || n_b == 0ULL) {
                    dst.assign(n_ntt, 0ULL);
                    return;
                }
                auto ea = fetch_spectrum<Idx>(cache, tag, ka, pa, n_a, n_ntt, stats);
                auto eb = fetch_spectrum<Idx>(cache, tag, kb, pb, n_b, n_ntt, stats);
                dst.resize(n_ntt);
                detail::pointwise_mul_internal<Idx>(ea->data(), eb->data(), dst.data(), n_ntt, num_threads_);
                detail::ntt_inverse_4step<Idx>(dst.data(), n_ntt, num_threads_, tmp);
                if (stats != nullptr) {
                    ++stats->inverse_transforms;
                }
            };
            mul_cached(1ULL, f, nf, 2ULL, p_lo_f, np_lo_f, p_a[slot]);
            mul_cached(1ULL, f, nf, 3ULL, p_hi_f, np_hi_f, p_b[slot]);
            mul_cached(4ULL, l, nl, 5ULL, p_lo_l, np_lo_l, p_c[slot]);
            mul_cached(4ULL, l, nl, 3ULL, p_hi_f, np_hi_f, p_d[slot]);
        };

        run_prime.template operator()<0>(0);
        run_prime.template operator()<1>(1);
        run_prime.template operator()<2>(2);

        garner_to_vec(p_a[0], p_a[1], p_a[2], c_f_plo, nf + np_lo_f, out_f_plo);
        garner_to_vec(p_b[0], p_b[1], p_b[2], c_f_phi, nf + np_hi_f, out_f_phi);
        garner_to_vec(p_c[0], p_c[1], p_c[2], c_l_plo, nl + np_lo_l, out_l_plo);
        garner_to_vec(p_d[0], p_d[1], p_d[2], c_l_phi, nl + np_hi_f, out_l_phi);
    }

private:
    [[nodiscard]] bool should_use_ntt(size_t na, size_t nb) const noexcept {
        return std::max(na, nb) >= ntt_limbs_;
    }

    template <int Idx>
    [[nodiscard]] TransformCache::EntryPtr fetch_spectrum(TransformCache& cache, uint64_t tag, uint64_t id,
                                                          const uint64_t* limbs, size_t nlimbs,
                                                          size_t n_ntt, LocalFFTCacheStats* stats) {
        const TransformCacheStats before = cache.stats();
        auto entry = cached_forward_ntt_prime<Idx>(cache, tag, id, limbs, nlimbs, n_ntt, num_threads_);
        if (stats != nullptr) {
            const TransformCacheStats after = cache.stats();
            if (after.hits > before.hits) {
                ++stats->cache_hits;
            } else {
                ++stats->forward_transforms;
            }
        }
        return entry;
    }

    void check_vec_tail_zero(const DagVec& buf, size_t written) const noexcept {
        for (size_t i = written; i < buf.size(); ++i) {
            if (buf[i] != 0ULL) {
                last_tail_zero_ok_ = false;
                return;
            }
        }
        if (const char* fault = std::getenv("FIBCPUGPU_TEST_FAULT");
            fault != nullptr && std::strcmp(fault, "tail_zero_flag") == 0) {
            last_tail_zero_ok_ = false;
        }
    }

    void garner_to_vec(const std::vector<uint64_t>& r0, const std::vector<uint64_t>& r1,
                       const std::vector<uint64_t>& r2, size_t coeff_len, size_t out_cap,
                       DagVec& out) const {
        if (coeff_len == 0ULL || out_cap == 0ULL) {
            out.clear();
            return;
        }
        const size_t n_ntt = std::min({r0.size(), r1.size(), r2.size()});
        for (size_t i = coeff_len; i < n_ntt; ++i) {
            if (r0[i] != 0ULL || r1[i] != 0ULL || r2[i] != 0ULL) {
                last_tail_zero_ok_ = false;
                break;
            }
        }
        if (const char* fault = std::getenv("FIBCPUGPU_TEST_FAULT");
            fault != nullptr && std::strcmp(fault, "tail_zero_flag") == 0) {
            last_tail_zero_ok_ = false;
        }
        out.assign(out_cap, 0ULL);
        garner_carry_2pass_32to64(r0.data(), r1.data(), r2.data(), coeff_len, out.data(), out_cap,
                                  num_threads_);
        trim_vec(out);
    }

    size_t num_threads_ = 1ULL;
    size_t toom3_limbs_ = 384ULL;
    size_t ntt_limbs_ = 8192ULL;
    uint64_t step_tag_ = 1ULL;
    mutable bool last_tail_zero_ok_ = true;
};

// -----------------------------------------------------------------------------
// Exact DAG algebraic transition executor for one node given its parent state.
// -----------------------------------------------------------------------------

inline void compute_dag_transition(IDagBackend& backend, const DagNode& node, const DagPairState* parent,
                                   uint64_t parent_n, bool need_lucas, DagPairState& out,
                                   LocalFFTCacheStats* stats = nullptr, int* out_borrow = nullptr,
                                   size_t num_threads = 1ULL,
                                   std::string* out_sha256 = nullptr) {
    if (out_sha256 != nullptr) {
        out_sha256->clear();
    }
    if (node.op == DagOp::Small) {
        small_fib_lucas(node.n, out);
        return;
    }
    if (parent == nullptr) {
        throw std::runtime_error("missing parent state for DAG transition");
    }

    const bool k_even = (parent_n % 2ULL) == 0ULL;
    switch (node.op) {
    case DagOp::Small:
        small_fib_lucas(node.n, out);
        return;
    case DagOp::Double:
    case DagOp::DoubleAdd1: {
        const bool want_l2k = need_lucas || (node.op == DagOp::DoubleAdd1);
        DagVec f2k, l2k;
        if (want_l2k) {
            backend.sqr_and_mul_shared(parent->l.data(), parent->l.size(), parent->f.data(),
                                       parent->f.size(), l2k, f2k, stats);
            if (k_even) {
                sub_u64_inplace_vec(l2k, 2ULL);
            } else {
                add_u64_inplace_vec(l2k, 2ULL);
            }
        } else if (out_sha256 != nullptr && node.is_target && node.op == DagOp::Double) {
            backend.mul_bigint_hashed(parent->f.data(), parent->f.size(), parent->l.data(),
                                      parent->l.size(), f2k, node.n, node.expected_bitlen,
                                      *out_sha256, stats);
        } else {
            backend.mul_bigint(parent->f.data(), parent->f.size(), parent->l.data(), parent->l.size(), f2k,
                               stats);
        }
        if (node.op == DagOp::Double) {
            out.f = std::move(f2k);
            out.l = std::move(l2k);
        } else {
            DagVec f2k1 = add_vec(f2k, l2k, num_threads);
            shr1_vec(f2k1, num_threads);
            out.f = std::move(f2k1);
            if (need_lucas) {
                out.l = add_vec(shl1_vec(f2k, num_threads), out.f, num_threads);
            } else {
                out.l.clear();
            }
        }
        return;
    }
    case DagOp::AddDelta: {
        DagVec a = parent->f;
        DagVec b = add_vec(parent->f, parent->l, num_threads);
        shr1_vec(b, num_threads);
        for (uint64_t step = 0ULL; step < node.delta; ++step) {
            DagVec next = add_vec(a, b, num_threads);
            a = std::move(b);
            b = std::move(next);
        }
        out.f = std::move(a);
        if (need_lucas) {
            out.l = sub_vec(shl1_vec(b, num_threads), out.f, num_threads);
        } else {
            out.l.clear();
        }
        return;
    }
    case DagOp::Triple: {
        DagVec s;
        backend.sqr_bigint(parent->f.data(), parent->f.size(), s, stats);
        scale_u64_inplace_parallel(s, 5ULL, num_threads);
        DagVec five_s = std::move(s);
        if (!need_lucas) {
            if (k_even) {
                add_u64_inplace_vec(five_s, 3ULL);
            } else {
                sub_u64_inplace_vec(five_s, 3ULL);
            }
            backend.mul_bigint(parent->f.data(), parent->f.size(), five_s.data(), five_s.size(), out.f,
                               stats);
            out.l.clear();
            return;
        }
        // Build positive M_base + 2 = M_shifted so NTT spectrum stays strictly unsigned:
        // k_even (eps=+1): M_L = 5S+1, M_F = M_L+2; k_odd (eps=-1): M_F = 5S-3, M_L = M_F+2.
        if (k_even) {
            add_u64_inplace_vec(five_s, 1ULL);
            backend.mul_pair_const_shift(parent->l.data(), parent->l.size(), parent->f.data(),
                                         parent->f.size(), five_s.data(), five_s.size(), 2ULL, true, out.l,
                                         out.f, stats);
        } else {
            sub_u64_inplace_vec(five_s, 3ULL);
            backend.mul_pair_const_shift(parent->f.data(), parent->f.size(), parent->l.data(),
                                         parent->l.size(), five_s.data(), five_s.size(), 2ULL, true, out.f,
                                         out.l, stats);
        }
        return;
    }
    case DagOp::Quintuple: {
        DagVec s;
        backend.sqr_bigint(parent->f.data(), parent->f.size(), s, stats);
        DagVec q;
        backend.sqr_bigint(s.data(), s.size(), q, stats);

        // Compute p_f = 25*q +/- 25*s + 5 strictly in-place inside `q` (saves ~8.7 GiB @ 50B!).
        scale_u64_inplace_parallel(q, 25ULL, num_threads);
        DagVec p_f = std::move(q);
        add_or_sub_scaled_inplace_parallel(p_f, s, 25ULL, k_even, num_threads);
        add_u64_inplace_vec(p_f, 5ULL);

        const size_t lk = std::max<size_t>(1ULL, parent->l.size());
        const size_t m_limbs = 2ULL * lk + 1ULL;
        // Zero-copy pointer views of p_lo_f and p_hi_f directly inside `p_f` (saves 1.74 GiB copy @ 50B).
        const uint64_t* p_lo_f_ptr = p_f.data();
        const size_t p_lo_f_len = trim_limbs(p_lo_f_ptr, std::min(p_f.size(), m_limbs));
        const uint64_t* p_hi_f_ptr = (p_f.size() > m_limbs) ? (p_f.data() + m_limbs) : nullptr;
        const size_t p_hi_f_len =
            (p_f.size() > m_limbs) ? trim_limbs(p_hi_f_ptr, p_f.size() - m_limbs) : 0ULL;

        if (!need_lucas) {
            s.clear();
            s.shrink_to_fit();
            DagVec a_lo, a_hi;
            backend.mul_bigint(parent->f.data(), parent->f.size(), p_lo_f_ptr, p_lo_f_len, a_lo,
                               stats);
            backend.mul_bigint(parent->f.data(), parent->f.size(), p_hi_f_ptr, p_hi_f_len, a_hi,
                               stats);
            p_f.clear();
            p_f.shrink_to_fit();
            out.f = assemble_shifted(a_lo, a_hi, m_limbs, num_threads);
            out.l.clear();
            return;
        }

        // Compute diff = 10*s +/- 4 in-place inside `s`, then p_lo_l = (p_lo_f -/+ diff) mod B^m
        // in-place inside `diff` (zero extra 1.74 GiB heap allocation or page-faults @ 50B).
        scale_u64_inplace_parallel(s, 10ULL, num_threads);
        DagVec diff = std::move(s);
        if (k_even) {
            add_u64_inplace_vec(diff, 4ULL);
        } else {
            sub_u64_inplace_vec(diff, 4ULL);
        }
        if (diff.size() > m_limbs) {
            throw std::logic_error("quintuple diff exceeds m_limbs");
        }

        const int borrow =
            k_even ? sub_mod_limbs_inplace_parallel(p_lo_f_ptr, p_lo_f_len, diff, m_limbs,
                                                    num_threads)
                   : add_mod_limbs_inplace_parallel(p_lo_f_ptr, p_lo_f_len, diff, m_limbs,
                                                    num_threads);
        DagVec p_lo_l = std::move(diff);
        if (out_borrow != nullptr) {
            *out_borrow = borrow;
        }

        if (backend.quintuple_assemble_direct(
                parent->f.data(), parent->f.size(), parent->l.data(), parent->l.size(),
                p_lo_f_ptr, p_lo_f_len, p_hi_f_ptr, p_hi_f_len, p_lo_l.data(), p_lo_l.size(),
                m_limbs, borrow, k_even, out.f, out.l, node.is_target ? node.n : 0ULL,
                node.is_target ? node.expected_bitlen : 0ULL,
                node.is_target ? out_sha256 : nullptr, stats)) {
            return;
        }

        DagVec a_lo, a_hi, b_lo, b_hi;
        backend.quintuple_batch_4muls(parent->f.data(), parent->f.size(), parent->l.data(),
                                      parent->l.size(), p_lo_f_ptr, p_lo_f_len, p_hi_f_ptr,
                                      p_hi_f_len, p_lo_l.data(), p_lo_l.size(), a_lo, a_hi, b_lo,
                                      b_hi, stats);
        p_f.clear();
        p_f.shrink_to_fit();
        p_lo_l.clear();
        p_lo_l.shrink_to_fit();

        if (borrow == 1) {
            if (k_even) {
                b_hi = sub_vec(b_hi, parent->l, num_threads);
            } else {
                b_hi = add_vec(b_hi, parent->l, num_threads);
            }
        }
        out.f = assemble_shifted(a_lo, a_hi, m_limbs, num_threads);
        a_lo.clear();
        a_lo.shrink_to_fit();
        a_hi.clear();
        a_hi.shrink_to_fit();

        // Overlap SHA-NI hashing of F(5k) with assembling L(5k) on multi-GiB target milestones!
        std::thread sha_thr;
        if (out_sha256 != nullptr && node.is_target && out.f.size() >= 1048576ULL) {
            const uint64_t bl = fibc_bitlen(out.f.data(), out.f.size());
            if (bl == node.expected_bitlen) {
                const uint64_t tn = node.n;
                sha_thr = std::thread([&out, out_sha256, tn, bl]() {
                    *out_sha256 = sha256_fibc_frame_hex(tn, out.f.data(), out.f.size(), bl);
                });
            }
        }
        struct ThrJoiner {
            std::thread& t;
            ~ThrJoiner() {
                if (t.joinable()) {
                    t.join();
                }
            }
        } sha_join{sha_thr};

        out.l = assemble_shifted(b_lo, b_hi, m_limbs, num_threads);
        if (sha_thr.joinable()) {
            sha_thr.join();
        }
        return;
    }
    }
    throw std::runtime_error("unsupported DAG op");
}

// -----------------------------------------------------------------------------
// Cross-platform pwrite_all / preallocation helpers for FIBC multi-target files.
// -----------------------------------------------------------------------------

namespace detail_io {

inline bool write_all_fd(int fd, const void* data, size_t len) noexcept {
    const auto* ptr = static_cast<const uint8_t*>(data);
    size_t off = 0ULL;
    while (off < len) {
        const size_t chunk = std::min<size_t>(len - off, size_t(1ULL << 30));
#ifdef _WIN32
        const int n = ::_write(fd, ptr + off, static_cast<unsigned int>(chunk));
#else
        const ssize_t n = ::write(fd, ptr + off, chunk);
#endif
        if (n < 0) {
            if (errno == EINTR) {
                continue;
            }
            return false;
        }
        if (n == 0) {
            return false;
        }
        off += static_cast<size_t>(n);
    }
    return true;
}

inline bool pwrite_all_fd(int fd, const void* data, size_t len, uint64_t file_offset) noexcept {
    const auto* ptr = static_cast<const uint8_t*>(data);
    size_t off = 0ULL;
    while (off < len) {
        const size_t chunk = std::min<size_t>(len - off, size_t(1ULL << 30));
#ifdef _WIN32
        if (::_lseeki64(fd, static_cast<__int64>(file_offset + off), SEEK_SET) < 0) {
            return false;
        }
        const int n = ::_write(fd, ptr + off, static_cast<unsigned int>(chunk));
#else
        const ssize_t n = ::pwrite(fd, ptr + off, chunk, static_cast<off_t>(file_offset + off));
#endif
        if (n < 0) {
            if (errno == EINTR) {
                continue;
            }
            return false;
        }
        if (n == 0) {
            return false;
        }
        off += static_cast<size_t>(n);
    }
    return true;
}

inline bool pwrite_fibc_frame(int fd, uint64_t n, uint64_t bitlen, const uint64_t* limbs, size_t nlimbs,
                              uint64_t file_offset) noexcept {
    uint8_t hdr[kFibcHeaderSize]{};
    encode_fibc_header(hdr, n, bitlen);
    if (!pwrite_all_fd(fd, hdr, kFibcHeaderSize, file_offset)) {
        return false;
    }
    if (nlimbs > 0ULL) {
        if (!pwrite_all_fd(fd, limbs, nlimbs * sizeof(uint64_t), file_offset + kFibcHeaderSize)) {
            return false;
        }
    }
    return true;
}

inline bool append_fibc_to_stdout(uint64_t n, uint64_t bitlen, const uint64_t* limbs, size_t nlimbs) {
    uint8_t hdr[kFibcHeaderSize]{};
    encode_fibc_header(hdr, n, bitlen);
#ifdef _WIN32
    const int fd = ::_fileno(stdout);
#else
    const int fd = STDOUT_FILENO;
#endif
    if (!write_all_fd(fd, hdr, kFibcHeaderSize)) {
        return false;
    }
    if (nlimbs > 0ULL && !write_all_fd(fd, limbs, nlimbs * sizeof(uint64_t))) {
        return false;
    }
    return true;
}

[[nodiscard]] inline std::vector<uint8_t> serialize_fibc_frame_bytes(uint64_t n, uint64_t bitlen,
                                                                     const uint64_t* limbs, size_t nlimbs) {
    std::vector<uint8_t> buf(kFibcHeaderSize + nlimbs * sizeof(uint64_t));
    encode_fibc_header(buf.data(), n, bitlen);
    if (nlimbs > 0ULL) {
        std::memcpy(buf.data() + kFibcHeaderSize, limbs, nlimbs * sizeof(uint64_t));
    }
    return buf;
}

class PreallocatedOutputFile {
public:
    PreallocatedOutputFile() = default;
    ~PreallocatedOutputFile() { close_quiet(); }

    PreallocatedOutputFile(const PreallocatedOutputFile&) = delete;
    PreallocatedOutputFile& operator=(const PreallocatedOutputFile&) = delete;

    [[nodiscard]] bool open_prealloc(const std::string& path, uint64_t total_bytes, std::string& err) noexcept {
#ifdef _WIN32
        fd_ = ::_open(path.c_str(), _O_CREAT | _O_RDWR | _O_BINARY, _S_IREAD | _S_IWRITE);
        if (fd_ < 0) {
            err = "failed to open output file " + path;
            return false;
        }
        if (total_bytes > 0ULL && ::_chsize_s(fd_, static_cast<__int64>(total_bytes)) != 0) {
            err = "failed to preallocate output file " + path;
            close_quiet();
            return false;
        }
#else
        fd_ = ::open(path.c_str(), O_CREAT | O_RDWR, 0600);
        if (fd_ < 0) {
            err = "failed to open output file " + path;
            return false;
        }
        if (total_bytes > 0ULL && ::ftruncate(fd_, static_cast<off_t>(total_bytes)) != 0) {
            err = "failed to preallocate output file " + path;
            close_quiet();
            return false;
        }
#if defined(__linux__)
        struct statfs sfs{};
        if (::fstatfs(fd_, &sfs) == 0) {
            // Avoid synchronous 9P (V9FS) or in-memory tmpfs stalls; flush & evict on real block FS.
            constexpr unsigned long kV9fsMagic = 0x01021997UL;
            constexpr unsigned long kTmpfsMagic = 0x01021994UL;
            const unsigned long ftype = static_cast<unsigned long>(sfs.f_type);
            drop_page_cache_ = (ftype != kV9fsMagic && ftype != kTmpfsMagic);
        }
#endif
#endif
        return true;
    }

    [[nodiscard]] int fd() const noexcept { return fd_; }

    void flush_and_evict_range(uint64_t file_offset, uint64_t len) const noexcept {
#if defined(__linux__)
        if (fd_ < 0 || !drop_page_cache_ || len < 4ULL * 1024ULL * 1024ULL) {
            return;
        }
        const off_t off = static_cast<off_t>(file_offset);
        const off_t nbytes = static_cast<off_t>(len);
        (void)::sync_file_range(fd_, off, nbytes,
                                SYNC_FILE_RANGE_WRITE | SYNC_FILE_RANGE_WAIT_AFTER);
        (void)::posix_fadvise(fd_, off, nbytes, POSIX_FADV_DONTNEED);
#else
        (void)file_offset;
        (void)len;
#endif
    }

    [[nodiscard]] bool sync_and_close() noexcept {
        if (fd_ < 0) {
            return true;
        }
#ifdef _WIN32
        const bool ok_sync = (::_commit(fd_) == 0);
        const bool ok_close = (::_close(fd_) == 0);
#else
        const bool ok_sync = (::fsync(fd_) == 0);
#if defined(__linux__)
        (void)::posix_fadvise(fd_, 0, 0, POSIX_FADV_DONTNEED);
#endif
        const bool ok_close = (::close(fd_) == 0);
#endif
        fd_ = -1;
        drop_page_cache_ = false;
        return ok_sync && ok_close;
    }

    void close_quiet() noexcept {
        if (fd_ >= 0) {
#ifdef _WIN32
            ::_close(fd_);
#else
            ::close(fd_);
#endif
            fd_ = -1;
        }
        drop_page_cache_ = false;
    }

private:
    int fd_ = -1;
    bool drop_page_cache_ = false;
};

} // namespace detail_io

// -----------------------------------------------------------------------------
// IPC v3 worker runner for --mode dag-list --plan <tmp.json>
// -----------------------------------------------------------------------------

namespace detail_mod {

[[nodiscard]] inline uint64_t add_mod(uint64_t a, uint64_t b, uint64_t p) noexcept {
    const uint64_t ar = (a >= p) ? (a % p) : a;
    const uint64_t br = (b >= p) ? (b % p) : b;
    const uint64_t rem = p - br;
    return (ar >= rem) ? (ar - rem) : (ar + br);
}

[[nodiscard]] inline uint64_t sub_mod(uint64_t a, uint64_t b, uint64_t p) noexcept {
    const uint64_t ar = (a >= p) ? (a % p) : a;
    const uint64_t br = (b >= p) ? (b % p) : b;
    return (ar >= br) ? (ar - br) : (p - br + ar);
}

[[nodiscard]] inline uint64_t mul_mod(uint64_t a, uint64_t b, uint64_t p) noexcept {
#if defined(_MSC_VER) && !defined(__clang__)
    uint64_t hi = 0ULL;
    const uint64_t lo = _umul128(a % p, b % p, &hi);
    uint64_t rem = 0ULL;
    (void)_udiv128(hi, lo, p, &rem);
    return rem;
#else
    const unsigned __int128 prod = static_cast<unsigned __int128>(a % p) * static_cast<unsigned __int128>(b % p);
    return static_cast<uint64_t>(prod % static_cast<unsigned __int128>(p));
#endif
}

inline void step_pair_mod(DagOp op, uint64_t parent_n, uint64_t delta, uint64_t fp, uint64_t lp, uint64_t p,
                          uint64_t& out_f, uint64_t& out_l) noexcept {
    const bool k_even = (parent_n % 2ULL) == 0ULL;
    const uint64_t inv2 = (p + 1ULL) >> 1U;
    switch (op) {
    case DagOp::Small:
        out_f = fp % p;
        out_l = lp % p;
        return;
    case DagOp::Double:
    case DagOp::DoubleAdd1: {
        const uint64_t f2k = mul_mod(fp, lp, p);
        const uint64_t l2 = mul_mod(lp, lp, p);
        const uint64_t l2k = k_even ? sub_mod(l2, 2ULL % p, p) : add_mod(l2, 2ULL % p, p);
        if (op == DagOp::Double) {
            out_f = f2k;
            out_l = l2k;
        } else {
            out_f = mul_mod(add_mod(f2k, l2k, p), inv2, p);
            out_l = add_mod(mul_mod(f2k, 2ULL, p), out_f, p);
        }
        return;
    }
    case DagOp::AddDelta: {
        uint64_t a = fp % p;
        uint64_t b = mul_mod(add_mod(fp, lp, p), inv2, p);
        for (uint64_t s = 0ULL; s < delta; ++s) {
            const uint64_t next = add_mod(a, b, p);
            a = b;
            b = next;
        }
        out_f = a;
        out_l = sub_mod(mul_mod(b, 2ULL, p), a, p);
        return;
    }
    case DagOp::Triple: {
        const uint64_t s = mul_mod(fp, fp, p);
        const uint64_t s5 = mul_mod(s, 5ULL, p);
        const uint64_t mf = k_even ? add_mod(s5, 3ULL, p) : sub_mod(s5, 3ULL, p);
        const uint64_t ml = k_even ? add_mod(s5, 1ULL, p) : sub_mod(s5, 1ULL, p);
        out_f = mul_mod(fp, mf, p);
        out_l = mul_mod(lp, ml, p);
        return;
    }
    case DagOp::Quintuple: {
        const uint64_t s = mul_mod(fp, fp, p);
        const uint64_t q = mul_mod(s, s, p);
        const uint64_t q25 = mul_mod(q, 25ULL, p);
        const uint64_t s25 = mul_mod(s, 25ULL, p);
        const uint64_t s10 = mul_mod(s, 10ULL, p);
        const uint64_t pf_mid = k_even ? add_mod(q25, s25, p) : sub_mod(q25, s25, p);
        const uint64_t pf = add_mod(pf_mid, 5ULL, p);
        const uint64_t diff = k_even ? add_mod(s10, 4ULL, p) : sub_mod(s10, 4ULL, p);
        const uint64_t pl = k_even ? sub_mod(pf, diff, p) : add_mod(pf, diff, p);
        out_f = mul_mod(fp, pf, p);
        out_l = mul_mod(lp, pl, p);
        return;
    }
    }
}

[[nodiscard]] inline bool verify_cassini_mod(uint64_t n, uint64_t fn, uint64_t ln, uint64_t p) noexcept {
    const uint64_t l2 = mul_mod(ln, ln, p);
    const uint64_t f2_5 = mul_mod(mul_mod(fn, fn, p), 5ULL, p);
    const uint64_t got = sub_mod(l2, f2_5, p);
    const uint64_t want = ((n % 2ULL) == 0ULL) ? (4ULL % p) : sub_mod(0ULL, 4ULL % p, p);
    return got == want;
}

} // namespace detail_mod

struct DagListRunOptions {
    std::string plan_path;
    std::string out_path;
    std::string ipc_out_path;
    std::string format = "json";
    int precision = 7;
    size_t num_threads = 0ULL;
};

[[nodiscard]] inline std::string escape_json_min(const std::string& in) {
    std::string out;
    out.reserve(in.size());
    for (char c : in) {
        if (c == '"' || c == '\\') {
            out.push_back('\\');
        }
        out.push_back(c);
    }
    return out;
}

inline std::string format_init_dag_list_line(const std::string& engine, size_t item_count,
                                             const std::string& plan_sha256) {
    std::ostringstream os;
    os << "{\"type\":\"INIT\",\"protocol_version\":" << kProtocolVersion << ",\"engine\":\""
       << escape_json_min(engine) << "\",\"mode\":\"dag-list\",\"item_count\":" << item_count
       << ",\"plan_sha256\":\"" << escape_json_min(plan_sha256) << "\"}";
    return os.str();
}

inline int run_dag_list_worker(IDagBackend& backend, const DagListRunOptions& opts,
                               std::istream& ipc_in, std::ostream& default_ipc_out,
                               std::ostream& err_out) {
    DagPlan plan;
    std::string err;
    if (!parse_dag_plan_file(opts.plan_path, plan, err)) {
        err_out << "dag-list: " << err << "\n";
        return 2;
    }

    std::ofstream ipc_file;
    std::ostream* ipc_out_ptr = &default_ipc_out;
    if (!opts.ipc_out_path.empty()) {
        ipc_file.open(opts.ipc_out_path, std::ios::binary | std::ios::app);
        if (!ipc_file.is_open()) {
            err_out << "dag-list: failed to open --ipc-out " << opts.ipc_out_path << "\n";
            return 4;
        }
        ipc_out_ptr = &ipc_file;
    }
    std::ostream& ipc_out = *ipc_out_ptr;

    const bool write_bin = (opts.format == "bin");
    const bool bin_to_stdout = write_bin && opts.out_path.empty();
#ifdef _WIN32
    if (bin_to_stdout) {
        ::_setmode(::_fileno(stdout), _O_BINARY);
    }
#endif

    size_t target_count = 0ULL;
    for (const auto& node : plan.nodes) {
        if (node.is_target) {
            ++target_count;
        }
    }
    if (target_count == 0ULL) {
        err_out << "dag-list: empty target set in plan\n";
        return 2;
    }

    const std::string init_line =
        format_init_dag_list_line(backend.engine_name(), target_count, plan.plan_sha256);
    if (init_line.size() + 1ULL > kMaxJSONLLineBytes || !(ipc_out << init_line << "\n") ||
        !ipc_out.flush()) {
        err_out << "dag-list: failed to send INIT\n";
        return 4;
    }

    detail_io::PreallocatedOutputFile out_file;
    bool file_opened = false;
    std::unordered_map<int, std::vector<uint8_t>> pipe_reorder_buf;
    int next_pipe_slot = 0;

    std::unordered_map<int, DagPairState> live;
    std::unordered_map<int, bool> node_tail_ok;
    std::vector<int> refs(plan.nodes.size(), 0);
    for (size_t i = 0ULL; i < plan.nodes.size(); ++i) {
        refs[i] = plan.nodes[i].ref_count;
    }

    double total_compute_ms = 0.0;
    double total_verify_ms = 0.0;
    int verified_items = 0;
    const size_t eff_threads =
        (opts.num_threads == 0ULL) ? StealPool::default_hw_threads() : opts.num_threads;

    for (const auto& node : plan.nodes) {
        const auto t_start = std::chrono::steady_clock::now();
        const int out_deg = node.ref_count - (node.is_target ? 1 : 0);
        const bool need_lucas = (out_deg > 0) || (node.op == DagOp::Small);

        const DagPairState* parent_ptr = nullptr;
        uint64_t parent_n = 0ULL;
        if (node.parent >= 0) {
            auto it = live.find(node.parent);
            if (it == live.end()) {
                err_out << "dag-list: missing parent state id=" << node.parent << "\n";
                return 4;
            }
            parent_ptr = &it->second;
            parent_n = plan.nodes[static_cast<size_t>(node.parent)].n;
        }

        backend.reset_tail_zero_status();
        DagPairState cur;
        LocalFFTCacheStats stats;
        std::string pre_sha256;
        compute_dag_transition(backend, node, parent_ptr, parent_n, need_lucas, cur, &stats, nullptr,
                               eff_threads, node.is_target ? &pre_sha256 : nullptr);

        bool cur_tail_ok =
            backend.last_tail_zero_ok() && (node.n == 0ULL || (!cur.f.empty() && cur.f.back() != 0ULL));
        if (node.parent >= 0) {
            cur_tail_ok = cur_tail_ok && node_tail_ok.at(node.parent);
        }
        node_tail_ok[node.id] = cur_tail_ok;

        const auto t_done_step = std::chrono::steady_clock::now();
        const double step_ms =
            std::chrono::duration<double, std::milli>(t_done_step - t_start).count();
        total_compute_ms += step_ms;

        live.emplace(node.id, std::move(cur));

        if (!node.is_target && node.parent >= 0) {
            refs[static_cast<size_t>(node.parent)] -= 1;
            if (refs[static_cast<size_t>(node.parent)] == 0) {
                live.erase(node.parent);
                node_tail_ok.erase(node.parent);
            }
        }

        if (node.is_target) {
            const auto& state = live.at(node.id);
            const uint64_t actual_bl = fibc_bitlen(state.f.data(), state.f.size());
            // Gate BEFORE COMMIT_ITEM & strictly BEFORE pwrite: mismatch forces exit 3.
            if (actual_bl != node.expected_bitlen) {
                err_out << "dag-list: predicted_bitlen mismatch at n=" << node.n
                        << " actual=" << actual_bl << " expected=" << node.expected_bitlen << "\n";
                return 3;
            }

            const std::string sha256_hex =
                !pre_sha256.empty()
                    ? std::move(pre_sha256)
                    : sha256_fibc_frame_hex(node.n, state.f.data(), state.f.size(), actual_bl);
            const std::string sci =
                format_scientific_limbs(state.f.data(), state.f.size(), actual_bl, opts.precision);

            const int item_idx = verified_items;
            const std::string commit_line = format_commit_item_line(
                item_idx, node.n, actual_bl, static_cast<uint64_t>(state.f.size()),
                dag_op_name(node.op), sha256_hex, sci, step_ms);
            if (commit_line.size() + 1ULL > kMaxJSONLLineBytes || !(ipc_out << commit_line << "\n") ||
                !ipc_out.flush()) {
                err_out << "dag-list: failed to send COMMIT_ITEM\n";
                return 4;
            }

            std::string challenge_line;
            if (!std::getline(ipc_in, challenge_line)) {
                err_out << "dag-list: aborted before CHALLENGE_ITEM (orchestrator rejected commit)\n";
                return 3;
            }
            if (!challenge_line.empty() && challenge_line.back() == '\r') {
                challenge_line.pop_back();
            }
            std::array<uint64_t, 8> primes{};
            if (!parse_challenge_item_line(challenge_line, item_idx, primes)) {
                err_out << "dag-list: invalid CHALLENGE_ITEM for n=" << node.n << "\n";
                return 4;
            }

            const auto v_start = std::chrono::steady_clock::now();
            std::array<uint64_t, 8> fn_mod{};
            std::array<uint64_t, 8> l_mod{};
            std::array<uint64_t, 8> fnm1_mod{};
            bool cassini_ok = true;
            bool step_ok = true;
            const bool tail_zero_ok = node_tail_ok.at(node.id);

            constexpr size_t kGpuVerifyMinLimbs = 32ULL * 1024ULL * 1024ULL;
            std::array<uint64_t, 8> pf_mod{};
            std::array<uint64_t, 8> pl_mod{};
            const bool use_hybrid_verify =
                (node.parent >= 0 && state.f.size() >= kGpuVerifyMinLimbs &&
                 backend.supports_gpu_verify());

            if (use_hybrid_verify) {
                const auto& p_state = live.at(node.parent);
                const size_t cpu_verify_threads =
                    (eff_threads > 4ULL) ? (eff_threads - 4ULL) : 1ULL;
                bool gpu_ok_pair = false;
                std::exception_ptr gpu_exc = nullptr;
                std::thread gpu_thr;
                struct VerifyThrGuard {
                    std::thread& t;
                    ~VerifyThrGuard() {
                        if (t.joinable()) {
                            t.join();
                        }
                    }
                } verify_guard{gpu_thr};

                if (state.l.empty()) {
                    gpu_thr = std::thread([&]() {
                        try {
                            gpu_ok_pair = backend.reduce_pair_mod8_gpu(
                                p_state.f.data(), p_state.f.size(), p_state.l.data(),
                                p_state.l.size(), primes, pf_mod, pl_mod);
                        } catch (...) {
                            gpu_exc = std::current_exception();
                        }
                    });
                    reduce_limbs_mod_parallel<8>(state.f.data(), state.f.size(), primes, fn_mod,
                                                 cpu_verify_threads);
                    gpu_thr.join();
                    if (gpu_exc != nullptr) {
                        std::rethrow_exception(gpu_exc);
                    }
                    if (!gpu_ok_pair) {
                        reduce_pair_limbs_mod_parallel<8>(p_state.f.data(), p_state.f.size(),
                                                          p_state.l.data(), p_state.l.size(),
                                                          primes, pf_mod, pl_mod, eff_threads);
                    }
                } else {
                    // Balanced 50/50 split with a single GPU call:
                    // GPU reduces (state.l, p_state.f) while CPU reduces (state.f, p_state.l).
                    gpu_thr = std::thread([&]() {
                        try {
                            gpu_ok_pair = backend.reduce_pair_mod8_gpu(
                                state.l.data(), state.l.size(), p_state.f.data(), p_state.f.size(),
                                primes, l_mod, pf_mod);
                        } catch (...) {
                            gpu_exc = std::current_exception();
                        }
                    });
                    reduce_pair_limbs_mod_parallel<8>(state.f.data(), state.f.size(),
                                                      p_state.l.data(), p_state.l.size(), primes,
                                                      fn_mod, pl_mod, cpu_verify_threads);
                    gpu_thr.join();
                    if (gpu_exc != nullptr) {
                        std::rethrow_exception(gpu_exc);
                    }
                    if (!gpu_ok_pair) {
                        reduce_pair_limbs_mod_parallel<8>(state.l.data(), state.l.size(),
                                                          p_state.f.data(), p_state.f.size(),
                                                          primes, l_mod, pf_mod, eff_threads);
                    }
                }
                if (!state.l.empty()) {
                    for (size_t k = 0ULL; k < 8ULL; ++k) {
                        const uint64_t p = primes[k];
                        const uint64_t inv2 = (p + 1ULL) >> 1U;
                        cassini_ok =
                            cassini_ok && detail_mod::verify_cassini_mod(node.n, fn_mod[k], l_mod[k], p);
                        fnm1_mod[k] =
                            detail_mod::mul_mod(detail_mod::sub_mod(l_mod[k], fn_mod[k], p), inv2, p);
                    }
                }
                for (size_t k = 0ULL; k < 8ULL; ++k) {
                    const uint64_t p = primes[k];
                    const uint64_t inv2 = (p + 1ULL) >> 1U;
                    uint64_t step_f = 0ULL;
                    uint64_t step_l = 0ULL;
                    detail_mod::step_pair_mod(node.op, parent_n, node.delta, pf_mod[k], pl_mod[k],
                                              p, step_f, step_l);
                    step_ok = step_ok && (step_f == fn_mod[k]);
                    if (!state.l.empty()) {
                        step_ok = step_ok && (step_l == l_mod[k]);
                    } else {
                        cassini_ok =
                            cassini_ok && detail_mod::verify_cassini_mod(node.n, fn_mod[k], step_l, p);
                        fnm1_mod[k] =
                            detail_mod::mul_mod(detail_mod::sub_mod(step_l, fn_mod[k], p), inv2, p);
                    }
                }
            } else {
                if (!state.l.empty()) {
                    reduce_pair_limbs_mod_parallel<8>(state.f.data(), state.f.size(),
                                                      state.l.data(), state.l.size(), primes,
                                                      fn_mod, l_mod, eff_threads);
                    for (size_t k = 0ULL; k < 8ULL; ++k) {
                        const uint64_t p = primes[k];
                        const uint64_t inv2 = (p + 1ULL) >> 1U;
                        cassini_ok =
                            cassini_ok && detail_mod::verify_cassini_mod(node.n, fn_mod[k], l_mod[k], p);
                        fnm1_mod[k] =
                            detail_mod::mul_mod(detail_mod::sub_mod(l_mod[k], fn_mod[k], p), inv2, p);
                    }
                } else {
                    reduce_limbs_mod_parallel<8>(state.f.data(), state.f.size(), primes, fn_mod,
                                                 eff_threads);
                }
                if (node.parent >= 0) {
                    const auto& p_state = live.at(node.parent);
                    reduce_pair_limbs_mod_parallel<8>(p_state.f.data(), p_state.f.size(),
                                                      p_state.l.data(), p_state.l.size(), primes,
                                                      pf_mod, pl_mod, eff_threads);
                    for (size_t k = 0ULL; k < 8ULL; ++k) {
                        const uint64_t p = primes[k];
                        const uint64_t inv2 = (p + 1ULL) >> 1U;
                        uint64_t step_f = 0ULL;
                        uint64_t step_l = 0ULL;
                        detail_mod::step_pair_mod(node.op, parent_n, node.delta, pf_mod[k],
                                                  pl_mod[k], p, step_f, step_l);
                        step_ok = step_ok && (step_f == fn_mod[k]);
                        if (!state.l.empty()) {
                            step_ok = step_ok && (step_l == l_mod[k]);
                        } else {
                            cassini_ok = cassini_ok &&
                                         detail_mod::verify_cassini_mod(node.n, fn_mod[k], step_l, p);
                            fnm1_mod[k] = detail_mod::mul_mod(
                                detail_mod::sub_mod(step_l, fn_mod[k], p), inv2, p);
                        }
                    }
                }
            }

            if (node.parent >= 0) {
                refs[static_cast<size_t>(node.parent)] -= 1;
                if (refs[static_cast<size_t>(node.parent)] == 0) {
                    live.erase(node.parent);
                    node_tail_ok.erase(node.parent);
                }
            }

            const double v_ms =
                std::chrono::duration<double, std::milli>(std::chrono::steady_clock::now() - v_start)
                    .count();
            total_verify_ms += v_ms;

            const std::string proof_line = format_proof_item_line(
                item_idx, fn_mod, fnm1_mod, cassini_ok, step_ok, tail_zero_ok, v_ms);
            if (proof_line.size() + 1ULL > kMaxJSONLLineBytes || !(ipc_out << proof_line << "\n") ||
                !ipc_out.flush()) {
                err_out << "dag-list: failed to send PROOF_ITEM\n";
                return 4;
            }

            if (static_cast<size_t>(verified_items + 1) == target_count) {
                backend.release_scratch();
            }

            if (write_bin) {
                if (bin_to_stdout) {
                    if (!plan.preserve_order) {
                        for (size_t s = 0ULL; s < node.target_slots.size(); ++s) {
                            if (!detail_io::append_fibc_to_stdout(node.n, actual_bl, state.f.data(),
                                                                  state.f.size())) {
                                err_out << "dag-list: failed to write FIBC frame to stdout\n";
                                return 4;
                            }
                        }
                    } else {
                        std::vector<uint8_t> frame = detail_io::serialize_fibc_frame_bytes(
                            node.n, actual_bl, state.f.data(), state.f.size());
                        for (size_t s = 0ULL; s < node.target_slots.size(); ++s) {
                            if (s + 1ULL == node.target_slots.size()) {
                                pipe_reorder_buf.emplace(node.target_slots[s], std::move(frame));
                            } else {
                                pipe_reorder_buf.emplace(node.target_slots[s], frame);
                            }
                        }
                        while (true) {
                            auto it = pipe_reorder_buf.find(next_pipe_slot);
                            if (it == pipe_reorder_buf.end()) {
                                break;
                            }
                            if (!detail_io::write_all_fd(
#ifdef _WIN32
                                    ::_fileno(stdout),
#else
                                    STDOUT_FILENO,
#endif
                                    it->second.data(), it->second.size())) {
                                err_out << "dag-list: failed to stream FIBC frame to stdout\n";
                                return 4;
                            }
                            pipe_reorder_buf.erase(it);
                            ++next_pipe_slot;
                        }
                    }
                } else {
                    if (!file_opened) {
                        if (!out_file.open_prealloc(opts.out_path, plan.total_bytes, err)) {
                            err_out << "dag-list: " << err << "\n";
                            return 4;
                        }
                        file_opened = true;
                    }
                    const uint64_t frame_bytes =
                        static_cast<uint64_t>(kFibcHeaderSize) +
                        static_cast<uint64_t>(state.f.size()) * sizeof(uint64_t);
                    for (uint64_t off : node.out_offsets) {
                        if (!detail_io::pwrite_fibc_frame(out_file.fd(), node.n, actual_bl,
                                                          state.f.data(), state.f.size(), off)) {
                            err_out << "dag-list: pwrite failed at offset " << off << "\n";
                            return 4;
                        }
                        out_file.flush_and_evict_range(off, frame_bytes);
                    }
                }
            }

            ++verified_items;
            refs[static_cast<size_t>(node.id)] -= 1;
            if (refs[static_cast<size_t>(node.id)] == 0) {
                live.erase(node.id);
            }
        }
    }

    if (file_opened && !out_file.sync_and_close()) {
        err_out << "dag-list: failed to fsync output file\n";
        return 4;
    }

    const std::string done_line =
        format_done_calc_line(verified_items, total_compute_ms, total_verify_ms);
    if (done_line.size() + 1ULL > kMaxJSONLLineBytes || !(ipc_out << done_line << "\n") ||
        !ipc_out.flush()) {
        err_out << "dag-list: failed to send DONE\n";
        return 4;
    }
    return 0;
}

} // namespace fib::common
