#pragma once

#include <algorithm>
#include <chrono>
#include <cstddef>
#include <fstream>
#include <functional>
#include <map>
#include <memory>
#include <set>
#include <stdexcept>
#include <unordered_map>
#include <utility>
#include <vector>

#ifndef TITAN_TAKAHASHI_CORE_INCLUDED
#define TITAN_DAG_EVAL_STANDALONE 1
#include "takahashi_titan.hpp"
#undef TITAN_DAG_EVAL_STANDALONE
#endif

namespace titan::common {

// Deterministic Milestone DAG builder mirroring internal/dag/planner.go priorities:
// 1. SMALL (<= 93), 2. ADD_DELTA (1..64), 3. TRIPLE (n%3==0 & n/3 planned), 4. DOUBLE/DOUBLE_ADD1.
[[nodiscard]] inline TitanDagPlan build_deterministic_dag(const std::vector<u64>& targets) {
    if (targets.empty()) {
        throw std::invalid_argument("DAG targets cannot be empty");
    }
    if (targets.size() > MAX_DAG_TARGETS) {
        throw std::invalid_argument("DAG target count exceeds MAX_DAG_TARGETS");
    }
    for (u64 t : targets) {
        if (t > MAX_SUPPORTED_INDEX) {
            throw std::invalid_argument("DAG target exceeds MAX_SUPPORTED_INDEX");
        }
    }

    std::set<u64> unique_sorted(targets.begin(), targets.end());
    struct RawNode {
        u64 n = 0;
        DagOp op = DagOp::SMALL;
        u64 parent_n = 0;
        bool has_parent = false;
        u64 delta = 0;
    };
    std::map<u64, RawNode> planned;

    std::function<void(u64)> ensure_node = [&](u64 n) {
        if (planned.contains(n)) {
            return;
        }
        if (n <= SMALL_FIB_THRESHOLD) {
            planned[n] = RawNode{n, DagOp::SMALL, 0ULL, false, 0ULL};
            return;
        }
        // Priority 2: closest already-planned predecessor p with 1 <= n - p <= 64.
        auto it = planned.lower_bound(n);
        if (it != planned.begin()) {
            --it;
            const u64 p = it->first;
            if (n > p && (n - p) <= MAX_DAG_ADD_DELTA) {
                planned[n] = RawNode{n, DagOp::ADD_DELTA, p, true, n - p};
                return;
            }
        }
        // Priority 3: TRIPLE if n % 3 == 0 and n/3 is already planned or in unique_sorted.
        if (n % 3ULL == 0ULL) {
            const u64 third = n / 3ULL;
            if (planned.contains(third) || unique_sorted.contains(third)) {
                ensure_node(third);
                planned[n] = RawNode{n, DagOp::TRIPLE, third, true, 0ULL};
                return;
            }
        }
        // Priority 4: DOUBLE / DOUBLE_ADD1 from k = n / 2.
        const u64 half = n >> 1U;
        ensure_node(half);
        planned[n] =
            RawNode{n, ((n & 1ULL) == 0ULL) ? DagOp::DOUBLE : DagOp::DOUBLE_ADD1, half, true, 0ULL};
    };

    for (u64 t : unique_sorted) {
        ensure_node(t);
    }

    // Topological order equals ascending n since every parent satisfies parent_n < n.
    TitanDagPlan plan;
    plan.nodes.reserve(planned.size());
    std::unordered_map<u64, int> n_to_id;
    n_to_id.reserve(planned.size());

    int next_id = 0;
    for (const auto& [n, rn] : planned) {
        TitanDagNode node;
        node.id = next_id;
        node.n = n;
        node.op = rn.op;
        node.parent_a = rn.has_parent ? n_to_id.at(rn.parent_n) : -1;
        node.parent_b = -1;
        node.delta = rn.delta;
        node.ref_count = 0;
        plan.nodes.push_back(std::move(node));
        n_to_id[n] = next_id;
        ++next_id;
    }

    std::vector<int> last_use(plan.nodes.size(), -1);
    for (const auto& node : plan.nodes) {
        if (node.parent_a >= 0) {
            ++plan.nodes[static_cast<size_t>(node.parent_a)].ref_count;
            last_use[static_cast<size_t>(node.parent_a)] = node.id;
        }
    }

    std::vector<bool> is_target(plan.nodes.size(), false);
    plan.target_node_ids.reserve(targets.size());
    for (u64 t : targets) {
        const int id = n_to_id.at(t);
        plan.target_node_ids.push_back(id);
        ++plan.nodes[static_cast<size_t>(id)].ref_count;
        is_target[static_cast<size_t>(id)] = true;
    }

    for (size_t id = 0; id < plan.nodes.size(); ++id) {
        if (!is_target[id] && last_use[id] >= 0) {
            plan.nodes[static_cast<size_t>(last_use[id])].free_parents.push_back(
                static_cast<int>(id));
        }
    }

    return plan;
}

inline void execute_dag_session_pair(
    const std::vector<u64>& targets,
    const TitanDagPlan* optional_dag,
    const TitanEvalOptions& opts,
    ThreadPool& pool,
    const std::function<std::vector<u64>(const TitanCommittedItem&)>& on_commit_get_challenge,
    const std::function<void(int, const std::vector<u64>&, const std::vector<u64>&)>& on_proof_pair,
    u64* out_peak_disk_bytes = nullptr,
    std::string* out_io_backend_mode = nullptr,
    u64* out_total_read_bytes = nullptr,
    u64* out_total_write_bytes = nullptr) {
    if (targets.empty()) {
        throw std::invalid_argument("targets cannot be empty");
    }
    if (!detail::is_valid_sequence(opts.sequence)) {
        throw std::invalid_argument("sequence must be fib, lucas, or pair");
    }
    const std::string_view seq = detail::normalized_sequence(opts.sequence);

    u64 total_bin_bytes = 0ULL;

    // Single-target fast path avoids storing pairs in DAG table (minimal RAM for F(100B) & full R3 OOC).
    if (targets.size() == 1 && optional_dag == nullptr) {
        TitanSessionState state;
        const TitanCommittedItem item =
            compute_target_pre_challenge(targets[0], 0, opts, pool, state);
        if (opts.format == "bin") {
            if (seq == "fib") {
                total_bin_bytes = 24ULL + item.limbs * 8ULL;
            } else if (seq == "lucas") {
                total_bin_bytes = 24ULL + item.lucas_limbs * 8ULL;
            } else {
                total_bin_bytes = (24ULL + item.limbs * 8ULL) + (24ULL + item.lucas_limbs * 8ULL);
            }
        }
        const std::vector<u64> primes = on_commit_get_challenge(item);
        const auto [fib_residues, lucas_residues] =
            evaluate_challenge_pair_and_release(primes, state, &pool);
        on_proof_pair(0, fib_residues, lucas_residues);

        // D-08 auto-purge checkpoint directories on complete success unless keep_checkpoints opt-in
        if (!opts.keep_checkpoints) {
            if (!opts.checkpoint_dir.empty()) {
                purge_checkpoint_dir(opts.checkpoint_dir);
            }
            if (!opts.resume_path.empty() && opts.resume_path != opts.checkpoint_dir) {
                purge_checkpoint_dir(opts.resume_path);
            }
        }
        if (out_peak_disk_bytes != nullptr) {
            *out_peak_disk_bytes = std::max(total_bin_bytes, state.peak_disk_bytes());
        }
        if (out_io_backend_mode != nullptr && !state.io_backend_mode().empty()) {
            *out_io_backend_mode = state.io_backend_mode();
        }
        if (out_total_read_bytes != nullptr) {
            *out_total_read_bytes = state.total_read_bytes();
        }
        if (out_total_write_bytes != nullptr) {
            *out_total_write_bytes = state.total_write_bytes() + total_bin_bytes;
        }
        return;
    }

    TitanDagPlan local_plan;
    const TitanDagPlan* plan = optional_dag;
    if (plan == nullptr) {
        local_plan = build_deterministic_dag(targets);
        plan = &local_plan;
    }

    if (plan->target_node_ids.size() != targets.size()) {
        throw std::invalid_argument("DAG target_node_ids length mismatch");
    }

    // Determine which nodes need the pair (F(n), F(n+1)): all parents, plus target nodes when
    // sequence != "fib" so L(n) = 2*F(n+1) - F(n) is derived in O(L) linear time.
    std::vector<bool> needed_as_parent(plan->nodes.size(), false);
    for (const auto& node : plan->nodes) {
        if (node.parent_a >= 0) {
            if (node.parent_a >= node.id ||
                static_cast<size_t>(node.parent_a) >= plan->nodes.size()) {
                throw std::invalid_argument("DAG parent_a out of topological bounds");
            }
            needed_as_parent[static_cast<size_t>(node.parent_a)] = true;
        }
    }
    if (seq != "fib") {
        for (int nid : plan->target_node_ids) {
            if (nid < 0 || static_cast<size_t>(nid) >= plan->nodes.size()) {
                throw std::invalid_argument("DAG target_node_id out of bounds");
            }
            needed_as_parent[static_cast<size_t>(nid)] = true;
        }
    }

    struct NodeVal {
        std::vector<u64> fn;
        std::vector<u64> fn1;
        bool has_pair = false;
        bool parent_cassini_ok = true;
    };
    std::vector<NodeVal> vals(plan->nodes.size());

    const auto t_start = std::chrono::steady_clock::now();
    const u64 total_nodes = static_cast<u64>(plan->nodes.size());

    for (size_t idx = 0; idx < plan->nodes.size(); ++idx) {
        detail::check_not_stopped();
        const TitanDagNode& node = plan->nodes[idx];
        if (opts.progress_cb) {
            const auto now = std::chrono::steady_clock::now();
            const u64 ms = static_cast<u64>(
                std::chrono::duration_cast<std::chrono::milliseconds>(now - t_start).count());
            opts.progress_cb("dag_node", static_cast<u64>(idx + 1), total_nodes, ms);
        }

        NodeVal& dst = vals[idx];
        const bool need_pair = needed_as_parent[idx];

        if (node.op == DagOp::SMALL) {
            auto [f0, f1] = detail::fib_pair_small(node.n);
            dst.fn = std::move(f0);
            if (need_pair) {
                dst.fn1 = std::move(f1);
                dst.has_pair = true;
            }
            dst.parent_cassini_ok = true;
        } else if (node.op == DagOp::ADD_DELTA) {
            const NodeVal& p = vals[static_cast<size_t>(node.parent_a)];
            std::vector<u64> a = p.fn;
            std::vector<u64> b = p.fn1;
            for (u64 d = 0; d < node.delta; ++d) {
                std::vector<u64> c = detail::add_big(a, b);
                a = std::move(b);
                b = std::move(c);
            }
            dst.fn = std::move(a);
            if (need_pair) {
                dst.fn1 = std::move(b);
                dst.has_pair = true;
            }
            dst.parent_cassini_ok = p.parent_cassini_ok;
        } else if (node.op == DagOp::TRIPLE) {
            const NodeVal& p = vals[static_cast<size_t>(node.parent_a)];
            const u64 k = plan->nodes[static_cast<size_t>(node.parent_a)].n;
            dst.parent_cassini_ok = detail::check_parent_cassini_m1(k, p.fn, p.fn1);
            // F(3k) = F(k) * (5 * F(k)^2 + 3 * (-1)^k)
            const std::vector<u64> a = detail::mul_big(p.fn, p.fn, true, opts, pool);
            std::vector<u64> five_a = detail::mul_u64_big(a, 5ULL);
            if ((k & 1ULL) == 0ULL) {
                detail::add_u64_inplace(five_a, 3ULL);
            } else {
                detail::sub_u64_inplace(five_a, 3ULL);
            }
            dst.fn = detail::mul_big(p.fn, five_a, false, opts, pool);
            if (need_pair) {
                // F(3k+1) = F(2k+1)*F(k+1) + F(2k)*F(k)
                const std::vector<u64> b = detail::mul_big(p.fn1, p.fn1, true, opts, pool);
                const std::vector<u64> f2k1 = detail::add_big(b, a);
                std::vector<u64> two_b = detail::shl1_big(b);
                std::vector<u64> three_a = detail::mul_u64_big(a, 3ULL);
                std::vector<u64> f2k;
                if ((k & 1ULL) != 0ULL) {
                    detail::add_u64_inplace(two_b, 2ULL);
                    f2k = detail::sub_big(two_b, three_a);
                } else {
                    detail::add_u64_inplace(three_a, 2ULL);
                    f2k = detail::sub_big(two_b, three_a);
                }
                const std::vector<u64> t1 = detail::mul_big(f2k1, p.fn1, false, opts, pool);
                const std::vector<u64> t2 = detail::mul_big(f2k, p.fn, false, opts, pool);
                dst.fn1 = detail::add_big(t1, t2);
                dst.has_pair = true;
            }
        } else {
            // DagOp::DOUBLE or DagOp::DOUBLE_ADD1
            const NodeVal& p = vals[static_cast<size_t>(node.parent_a)];
            const u64 k = plan->nodes[static_cast<size_t>(node.parent_a)].n;
            dst.parent_cassini_ok = detail::check_parent_cassini_m1(k, p.fn, p.fn1);
            if (!need_pair) {
                dst.fn = detail::lucas_final_one_product_huge(
                             node.n, HugeU64Vec::from_vector(p.fn), HugeU64Vec::from_vector(p.fn1),
                             opts, pool)
                             .to_vector();
            } else {
                HugeU64Vec f2k_h;
                HugeU64Vec f2k1_h;
                detail::takahashi_v3_double_pair_huge(k, p.fn.data(), p.fn.size(), p.fn1.data(),
                                                      p.fn1.size(), f2k_h, f2k1_h, opts, pool);
                std::vector<u64> f2k = f2k_h.to_vector();
                std::vector<u64> f2k1 = f2k1_h.to_vector();
                if (node.op == DagOp::DOUBLE) {
                    dst.fn = std::move(f2k);
                    dst.fn1 = std::move(f2k1);
                } else {
                    std::vector<u64> f2k2 = detail::add_big(f2k1, f2k);
                    dst.fn = std::move(f2k1);
                    dst.fn1 = std::move(f2k2);
                }
                dst.has_pair = true;
            }
        }

        // Release dead non-target parents immediately.
        for (int dead_id : node.free_parents) {
            if (dead_id >= 0 && static_cast<size_t>(dead_id) < vals.size()) {
                vals[static_cast<size_t>(dead_id)].fn.clear();
                vals[static_cast<size_t>(dead_id)].fn.shrink_to_fit();
                vals[static_cast<size_t>(dead_id)].fn1.clear();
                vals[static_cast<size_t>(dead_id)].fn1.shrink_to_fit();
                vals[static_cast<size_t>(dead_id)].has_pair = false;
            }
        }
    }

    // Track remaining target references per node so target memory is freed as soon as last used.
    std::vector<int> remaining_target_uses(plan->nodes.size(), 0);
    for (int nid : plan->target_node_ids) {
        if (nid < 0 || static_cast<size_t>(nid) >= plan->nodes.size()) {
            throw std::invalid_argument("DAG target_node_id out of bounds");
        }
        ++remaining_target_uses[static_cast<size_t>(nid)];
    }

    std::unique_ptr<std::ofstream> bin_out;
    if (opts.format == "bin") {
        if (opts.output_tmp_path.empty()) {
            throw std::invalid_argument("format == bin requires non-empty output_tmp_path");
        }
        bin_out = std::make_unique<std::ofstream>(opts.output_tmp_path,
                                                  std::ios::binary | std::ios::trunc);
        if (!bin_out->good()) {
            throw std::runtime_error("unable to open output_tmp_path for writing");
        }
    }

    for (size_t item_idx = 0; item_idx < targets.size(); ++item_idx) {
        const int nid = plan->target_node_ids[item_idx];
        NodeVal& nv = vals[static_cast<size_t>(nid)];
        --remaining_target_uses[static_cast<size_t>(nid)];
        const bool last_use = (remaining_target_uses[static_cast<size_t>(nid)] == 0);

        detail::FrameCommitResult fib_res;
        detail::FrameCommitResult lucas_res;
        std::vector<u64> lucas_val;

        if (seq != "lucas") {
            fib_res = detail::commit_frame_single_pass(
                targets[item_idx], false, nv.fn.data(), nv.fn.size(), opts, bin_out.get(),
                &total_bin_bytes, &pool);
        }
        if (seq != "fib") {
            lucas_val = detail::linear_comb_nonneg_par(nv.fn1, 2LL, nv.fn, -1LL, 0LL, pool);
            lucas_res = detail::commit_frame_single_pass(
                targets[item_idx], true, lucas_val.data(), lucas_val.size(), opts, bin_out.get(),
                &total_bin_bytes, &pool);
        }

        TitanCommittedItem item = detail::build_committed_item_from_frames(
            targets[item_idx], static_cast<int>(item_idx), nv.parent_cassini_ok, seq, opts,
            (seq == "lucas") ? nullptr : &fib_res,
            (seq == "fib") ? nullptr : &lucas_res);

        TitanSessionState item_state;
        if (seq == "fib") {
            if (last_use) {
                item_state.set_committed_limbs(std::move(nv.fn));
                nv.fn.clear();
                nv.fn.shrink_to_fit();
                nv.fn1.clear();
                nv.fn1.shrink_to_fit();
            } else {
                item_state.set_committed_limbs(nv.fn);
            }
        } else if (seq == "lucas") {
            item_state.set_committed_lucas_limbs(std::move(lucas_val));
            if (last_use) {
                nv.fn.clear();
                nv.fn.shrink_to_fit();
                nv.fn1.clear();
                nv.fn1.shrink_to_fit();
            }
        } else {
            if (last_use) {
                item_state.set_committed_pair_limbs(std::move(nv.fn), std::move(lucas_val));
                nv.fn.clear();
                nv.fn.shrink_to_fit();
                nv.fn1.clear();
                nv.fn1.shrink_to_fit();
            } else {
                item_state.set_committed_pair_limbs(nv.fn, std::move(lucas_val));
            }
        }

        const std::vector<u64> primes = on_commit_get_challenge(item);
        const auto [fib_residues, lucas_residues] =
            evaluate_challenge_pair_and_release(primes, item_state, &pool);
        on_proof_pair(static_cast<int>(item_idx), fib_residues, lucas_residues);
    }

    if (out_peak_disk_bytes != nullptr) {
        *out_peak_disk_bytes = total_bin_bytes;
    }
}

inline void execute_dag_session(
    const std::vector<u64>& targets,
    const TitanDagPlan* optional_dag,
    const TitanEvalOptions& opts,
    ThreadPool& pool,
    const std::function<std::vector<u64>(const TitanCommittedItem&)>& on_commit_get_challenge,
    const std::function<void(int, const std::vector<u64>&)>& on_proof,
    u64* out_peak_disk_bytes = nullptr,
    std::string* out_io_backend_mode = nullptr,
    u64* out_total_read_bytes = nullptr,
    u64* out_total_write_bytes = nullptr) {
    execute_dag_session_pair(
        targets, optional_dag, opts, pool, on_commit_get_challenge,
        [&](int idx, const std::vector<u64>& fib_res, const std::vector<u64>& lucas_res) {
            on_proof(idx, !fib_res.empty() ? fib_res : lucas_res);
        },
        out_peak_disk_bytes, out_io_backend_mode, out_total_read_bytes, out_total_write_bytes);
}

}  // namespace titan::common
