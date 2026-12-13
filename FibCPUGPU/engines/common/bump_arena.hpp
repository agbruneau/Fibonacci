#pragma once

#include <cassert>
#include <cstddef>
#include <cstdint>
#include <cstring>
#include <new>
#include <stdexcept>

namespace fib::common {

// -----------------------------------------------------------------------------
// Zero-allocation scoped arena for Fast Doubling + recursive multiplication.
// PRD GM-FIBCPU-04 / T04: pre-allocated >= 32 * n + 4096 uint64 words with
// hard capacity check (never reallocates or calls malloc inside hot recursion).
// -----------------------------------------------------------------------------

class BumpArena {
public:
    explicit BumpArena(size_t capacity_words)
        : buf_(nullptr), capacity_(capacity_words), top_(0ULL) {
        if (capacity_words > 0ULL) {
            void* raw = ::operator new(capacity_words * sizeof(uint64_t), std::align_val_t(64));
            buf_ = static_cast<uint64_t*>(raw);
        }
    }

    ~BumpArena() {
        if (buf_ != nullptr) {
            ::operator delete(buf_, std::align_val_t(64));
            buf_ = nullptr;
        }
    }

    BumpArena(const BumpArena&) = delete;
    BumpArena& operator=(const BumpArena&) = delete;

    BumpArena(BumpArena&& other) noexcept
        : buf_(other.buf_), capacity_(other.capacity_), top_(other.top_) {
        other.buf_ = nullptr;
        other.capacity_ = 0ULL;
        other.top_ = 0ULL;
    }

    BumpArena& operator=(BumpArena&& other) noexcept {
        if (this != &other) {
            if (buf_ != nullptr) {
                ::operator delete(buf_, std::align_val_t(64));
            }
            buf_ = other.buf_;
            capacity_ = other.capacity_;
            top_ = other.top_;
            other.buf_ = nullptr;
            other.capacity_ = 0ULL;
            other.top_ = 0ULL;
        }
        return *this;
    }

    [[nodiscard]] size_t save() const noexcept {
        return top_;
    }

    void restore(size_t mark) noexcept {
        assert(mark <= top_);
        top_ = mark;
    }

    void reset() noexcept {
        top_ = 0ULL;
    }

    [[nodiscard]] size_t capacity() const noexcept {
        return capacity_;
    }

    [[nodiscard]] size_t used() const noexcept {
        return top_;
    }

    [[nodiscard]] size_t remaining() const noexcept {
        return capacity_ - top_;
    }

    // Allocate `words` uint64 limbs aligned to 64 bytes (8 words) to stay cache-line aligned.
    // Throws std::bad_alloc if capacity is exceeded (hard capacity check).
    [[nodiscard]] uint64_t* alloc(size_t words) {
        size_t aligned_top = (top_ + 7ULL) & ~7ULL;
        if (words > capacity_ || aligned_top > capacity_ - words) {
            throw std::bad_alloc();
        }
        uint64_t* ptr = buf_ + aligned_top;
        top_ = aligned_top + words;
        return ptr;
    }

    [[nodiscard]] uint64_t* alloc_zero(size_t words) {
        uint64_t* ptr = alloc(words);
        if (words > 0ULL) {
            std::memset(ptr, 0, words * sizeof(uint64_t));
        }
        return ptr;
    }

    class Scope {
    public:
        explicit Scope(BumpArena& arena) noexcept : arena_(arena), mark_(arena.save()) {}
        ~Scope() { arena_.restore(mark_); }
        Scope(const Scope&) = delete;
        Scope& operator=(const Scope&) = delete;

    private:
        BumpArena& arena_;
        size_t mark_;
    };

private:
    uint64_t* buf_;
    size_t capacity_;
    size_t top_;
};

// Required capacity rule per PRD §3.1 / T04: >= 32 * n + 4096 uint64 words.
[[nodiscard]] constexpr size_t recommended_arena_words(size_t max_limbs) noexcept {
    return 32ULL * max_limbs + 4096ULL;
}

} // namespace fib::common
