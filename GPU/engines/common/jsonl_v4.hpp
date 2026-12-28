#pragma once

#include <algorithm>
#include <cstdio>
#include <functional>
#include <istream>
#include <limits>
#include <map>
#include <memory>
#include <ostream>
#include <stdexcept>
#include <string>
#include <string_view>
#include <utility>
#include <variant>
#include <vector>

#include "dag_eval.hpp"

namespace titan::common {

// ---------------------------------------------------------------------------
// Zero-dependency JSONL v4 parser/serializer & shared stdio-v4 worker runner
// Shared identically by fibtitan-cpu (T1.5) and fibtitan-cuda (T1.7).
// ---------------------------------------------------------------------------
namespace jsonl {

struct Value;
using Object = std::map<std::string, Value>;
using Array = std::vector<Value>;

struct Value {
    std::variant<std::nullptr_t, bool, i64, u64, std::string, Array, Object> data{nullptr};

    [[nodiscard]] bool is_object() const noexcept { return std::holds_alternative<Object>(data); }
    [[nodiscard]] bool is_array() const noexcept { return std::holds_alternative<Array>(data); }
    [[nodiscard]] bool is_string() const noexcept {
        return std::holds_alternative<std::string>(data);
    }
    [[nodiscard]] bool is_bool() const noexcept { return std::holds_alternative<bool>(data); }
    [[nodiscard]] bool is_u64() const noexcept { return std::holds_alternative<u64>(data); }
    [[nodiscard]] bool is_i64() const noexcept { return std::holds_alternative<i64>(data); }

    [[nodiscard]] const Object& as_object() const { return std::get<Object>(data); }
    [[nodiscard]] const Array& as_array() const { return std::get<Array>(data); }
    [[nodiscard]] const std::string& as_string() const { return std::get<std::string>(data); }
    [[nodiscard]] bool as_bool() const { return std::get<bool>(data); }

    [[nodiscard]] u64 as_u64() const {
        if (is_u64()) {
            return std::get<u64>(data);
        }
        if (is_i64() && std::get<i64>(data) >= 0) {
            return static_cast<u64>(std::get<i64>(data));
        }
        throw std::invalid_argument("expected non-negative JSON integer");
    }

    [[nodiscard]] i64 as_i64() const {
        if (is_i64()) {
            return std::get<i64>(data);
        }
        if (is_u64() && std::get<u64>(data) <= static_cast<u64>(std::numeric_limits<i64>::max())) {
            return static_cast<i64>(std::get<u64>(data));
        }
        throw std::invalid_argument("expected signed JSON integer");
    }
};

class Parser {
public:
    explicit Parser(std::string_view src) noexcept : src_(src) {}

    [[nodiscard]] Value parse_root() {
        skip_ws();
        Value v = parse_value(0);
        skip_ws();
        if (pos_ != src_.size()) {
            throw std::invalid_argument("unexpected trailing characters in JSON line");
        }
        return v;
    }

private:
    static constexpr int MAX_DEPTH = 16;

    void skip_ws() noexcept {
        while (pos_ < src_.size()) {
            const char c = src_[pos_];
            if (c == ' ' || c == '\t' || c == '\r' || c == '\n') {
                ++pos_;
            } else {
                break;
            }
        }
    }

    Value parse_value(int depth) {
        if (depth > MAX_DEPTH) {
            throw std::invalid_argument("JSON nesting depth exceeded");
        }
        skip_ws();
        if (pos_ >= src_.size()) {
            throw std::invalid_argument("unexpected end of JSON input");
        }
        const char c = src_[pos_];
        if (c == '{') {
            return parse_object(depth + 1);
        }
        if (c == '[') {
            return parse_array(depth + 1);
        }
        if (c == '"') {
            return Value{parse_string()};
        }
        if (c == 't') {
            expect_literal("true");
            return Value{true};
        }
        if (c == 'f') {
            expect_literal("false");
            return Value{false};
        }
        if (c == 'n') {
            expect_literal("null");
            return Value{nullptr};
        }
        if (c == '-' || (c >= '0' && c <= '9')) {
            return parse_number();
        }
        throw std::invalid_argument("invalid JSON token");
    }

    void expect_literal(std::string_view lit) {
        if (src_.substr(pos_, lit.size()) != lit) {
            throw std::invalid_argument("malformed JSON literal");
        }
        pos_ += lit.size();
    }

    std::string parse_string() {
        if (pos_ >= src_.size() || src_[pos_] != '"') {
            throw std::invalid_argument("expected JSON string");
        }
        ++pos_;
        std::string out;
        while (pos_ < src_.size()) {
            const char c = src_[pos_++];
            if (c == '"') {
                return out;
            }
            if (c == '\\') {
                if (pos_ >= src_.size()) {
                    throw std::invalid_argument("unterminated JSON escape");
                }
                const char esc = src_[pos_++];
                switch (esc) {
                    case '"': out.push_back('"'); break;
                    case '\\': out.push_back('\\'); break;
                    case '/': out.push_back('/'); break;
                    case 'b': out.push_back('\b'); break;
                    case 'f': out.push_back('\f'); break;
                    case 'n': out.push_back('\n'); break;
                    case 'r': out.push_back('\r'); break;
                    case 't': out.push_back('\t'); break;
                    default: throw std::invalid_argument("unsupported JSON escape sequence");
                }
            } else if (static_cast<unsigned char>(c) < 0x20U) {
                throw std::invalid_argument("unescaped control character in JSON string");
            } else {
                out.push_back(c);
            }
        }
        throw std::invalid_argument("unterminated JSON string");
    }

    Value parse_number() {
        bool neg = false;
        if (src_[pos_] == '-') {
            neg = true;
            ++pos_;
        }
        if (pos_ >= src_.size() || src_[pos_] < '0' || src_[pos_] > '9') {
            throw std::invalid_argument("malformed JSON number");
        }
        u64 val = 0ULL;
        const size_t start = pos_;
        while (pos_ < src_.size() && src_[pos_] >= '0' && src_[pos_] <= '9') {
            const u64 digit = static_cast<u64>(src_[pos_++] - '0');
            if (val > (std::numeric_limits<u64>::max() - digit) / 10ULL) {
                throw std::invalid_argument("JSON integer overflow");
            }
            val = val * 10ULL + digit;
        }
        if (pos_ - start > 1 && src_[start] == '0') {
            throw std::invalid_argument("leading zero in JSON number");
        }
        if (pos_ < src_.size() && (src_[pos_] == '.' || src_[pos_] == 'e' || src_[pos_] == 'E')) {
            throw std::invalid_argument("floating-point numbers not permitted in IPC v4");
        }
        if (neg) {
            if (val > static_cast<u64>(std::numeric_limits<i64>::max()) + 1ULL) {
                throw std::invalid_argument("negative JSON integer underflow");
            }
            return Value{static_cast<i64>(-static_cast<i128>(val))};
        }
        return Value{val};
    }

    Value parse_array(int depth) {
        ++pos_;  // '['
        Array arr;
        skip_ws();
        if (pos_ < src_.size() && src_[pos_] == ']') {
            ++pos_;
            return Value{std::move(arr)};
        }
        while (true) {
            arr.push_back(parse_value(depth));
            skip_ws();
            if (pos_ >= src_.size()) {
                throw std::invalid_argument("unterminated JSON array");
            }
            if (src_[pos_] == ']') {
                ++pos_;
                return Value{std::move(arr)};
            }
            if (src_[pos_] != ',') {
                throw std::invalid_argument("expected ',' or ']' in JSON array");
            }
            ++pos_;
        }
    }

    Value parse_object(int depth) {
        ++pos_;  // '{'
        Object obj;
        skip_ws();
        if (pos_ < src_.size() && src_[pos_] == '}') {
            ++pos_;
            return Value{std::move(obj)};
        }
        while (true) {
            skip_ws();
            std::string key = parse_string();
            skip_ws();
            if (pos_ >= src_.size() || src_[pos_] != ':') {
                throw std::invalid_argument("expected ':' after JSON object key");
            }
            ++pos_;
            Value val = parse_value(depth);
            obj.insert_or_assign(std::move(key), std::move(val));
            skip_ws();
            if (pos_ >= src_.size()) {
                throw std::invalid_argument("unterminated JSON object");
            }
            if (src_[pos_] == '}') {
                ++pos_;
                return Value{std::move(obj)};
            }
            if (src_[pos_] != ',') {
                throw std::invalid_argument("expected ',' or '}' in JSON object");
            }
            ++pos_;
        }
    }

    std::string_view src_;
    size_t pos_{0};
};

[[nodiscard]] inline std::string escape_json_string(std::string_view s) {
    std::string out;
    out.reserve(s.size() + 2);
    out.push_back('"');
    for (char c : s) {
        switch (c) {
            case '"': out += "\\\""; break;
            case '\\': out += "\\\\"; break;
            case '\b': out += "\\b"; break;
            case '\f': out += "\\f"; break;
            case '\n': out += "\\n"; break;
            case '\r': out += "\\r"; break;
            case '\t': out += "\\t"; break;
            default:
                if (static_cast<unsigned char>(c) < 0x20U) {
                    out.push_back(' ');
                } else {
                    out.push_back(c);
                }
                break;
        }
    }
    out.push_back('"');
    return out;
}

inline void write_u64_array(std::ostream& os, const std::vector<u64>& xs) {
    os << '[';
    for (size_t i = 0; i < xs.size(); ++i) {
        if (i > 0) {
            os << ',';
        }
        os << xs[i];
    }
    os << ']';
}

enum class ReadStatus { OK, END_OF_STREAM, TOO_LONG };

[[nodiscard]] inline ReadStatus read_bounded_line(std::istream& in,
                                                  std::string& out,
                                                  size_t max_bytes = MAX_JSONL_LINE_BYTES) {
    out.clear();
    char ch = '\0';
    bool got_any = false;
    while (in.get(ch)) {
        got_any = true;
        if (ch == '\n') {
            if (!out.empty() && out.back() == '\r') {
                out.pop_back();
            }
            return ReadStatus::OK;
        }
        if (out.size() >= max_bytes) {
            return ReadStatus::TOO_LONG;
        }
        out.push_back(ch);
    }
    if (!got_any) {
        return ReadStatus::END_OF_STREAM;
    }
    if (!out.empty() && out.back() == '\r') {
        out.pop_back();
    }
    return ReadStatus::OK;
}

inline void emit_error(std::ostream& out, std::string_view msg) {
    out << "{\"type\":\"ERROR\",\"protocol_version\":4,\"message\":" << escape_json_string(msg)
        << "}\n"
        << std::flush;
}

inline void emit_progress(std::ostream& out,
                          std::ostream& err_log,
                          const std::string& phase,
                          u64 step,
                          u64 total_steps,
                          u64 elapsed_ms) {
    out << "{\"type\":\"PROGRESS\",\"protocol_version\":4,\"phase\":"
        << escape_json_string(phase) << ",\"step\":" << step << ",\"total_steps\":" << total_steps
        << ",\"elapsed_ms\":" << elapsed_ms << "}\n"
        << std::flush;
    err_log << "[worker] phase=" << phase << " step=" << step << "/" << total_steps
            << " elapsed=" << elapsed_ms << "ms\n"
            << std::flush;
}

inline void emit_commit_item(std::ostream& out, const TitanCommittedItem& item) {
    const bool is_lucas_only = (item.sequence == "lucas");
    const bool is_pair = (item.sequence == "pair");
    out << "{\"type\":\"COMMIT_ITEM\",\"protocol_version\":4"
        << ",\"item_index\":" << item.item_index << ",\"n\":" << item.n
        << ",\"engine\":" << escape_json_string(item.engine)
        << ",\"regime\":" << escape_json_string(item.regime);
    if (is_lucas_only || is_pair) {
        out << ",\"sequence\":" << escape_json_string(item.sequence);
    }
    if (!is_lucas_only) {
        out << ",\"bitlen\":" << item.bitlen << ",\"limbs\":" << item.limbs
            << ",\"fibc_sha256\":" << escape_json_string(item.fibc_sha256)
            << ",\"boundary_sha256\":" << escape_json_string(item.boundary_sha256)
            << ",\"low_limbs\":";
        write_u64_array(out, item.low_limbs);
        out << ",\"top_limbs\":";
        write_u64_array(out, item.top_limbs);
        out << ",\"sci\":" << escape_json_string(item.sci);
    }
    out << ",\"parent_cassini_ok\":" << (item.parent_cassini_ok ? "true" : "false")
        << ",\"step_mod_ok\":" << (item.step_mod_ok ? "true" : "false");
    if (item.merkle_chunk_bytes > 0ULL &&
        (!item.merkle_root_sha256.empty() || !item.lucas_merkle_root_sha256.empty())) {
        out << ",\"merkle_chunk_bytes\":" << item.merkle_chunk_bytes;
        if (!item.merkle_root_sha256.empty()) {
            out << ",\"merkle_root_sha256\":" << escape_json_string(item.merkle_root_sha256);
        }
    }
    if (is_lucas_only || is_pair) {
        out << ",\"lucas_bitlen\":" << item.lucas_bitlen
            << ",\"lucas_limbs\":" << item.lucas_limbs
            << ",\"lucc_sha256\":" << escape_json_string(item.lucc_sha256)
            << ",\"lucas_boundary_sha256\":" << escape_json_string(item.lucas_boundary_sha256)
            << ",\"lucas_low_limbs\":";
        write_u64_array(out, item.lucas_low_limbs);
        out << ",\"lucas_top_limbs\":";
        write_u64_array(out, item.lucas_top_limbs);
        out << ",\"lucas_sci\":" << escape_json_string(item.lucas_sci);
        if (!item.lucas_merkle_root_sha256.empty()) {
            out << ",\"lucas_merkle_root_sha256\":"
                << escape_json_string(item.lucas_merkle_root_sha256);
        }
        out << ",\"lucas_identity_ok\":" << (item.lucas_identity_ok ? "true" : "false");
    }
    out << "}\n" << std::flush;
}

inline void emit_proof_item(std::ostream& out,
                            int item_index,
                            const std::vector<u64>& residues,
                            const std::vector<u64>& lucas_residues = {}) {
    out << "{\"type\":\"PROOF_ITEM\",\"protocol_version\":4,\"item_index\":" << item_index;
    if (!residues.empty() || lucas_residues.empty()) {
        out << ",\"residues\":";
        write_u64_array(out, residues);
    }
    if (!lucas_residues.empty()) {
        out << ",\"lucas_residues\":";
        write_u64_array(out, lucas_residues);
    }
    out << "}\n" << std::flush;
}

inline void emit_done(std::ostream& out,
                      size_t items_completed,
                      u64 peak_disk_bytes,
                      u64 ram_peak_bytes,
                      std::string_view io_backend_mode = {},
                      u64 total_read_bytes = 0ULL,
                      u64 total_write_bytes = 0ULL) {
    out << "{\"type\":\"DONE\",\"protocol_version\":4,\"items_completed\":" << items_completed
        << ",\"peak_disk_bytes\":" << peak_disk_bytes << ",\"ram_peak_bytes\":" << ram_peak_bytes;
    if (!io_backend_mode.empty()) {
        out << ",\"io_backend_mode\":" << escape_json_string(io_backend_mode);
    }
    if (total_read_bytes > 0ULL) {
        out << ",\"total_read_bytes\":" << total_read_bytes;
    }
    if (total_write_bytes > 0ULL) {
        out << ",\"total_write_bytes\":" << total_write_bytes;
    }
    out << "}\n" << std::flush;
}

[[nodiscard]] inline DagOp parse_dag_op(const std::string& s) {
    if (s == "SMALL") {
        return DagOp::SMALL;
    }
    if (s == "ADD_DELTA") {
        return DagOp::ADD_DELTA;
    }
    if (s == "TRIPLE") {
        return DagOp::TRIPLE;
    }
    if (s == "DOUBLE") {
        return DagOp::DOUBLE;
    }
    if (s == "DOUBLE_ADD1") {
        return DagOp::DOUBLE_ADD1;
    }
    throw std::invalid_argument("unknown DAG op: " + s);
}

[[nodiscard]] inline TitanDagPlan parse_dag_payload(const Object& obj) {
    TitanDagPlan plan;
    const auto it_nodes = obj.find("nodes");
    const auto it_tids = obj.find("target_node_ids");
    if (it_nodes == obj.end() || !it_nodes->second.is_array() || it_tids == obj.end() ||
        !it_tids->second.is_array()) {
        throw std::invalid_argument("INIT.dag requires nodes and target_node_ids arrays");
    }
    for (const auto& nv : it_nodes->second.as_array()) {
        if (!nv.is_object()) {
            throw std::invalid_argument("INIT.dag node must be an object");
        }
        const auto& no = nv.as_object();
        TitanDagNode node;
        node.id = static_cast<int>(no.at("id").as_i64());
        node.n = no.at("n").as_u64();
        node.op = parse_dag_op(no.at("op").as_string());
        if (const auto it = no.find("parent_a"); it != no.end()) {
            node.parent_a = static_cast<int>(it->second.as_i64());
        }
        if (const auto it = no.find("parent_b"); it != no.end()) {
            node.parent_b = static_cast<int>(it->second.as_i64());
        }
        if (const auto it = no.find("delta"); it != no.end()) {
            node.delta = it->second.as_u64();
        }
        if (const auto it = no.find("ref_count"); it != no.end()) {
            node.ref_count = static_cast<int>(it->second.as_i64());
        }
        if (const auto it = no.find("free_parents"); it != no.end() && it->second.is_array()) {
            for (const auto& fp : it->second.as_array()) {
                node.free_parents.push_back(static_cast<int>(fp.as_i64()));
            }
        }
        plan.nodes.push_back(std::move(node));
    }
    for (const auto& tid : it_tids->second.as_array()) {
        plan.target_node_ids.push_back(static_cast<int>(tid.as_i64()));
    }
    return plan;
}

}  // namespace jsonl

// Generic IPC JSONL v4 worker loop shared identically by fibtitan-cpu and fibtitan-cuda.
inline int run_worker_stdio_v4(
    std::istream& in,
    std::ostream& out,
    std::ostream& err_log,
    const std::string& engine_name,
    const std::function<LeafMulHook(const TitanEvalOptions&, ThreadPool&)>& hook_factory) {
    std::string bin_cleanup_path;
    struct TmpCleanupGuard {
        std::string* path;
        bool armed = true;
        ~TmpCleanupGuard() noexcept {
            if (armed && path != nullptr && !path->empty()) {
                std::remove(path->c_str());
            }
        }
    } tmp_guard{&bin_cleanup_path, true};

    try {
        std::string line;
        const auto init_status = jsonl::read_bounded_line(in, line);
        if (init_status == jsonl::ReadStatus::END_OF_STREAM) {
            jsonl::emit_error(out, "empty stdin: expected INIT message");
            return 1;
        }
        if (init_status == jsonl::ReadStatus::TOO_LONG) {
            jsonl::emit_error(out, "INIT line exceeds MaxLineBytes (4096)");
            return 1;
        }

        const jsonl::Value init_val = jsonl::Parser(line).parse_root();
        if (!init_val.is_object()) {
            jsonl::emit_error(out, "INIT message must be a JSON object");
            return 1;
        }
        const auto& init_obj = init_val.as_object();

        const auto it_type = init_obj.find("type");
        const auto it_ver = init_obj.find("protocol_version");
        if (it_type == init_obj.end() || !it_type->second.is_string() ||
            it_type->second.as_string() != "INIT") {
            jsonl::emit_error(out, "first message must have type == INIT");
            return 1;
        }
        if (it_ver == init_obj.end() || it_ver->second.as_u64() != 4ULL) {
            jsonl::emit_error(out, "protocol_version must be 4");
            return 1;
        }

        TitanEvalOptions opts;
        opts.engine_name = engine_name;

        if (const auto it = init_obj.find("mode"); it != init_obj.end()) {
            const std::string& m = it->second.as_string();
            if (m != "calc" && m != "list") {
                throw std::invalid_argument("INIT.mode must be calc or list");
            }
        }

        const auto it_targets = init_obj.find("targets");
        if (it_targets == init_obj.end() || !it_targets->second.is_array() ||
            it_targets->second.as_array().empty()) {
            throw std::invalid_argument("INIT.targets must be a non-empty array");
        }
        std::vector<u64> targets;
        targets.reserve(it_targets->second.as_array().size());
        for (const auto& tv : it_targets->second.as_array()) {
            const u64 t = tv.as_u64();
            if (t > MAX_SUPPORTED_INDEX) {
                throw std::invalid_argument("INIT target exceeds MAX_SUPPORTED_INDEX");
            }
            targets.push_back(t);
        }

        if (const auto it = init_obj.find("format"); it != init_obj.end()) {
            opts.format = it->second.as_string();
            if (opts.format != "sci" && opts.format != "bin" && opts.format != "none") {
                throw std::invalid_argument("INIT.format must be sci, bin, or none");
            }
        }
        if (const auto it = init_obj.find("sequence"); it != init_obj.end()) {
            const std::string& seq = it->second.as_string();
            if (seq != "fib" && seq != "lucas" && seq != "pair") {
                throw std::invalid_argument("INIT.sequence must be fib, lucas, or pair");
            }
            opts.sequence = seq;
        }
        if (const auto it = init_obj.find("sci_precision"); it != init_obj.end()) {
            opts.sci_precision = static_cast<int>(it->second.as_u64());
            if (opts.sci_precision < MIN_SCI_PRECISION || opts.sci_precision > MAX_SCI_PRECISION) {
                throw std::invalid_argument("INIT.sci_precision must be in [1, 34]");
            }
        }
        if (const auto it = init_obj.find("punch_hole"); it != init_obj.end()) {
            opts.punch_hole = it->second.as_bool();
        }
        if (const auto it = init_obj.find("leaf_limbs"); it != init_obj.end()) {
            const u64 ll = it->second.as_u64();
            if (ll > 0ULL && ll < 32ULL) {
                throw std::invalid_argument("INIT.leaf_limbs must be 0 or >= 32");
            }
            if (ll >= 32ULL) {
                opts.leaf_limbs = ll;
            }
        }
        if (const auto it = init_obj.find("regime"); it != init_obj.end() &&
            !it->second.as_string().empty()) {
            opts.regime = it->second.as_string();
        }
        if (const auto it = init_obj.find("ram_budget_bytes"); it != init_obj.end()) {
            const u64 rb = it->second.as_u64();
            if (rb > 0ULL) {
                opts.ram_budget_bytes = rb;
            }
        }
        if (const auto it = init_obj.find("compact_mode"); it != init_obj.end() &&
            !it->second.as_string().empty()) {
            opts.compact_mode = it->second.as_string();
        }
        if (const auto it = init_obj.find("output_tmp_path"); it != init_obj.end()) {
            opts.output_tmp_path = it->second.as_string();
        }
        if (opts.format == "bin") {
            if (opts.output_tmp_path.empty()) {
                throw std::invalid_argument("INIT.format == bin requires non-empty output_tmp_path");
            }
            bin_cleanup_path = opts.output_tmp_path;
        }
        if (const auto it = init_obj.find("spill_dir"); it != init_obj.end()) {
            opts.spill_dir = it->second.as_string();
        }
        if (const auto it = init_obj.find("threads"); it != init_obj.end()) {
            opts.threads = static_cast<int>(it->second.as_u64());
        }
        if (const auto it = init_obj.find("merkle_chunk_bytes"); it != init_obj.end()) {
            opts.merkle_chunk_bytes = it->second.as_u64();
            if (opts.merkle_chunk_bytes != 0ULL &&
                !is_valid_merkle_chunk_bytes(opts.merkle_chunk_bytes)) {
                throw std::invalid_argument(
                    "INIT.merkle_chunk_bytes must be 0 or power of 2 in [1 MiB, 64 MiB]");
            }
        }
        if (const auto it = init_obj.find("checkpoint_dir"); it != init_obj.end()) {
            opts.checkpoint_dir = it->second.as_string();
        }
        if (const auto it = init_obj.find("checkpoint_policy"); it != init_obj.end() &&
            !it->second.as_string().empty()) {
            opts.checkpoint_policy = it->second.as_string();
        }
        if (const auto it = init_obj.find("resume_path"); it != init_obj.end()) {
            opts.resume_path = it->second.as_string();
        }
        if (const auto it = init_obj.find("keep_checkpoints"); it != init_obj.end()) {
            opts.keep_checkpoints = it->second.as_bool();
        }

        std::unique_ptr<TitanDagPlan> parsed_dag;
        if (const auto it = init_obj.find("dag"); it != init_obj.end() && it->second.is_object()) {
            parsed_dag =
                std::make_unique<TitanDagPlan>(jsonl::parse_dag_payload(it->second.as_object()));
        }

        ThreadPool pool(static_cast<size_t>(std::max(0, opts.threads)));
        opts.leaf_mul_hook = hook_factory(opts, pool);
        opts.progress_cb = [&](const std::string& phase, u64 step, u64 total, u64 elapsed_ms) {
            jsonl::emit_progress(out, err_log, phase, step, total, elapsed_ms);
        };

        u64 peak_disk_bytes = 0ULL;
        u64 total_read_bytes = 0ULL;
        u64 total_write_bytes = 0ULL;
        std::string io_backend_mode;
        execute_dag_session_pair(
            targets, parsed_dag.get(), opts, pool,
            [&](const TitanCommittedItem& item) -> std::vector<u64> {
                jsonl::emit_commit_item(out, item);

                std::string ch_line;
                const auto st = jsonl::read_bounded_line(in, ch_line);
                if (st == jsonl::ReadStatus::END_OF_STREAM) {
                    throw std::runtime_error("unexpected EOF waiting for CHALLENGE_ITEM");
                }
                if (st == jsonl::ReadStatus::TOO_LONG) {
                    throw std::invalid_argument("CHALLENGE_ITEM exceeds MaxLineBytes (4096)");
                }
                const jsonl::Value ch_val = jsonl::Parser(ch_line).parse_root();
                if (!ch_val.is_object()) {
                    throw std::invalid_argument("CHALLENGE_ITEM must be a JSON object");
                }
                const auto& ch_obj = ch_val.as_object();
                if (ch_obj.at("type").as_string() != "CHALLENGE_ITEM" ||
                    ch_obj.at("protocol_version").as_u64() != 4ULL) {
                    throw std::invalid_argument("expected CHALLENGE_ITEM with protocol_version 4");
                }
                const int got_idx = static_cast<int>(ch_obj.at("item_index").as_i64());
                if (got_idx != item.item_index) {
                    throw std::invalid_argument("CHALLENGE_ITEM item_index mismatch");
                }
                const auto& p_arr = ch_obj.at("primes").as_array();
                if (p_arr.size() < MIN_CHALLENGE_PRIMES || p_arr.size() > MAX_CHALLENGE_PRIMES) {
                    throw std::invalid_argument("CHALLENGE_ITEM primes count must be in [16, 32]");
                }
                std::vector<u64> primes;
                primes.reserve(p_arr.size());
                for (const auto& pv : p_arr) {
                    primes.push_back(pv.as_u64());
                }
                return primes;
            },
            [&](int idx, const std::vector<u64>& fib_res, const std::vector<u64>& lucas_res) {
                jsonl::emit_proof_item(out, idx, fib_res, lucas_res);
            },
            &peak_disk_bytes,
            &io_backend_mode,
            &total_read_bytes,
            &total_write_bytes);

        tmp_guard.armed = false;  // Hand off committed .fibc.tmp to Go verifier for atomic rename.
        jsonl::emit_done(out, targets.size(), peak_disk_bytes, detail::read_vm_hwm_bytes(),
                         io_backend_mode, total_read_bytes, total_write_bytes);
        return 0;
    } catch (const std::exception& ex) {
        jsonl::emit_error(out, ex.what());
        return 1;
    }
}

}  // namespace titan::common
