#include "fib_internal.h"

#include <ctype.h>
#include <errno.h>
#include <inttypes.h>
#include <limits.h>
#include <math.h>
#include <pthread.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

_Static_assert(sizeof(mp_size_t) == 8, "mp_size_t must be 64-bit");
_Static_assert(sizeof(mp_limb_t) == 8, "mp_limb_t must be 64-bit");
_Static_assert(sizeof(unsigned long) == 8, "unsigned long must be 64-bit for MPFR shifts");
_Static_assert(sizeof(size_t) == 8, "size_t must be 64-bit");

const uint64_t fib_small_table[94] = {
    UINT64_C(0),
    UINT64_C(1),
    UINT64_C(1),
    UINT64_C(2),
    UINT64_C(3),
    UINT64_C(5),
    UINT64_C(8),
    UINT64_C(13),
    UINT64_C(21),
    UINT64_C(34),
    UINT64_C(55),
    UINT64_C(89),
    UINT64_C(144),
    UINT64_C(233),
    UINT64_C(377),
    UINT64_C(610),
    UINT64_C(987),
    UINT64_C(1597),
    UINT64_C(2584),
    UINT64_C(4181),
    UINT64_C(6765),
    UINT64_C(10946),
    UINT64_C(17711),
    UINT64_C(28657),
    UINT64_C(46368),
    UINT64_C(75025),
    UINT64_C(121393),
    UINT64_C(196418),
    UINT64_C(317811),
    UINT64_C(514229),
    UINT64_C(832040),
    UINT64_C(1346269),
    UINT64_C(2178309),
    UINT64_C(3524578),
    UINT64_C(5702887),
    UINT64_C(9227465),
    UINT64_C(14930352),
    UINT64_C(24157817),
    UINT64_C(39088169),
    UINT64_C(63245986),
    UINT64_C(102334155),
    UINT64_C(165580141),
    UINT64_C(267914296),
    UINT64_C(433494437),
    UINT64_C(701408733),
    UINT64_C(1134903170),
    UINT64_C(1836311903),
    UINT64_C(2971215073),
    UINT64_C(4807526976),
    UINT64_C(7778742049),
    UINT64_C(12586269025),
    UINT64_C(20365011074),
    UINT64_C(32951280099),
    UINT64_C(53316291173),
    UINT64_C(86267571272),
    UINT64_C(139583862445),
    UINT64_C(225851433717),
    UINT64_C(365435296162),
    UINT64_C(591286729879),
    UINT64_C(956722026041),
    UINT64_C(1548008755920),
    UINT64_C(2504730781961),
    UINT64_C(4052739537881),
    UINT64_C(6557470319842),
    UINT64_C(10610209857723),
    UINT64_C(17167680177565),
    UINT64_C(27777890035288),
    UINT64_C(44945570212853),
    UINT64_C(72723460248141),
    UINT64_C(117669030460994),
    UINT64_C(190392490709135),
    UINT64_C(308061521170129),
    UINT64_C(498454011879264),
    UINT64_C(806515533049393),
    UINT64_C(1304969544928657),
    UINT64_C(2111485077978050),
    UINT64_C(3416454622906707),
    UINT64_C(5527939700884757),
    UINT64_C(8944394323791464),
    UINT64_C(14472334024676221),
    UINT64_C(23416728348467685),
    UINT64_C(37889062373143906),
    UINT64_C(61305790721611591),
    UINT64_C(99194853094755497),
    UINT64_C(160500643816367088),
    UINT64_C(259695496911122585),
    UINT64_C(420196140727489673),
    UINT64_C(679891637638612258),
    UINT64_C(1100087778366101931),
    UINT64_C(1779979416004714189),
    UINT64_C(2880067194370816120),
    UINT64_C(4660046610375530309),
    UINT64_C(7540113804746346429),
    UINT64_C(12200160415121876738)
};

static inline uint64_t u64_bitlen(uint64_t x) {
    return (x == 0ULL) ? 0ULL : (uint64_t)(64 - __builtin_clzll(x));
}

static inline uint64_t mulmod_u64(uint64_t a, uint64_t b, uint64_t mod) {
    return (uint64_t)(((fib_u128_t)a * (fib_u128_t)b) % mod);
}

uint64_t fib_reduce_mod_u64(mp_srcptr limbs, mp_size_t num_limbs, uint64_t mod) {
    if (limbs == NULL || num_limbs <= 0 || mod <= 1ULL) {
        return 0ULL;
    }
    return (uint64_t)mpn_mod_1(limbs, num_limbs, (mp_limb_t)mod);
}

typedef struct {
    mp_srcptr limbs;
    mp_size_t len;
    uint64_t mod;
    uint64_t result;
} pair_mod_job_t;

static void *pair_mod_worker(void *arg) {
    pair_mod_job_t *job = (pair_mod_job_t *)arg;
    job->result = fib_reduce_mod_u64(job->limbs, job->len, job->mod);
    return NULL;
}

static void reduce_pair_mod_u64(mp_srcptr a, mp_size_t an,
                                mp_srcptr b, mp_size_t bn,
                                uint64_t mod,
                                uint64_t *out_a, uint64_t *out_b) {
    if (an >= 65536 && bn >= 65536 && flint_get_num_threads() >= 2) {
        pair_mod_job_t job = { b, bn, mod, 0ULL };
        pthread_t th;
        if (pthread_create(&th, NULL, pair_mod_worker, &job) == 0) {
            *out_a = fib_reduce_mod_u64(a, an, mod);
            (void)pthread_join(th, NULL);
            *out_b = job.result;
            return;
        }
    }
    *out_a = fib_reduce_mod_u64(a, an, mod);
    *out_b = fib_reduce_mod_u64(b, bn, mod);
}

void fib_pair_free(fib_pair_t *pair) {
    if (pair == NULL) {
        return;
    }
    free(pair->fn);
    free(pair->fnm1);
    pair->fn = NULL;
    pair->fnm1 = NULL;
    pair->fn_len = 0;
    pair->fnm1_len = 0;
    pair->bitlen = 0;
    pair->doubling_ok = 0;
}

static int verify_last_doubling_step(uint64_t a_m, uint64_t c_m, int s_in, int bit0,
                                     mp_srcptr fn, mp_size_t fn_len,
                                     mp_srcptr fnm1, mp_size_t fnm1_len) {
    const uint64_t p = FIB_INTERNAL_CHECK_PRIME;
    uint64_t fn_m = 0ULL;
    uint64_t fnm1_m = 0ULL;
    reduce_pair_mod_u64(fn, fn_len, fnm1, fnm1_len, p, &fn_m, &fnm1_m);

    uint64_t sa_m = mulmod_u64(a_m, a_m, p);
    uint64_t sc_m = mulmod_u64(c_m, c_m, p);
    uint64_t f2km1_m = (sa_m + sc_m) % p;
    uint64_t four_sa_m = mulmod_u64(4ULL, sa_m, p);
    uint64_t diff_m = (four_sa_m >= sc_m) ? (four_sa_m - sc_m) : (four_sa_m + p - sc_m);
    uint64_t f2kp1_m;
    if ((s_in & 1) == 0) {
        f2kp1_m = (diff_m + 2ULL) % p;
    } else {
        f2kp1_m = (diff_m >= 2ULL) ? (diff_m - 2ULL) : (diff_m + p - 2ULL);
    }
    uint64_t f2k_m = (f2kp1_m >= f2km1_m) ? (f2kp1_m - f2km1_m) : (f2kp1_m + p - f2km1_m);

    if (bit0 == 0) {
        return (fn_m == f2k_m && fnm1_m == f2km1_m) ? 1 : 0;
    }
    return (fn_m == f2kp1_m && fnm1_m == f2k_m) ? 1 : 0;
}

int fib_compute_pair(uint64_t n, fib_pair_t *out_pair) {
    if (out_pair == NULL) {
        return -1;
    }
    memset(out_pair, 0, sizeof(*out_pair));

    if (n <= 93ULL) {
        uint64_t fn_val = fib_small_table[n];
        uint64_t fnm1_val = (n == 0ULL) ? 1ULL : fib_small_table[n - 1ULL];

        if (fn_val != 0ULL) {
            out_pair->fn = (mp_ptr)malloc(sizeof(mp_limb_t));
            if (out_pair->fn == NULL) {
                return -1;
            }
            out_pair->fn[0] = (mp_limb_t)fn_val;
            out_pair->fn_len = 1;
            out_pair->bitlen = u64_bitlen(fn_val);
        }
        if (fnm1_val != 0ULL) {
            out_pair->fnm1 = (mp_ptr)malloc(sizeof(mp_limb_t));
            if (out_pair->fnm1 == NULL) {
                fib_pair_free(out_pair);
                return -1;
            }
            out_pair->fnm1[0] = (mp_limb_t)fnm1_val;
            out_pair->fnm1_len = 1;
        }
        out_pair->doubling_ok = 1;
        return 0;
    }

    int top_bit = 63 - __builtin_clzll(n);
    uint64_t k = 1ULL;
    uint64_t fk = 1ULL;
    uint64_t fkp1 = 1ULL;
    int i = top_bit - 1;

    while (i >= 0) {
        uint64_t bit = (n >> i) & 1ULL;
        uint64_t next_idx = (k << 1) | bit;
        if (next_idx > 92ULL) {
            break;
        }
        uint64_t two_fkp1_minus_fk = (fkp1 << 1) - fk;
        uint64_t f2k = fk * two_fkp1_minus_fk;
        uint64_t f2kp1 = fk * fk + fkp1 * fkp1;
        if (bit == 0ULL) {
            fk = f2k;
            fkp1 = f2kp1;
        } else {
            fk = f2kp1;
            fkp1 = f2k + f2kp1;
        }
        k = next_idx;
        i--;
    }

    uint64_t est_bits = fib_estimate_bitlen(n);
    uint64_t est_limbs = (est_bits == 0ULL) ? 1ULL : ((est_bits - 1ULL) / 64ULL + 1ULL);
    if (est_limbs > (UINT64_MAX / sizeof(mp_limb_t)) - 16ULL ||
        est_limbs > (uint64_t)PTRDIFF_MAX - 16ULL) {
        return -1;
    }
    mp_size_t buf_cap = (mp_size_t)est_limbs + 8;

    mp_ptr buf_a = (mp_ptr)malloc((size_t)buf_cap * sizeof(mp_limb_t));
    mp_ptr buf_c = (mp_ptr)malloc((size_t)buf_cap * sizeof(mp_limb_t));
    mp_ptr buf_t = (mp_ptr)malloc((size_t)buf_cap * sizeof(mp_limb_t));
    if (buf_a == NULL || buf_c == NULL || buf_t == NULL) {
        free(buf_a);
        free(buf_c);
        free(buf_t);
        return -1;
    }

    buf_a[0] = (mp_limb_t)fk;
    buf_c[0] = (mp_limb_t)(fkp1 - fk);
    mp_size_t an = 1;
    mp_size_t cn = 1;
    int s = (int)(k & 1ULL);

    uint64_t last_a_mod = 0ULL;
    uint64_t last_c_mod = 0ULL;
    int last_s_in = 0;

    for (; i >= 0; i--) {
        int bit_i = (int)((n >> i) & 1ULL);
        mp_size_t need = 2 * an + 2;
        if (need > buf_cap) {
            mp_ptr na = (mp_ptr)realloc(buf_a, (size_t)need * sizeof(mp_limb_t));
            if (na == NULL) {
                free(buf_a);
                free(buf_c);
                free(buf_t);
                return -1;
            }
            buf_a = na;
            mp_ptr nc = (mp_ptr)realloc(buf_c, (size_t)need * sizeof(mp_limb_t));
            if (nc == NULL) {
                free(buf_a);
                free(buf_c);
                free(buf_t);
                return -1;
            }
            buf_c = nc;
            mp_ptr nt = (mp_ptr)realloc(buf_t, (size_t)need * sizeof(mp_limb_t));
            if (nt == NULL) {
                free(buf_a);
                free(buf_c);
                free(buf_t);
                return -1;
            }
            buf_t = nt;
            buf_cap = need;
        }

        if (i == 0) {
            reduce_pair_mod_u64(buf_a, an, buf_c, cn, FIB_INTERNAL_CHECK_PRIME, &last_a_mod, &last_c_mod);
            last_s_in = s;
        }

        /* Step 1: buf_t = S_a = a^2; buf_a becomes free scratch. */
        flint_mpn_sqr(buf_t, buf_a, an);
        mp_size_t san = 2 * an;
        MPN_NORM(buf_t, san);

        /* Step 2: buf_a = S_c = c^2; buf_c becomes free scratch. */
        mp_size_t scn = 0;
        if (cn > 0) {
            flint_mpn_sqr(buf_a, buf_c, cn);
            scn = 2 * cn;
            MPN_NORM(buf_a, scn);
        }

        /* Step 3: buf_c = u = 4*S_a - S_c + 2*(-1)^k = F(2k + 1). */
        mp_limb_t lsh_cy = mpn_lshift(buf_c, buf_t, san, 2);
        mp_size_t un = san;
        if (lsh_cy != 0) {
            buf_c[un++] = lsh_cy;
        }
        if (scn > 0) {
            mpn_sub(buf_c, buf_c, un, buf_a, scn);
        }
        MPN_NORM(buf_c, un);
        if ((s & 1) == 0) {
            mp_limb_t add_cy = mpn_add_1(buf_c, buf_c, un, (mp_limb_t)2);
            if (add_cy != 0) {
                buf_c[un++] = add_cy;
            }
        } else {
            mpn_sub_1(buf_c, buf_c, un, (mp_limb_t)2);
            MPN_NORM(buf_c, un);
        }

        /* Step 4: buf_t = F(2k - 1) = S_a + S_c; buf_a becomes free scratch. */
        mp_size_t f2km1_n = san;
        if (scn > 0) {
            if (san >= scn) {
                mp_limb_t add_cy = mpn_add(buf_t, buf_t, san, buf_a, scn);
                if (add_cy != 0) {
                    buf_t[f2km1_n++] = add_cy;
                }
            } else {
                mp_limb_t add_cy = mpn_add(buf_t, buf_a, scn, buf_t, san);
                f2km1_n = scn;
                if (add_cy != 0) {
                    buf_t[f2km1_n++] = add_cy;
                }
            }
        }
        MPN_NORM(buf_t, f2km1_n);

        /* Step 5: Advance (buf_a, buf_c, buf_t) by pointer swap without reallocations. */
        if (bit_i == 0) {
            /* (F(2k), F(2k - 1)) = (u - F(2k - 1), F(2k - 1)) */
            mpn_sub(buf_c, buf_c, un, buf_t, f2km1_n);
            MPN_NORM(buf_c, un);
            mp_ptr old_a = buf_a;
            buf_a = buf_c;
            buf_c = buf_t;
            buf_t = old_a;
            an = un;
            cn = f2km1_n;
            s = 0;
        } else {
            /* (F(2k + 1), F(2k)) = (u, u - F(2k - 1)) */
            mpn_sub(buf_a, buf_c, un, buf_t, f2km1_n);
            mp_size_t f2k_n = un;
            MPN_NORM(buf_a, f2k_n);
            mp_ptr old_a = buf_a;
            buf_a = buf_c;
            buf_c = old_a;
            an = un;
            cn = f2k_n;
            s = 1;
        }
    }

    free(buf_t);
    out_pair->fn = buf_a;
    out_pair->fn_len = an;
    out_pair->fnm1 = buf_c;
    out_pair->fnm1_len = cn;
    out_pair->bitlen = (an > 0) ? ((uint64_t)(an - 1) * 64ULL + u64_bitlen(buf_a[an - 1])) : 0ULL;
    out_pair->doubling_ok = verify_last_doubling_step(
        last_a_mod, last_c_mod, last_s_in, (int)(n & 1ULL),
        buf_a, an, buf_c, cn);
    return 0;
}

uint64_t fib_estimate_bitlen(uint64_t n) {
    if (n == 0ULL) {
        return 0ULL;
    }
    if (n <= 93ULL) {
        return u64_bitlen(fib_small_table[n]);
    }
    /* log2(phi) = 0.694241913630617301739..., 0.5*log2(5) = 1.160964047443681173935... */
    const long double log2_phi = 0.694241913630617301739L;
    const long double half_log2_5 = 1.160964047443681173935L;
    long double bits = (long double)n * log2_phi - half_log2_5;
    if (bits < 1.0L) {
        return 1ULL;
    }
    return (uint64_t)bits + 2ULL;
}

static int largest_pow2_le_8(long nproc) {
    if (nproc >= 8) {
        return 8;
    }
    if (nproc >= 4) {
        return 4;
    }
    if (nproc >= 2) {
        return 2;
    }
    return 1;
}

int fib_select_auto_threads(long nproc, uint64_t final_half_limbs, uint64_t mem_avail_bytes, double *out_ram_factor) {
    /* EXT-01 / PRD 3.2: bn_bound(np=6)=144789875, bn_bound(np=7)=613493872 limbs. */
    const uint64_t bn_np6_max = UINT64_C(144789875);
    const uint64_t bn_np7_max = UINT64_C(613493872);
    const double base_factor = 10.5;
    const double np7_factor = 10.5 * (7.0 / 8.0);

    int t = largest_pow2_le_8(nproc);
    if (out_ram_factor != NULL) {
        *out_ram_factor = base_factor;
    }

    if (nproc >= 7 && final_half_limbs > bn_np6_max && final_half_limbs <= bn_np7_max) {
        uint64_t approx_s = final_half_limbs * 16ULL;
        long double limit = 0.90L * (long double)mem_avail_bytes;
        long double v_np8 = (long double)base_factor * (long double)approx_s;
        long double v_np7 = (long double)np7_factor * (long double)approx_s;
        if (v_np8 > limit && v_np7 <= limit) {
            if (out_ram_factor != NULL) {
                *out_ram_factor = np7_factor;
            }
            return 7;
        }
    }
    return t;
}

int fib_read_mem_available(uint64_t *out_bytes) {
    if (out_bytes == NULL) {
        return -1;
    }
    const char *override = getenv("FIBGPU_TEST_MEM_AVAIL_BYTES");
    if (override != NULL && override[0] != '\0') {
        uint64_t parsed = 0;
        if (fib_parse_strict_uint64(override, strlen(override), &parsed) == 0) {
            *out_bytes = parsed;
            return 0;
        }
        return -1;
    }

    FILE *fp = fopen("/proc/meminfo", "r");
    if (fp != NULL) {
        char line[256];
        while (fgets(line, sizeof(line), fp) != NULL) {
            uint64_t kb = 0;
            if (sscanf(line, "MemAvailable: %" SCNu64 " kB", &kb) == 1) {
                fclose(fp);
                *out_bytes = (kb > UINT64_MAX / UINT64_C(1024)) ? UINT64_MAX : (kb * UINT64_C(1024));
                return 0;
            }
        }
        fclose(fp);
    }

    long pages = sysconf(_SC_AVPHYS_PAGES);
    long psize = sysconf(_SC_PAGESIZE);
    if (pages > 0 && psize > 0) {
        uint64_t upages = (uint64_t)pages;
        uint64_t upsize = (uint64_t)psize;
        *out_bytes = (upages > UINT64_MAX / upsize) ? UINT64_MAX : (upages * upsize);
        return 0;
    }
    return -1;
}

int fib_check_ram_guard(uint64_t n, int requested_threads, long nproc,
                        int *out_effective_threads, uint64_t *out_est_ram, uint64_t *out_avail_ram) {
    if (out_effective_threads != NULL) {
        *out_effective_threads = 1;
    }
    if (out_est_ram != NULL) {
        *out_est_ram = 0ULL;
    }
    if (out_avail_ram != NULL) {
        *out_avail_ram = 0ULL;
    }
    if (requested_threads < 0) {
        return -1;
    }

    uint64_t avail = 0;
    if (fib_read_mem_available(&avail) != 0) {
        return -1;
    }

    uint64_t est_bits = fib_estimate_bitlen(n);
    uint64_t est_limbs = (est_bits == 0ULL) ? 0ULL : ((est_bits - 1ULL) / 64ULL + 1ULL);
    uint64_t s_bytes = est_limbs * 8ULL;
    uint64_t final_half_limbs = est_limbs / 2ULL;

    double ram_factor = 10.5;
    int eff_threads;
    if (requested_threads == 0) {
        eff_threads = fib_select_auto_threads(nproc, final_half_limbs, avail, &ram_factor);
    } else {
        eff_threads = requested_threads;
        if (eff_threads == 7 && final_half_limbs > UINT64_C(144789875) && final_half_limbs <= UINT64_C(613493872)) {
            ram_factor = 10.5 * (7.0 / 8.0);
        }
    }
    if (eff_threads < 1) {
        eff_threads = 1;
    }

    long double v_ram_ld = (long double)ram_factor * (long double)s_bytes;
    uint64_t v_ram = (v_ram_ld >= (long double)UINT64_MAX) ? UINT64_MAX : (uint64_t)v_ram_ld;
    long double max_allowed = 0.90L * (long double)avail;

    if (out_effective_threads != NULL) {
        *out_effective_threads = eff_threads;
    }
    if (out_est_ram != NULL) {
        *out_est_ram = v_ram;
    }
    if (out_avail_ram != NULL) {
        *out_avail_ram = avail;
    }

    if (v_ram_ld > max_allowed) {
        return -1;
    }
    return 0;
}

void fib_compute_mod10e18(mp_srcptr limbs, mp_size_t num_limbs, char out[19]) {
    if (out == NULL) {
        return;
    }
    uint64_t acc = fib_reduce_mod_u64(limbs, num_limbs, FIB_MOD18);
    snprintf(out, 19, "%018" PRIu64, acc);
}

static void u128_to_decimal(fib_u128_t val, char *buf, size_t cap) {
    char rev[48];
    size_t n = 0;
    if (val == 0) {
        buf[0] = '0';
        buf[1] = '\0';
        return;
    }
    while (val > 0 && n < sizeof(rev)) {
        rev[n++] = (char)('0' + (int)(val % 10));
        val /= 10;
    }
    size_t out_len = 0;
    while (n > 0 && out_len + 1 < cap) {
        buf[out_len++] = rev[--n];
    }
    buf[out_len] = '\0';
}

int fib_try_top18_window(mp_srcptr limbs, mp_size_t num_limbs, uint64_t bitlen,
                         unsigned int window_bits, mpfr_prec_t prec, char out[19]) {
    if (limbs == NULL || num_limbs <= 0 || bitlen == 0ULL || out == NULL) {
        return 0;
    }
    if (window_bits < 64u || (window_bits % 64u) != 0u) {
        return 0;
    }
    if (prec < MPFR_PREC_MIN || prec > MPFR_PREC_MAX || prec < (mpfr_prec_t)window_bits + 64) {
        return 0;
    }
    uint64_t shift = (bitlen > window_bits) ? (bitlen - window_bits) : 0ULL;
    if (shift > (uint64_t)ULONG_MAX) {
        return 0;
    }
    mp_size_t skip_limbs = (mp_size_t)(shift / 64ULL);
    unsigned int rem_bits = (unsigned int)(shift % 64ULL);
    unsigned int nw = window_bits / 64u;

    mpfr_t top_lo, top_hi, ln2_lo, ln2_hi, ln10_lo, ln10_hi;
    mpfr_t ln_x_lo, ln_x_hi, log10_lo, log10_hi, e_lo_f, e_hi_f;
    mpfr_t p17_lo, p17_hi, arg_lo, arg_hi, m_lo, m_hi, ten;

    mpfr_inits2(prec, top_lo, top_hi, ln2_lo, ln2_hi, ln10_lo, ln10_hi,
                ln_x_lo, ln_x_hi, log10_lo, log10_hi, e_lo_f, e_hi_f,
                p17_lo, p17_hi, arg_lo, arg_hi, m_lo, m_hi, ten, (mpfr_ptr)0);

    mpfr_set_ui(top_lo, 0UL, MPFR_RNDD);
    for (int j = (int)nw - 1; j >= 0; j--) {
        mp_size_t idx = skip_limbs + j;
        uint64_t word = 0ULL;
        if (idx < num_limbs) {
            if (rem_bits == 0u) {
                word = (uint64_t)limbs[idx];
            } else {
                uint64_t lo_part = (uint64_t)limbs[idx] >> rem_bits;
                uint64_t hi_part = (idx + 1 < num_limbs) ? ((uint64_t)limbs[idx + 1] << (64u - rem_bits)) : 0ULL;
                word = lo_part | hi_part;
            }
        }
        mpfr_mul_2ui(top_lo, top_lo, 64UL, MPFR_RNDD);
        mpfr_add_ui(top_lo, top_lo, (unsigned long)word, MPFR_RNDD);
    }
    mpfr_add_ui(top_hi, top_lo, 1UL, MPFR_RNDU);

    mpfr_const_log2(ln2_lo, MPFR_RNDD);
    mpfr_const_log2(ln2_hi, MPFR_RNDU);
    mpfr_set_ui(ten, 10UL, MPFR_RNDN);
    mpfr_log(ln10_lo, ten, MPFR_RNDD);
    mpfr_log(ln10_hi, ten, MPFR_RNDU);

    mpfr_log(ln_x_lo, top_lo, MPFR_RNDD);
    mpfr_log(ln_x_hi, top_hi, MPFR_RNDU);
    if (shift > 0ULL) {
        mpfr_t s_lo, s_hi;
        mpfr_inits2(prec, s_lo, s_hi, (mpfr_ptr)0);
        mpfr_mul_ui(s_lo, ln2_lo, (unsigned long)shift, MPFR_RNDD);
        mpfr_mul_ui(s_hi, ln2_hi, (unsigned long)shift, MPFR_RNDU);
        mpfr_add(ln_x_lo, ln_x_lo, s_lo, MPFR_RNDD);
        mpfr_add(ln_x_hi, ln_x_hi, s_hi, MPFR_RNDU);
        mpfr_clears(s_lo, s_hi, (mpfr_ptr)0);
    }

    mpfr_div(log10_lo, ln_x_lo, ln10_hi, MPFR_RNDD);
    mpfr_div(log10_hi, ln_x_hi, ln10_lo, MPFR_RNDU);
    mpfr_floor(e_lo_f, log10_lo);
    mpfr_floor(e_hi_f, log10_hi);

    int ok = 0;
    if (mpfr_equal_p(e_lo_f, e_hi_f) && mpfr_fits_ulong_p(e_lo_f, MPFR_RNDN)) {
        uint64_t e = (uint64_t)mpfr_get_ui(e_lo_f, MPFR_RNDN);
        if (e >= 17ULL && (e - 17ULL) <= (uint64_t)ULONG_MAX) {
            uint64_t exp17 = e - 17ULL;
            mpfr_mul_ui(p17_lo, ln10_hi, (unsigned long)exp17, MPFR_RNDU);
            mpfr_mul_ui(p17_hi, ln10_lo, (unsigned long)exp17, MPFR_RNDD);
            mpfr_sub(arg_lo, ln_x_lo, p17_lo, MPFR_RNDD);
            mpfr_sub(arg_hi, ln_x_hi, p17_hi, MPFR_RNDU);
            mpfr_exp(m_lo, arg_lo, MPFR_RNDD);
            mpfr_exp(m_hi, arg_hi, MPFR_RNDU);

            mpfr_t cand_lo_f, cand_hi_f;
            mpfr_inits2(prec, cand_lo_f, cand_hi_f, (mpfr_ptr)0);
            mpfr_floor(cand_lo_f, m_lo);
            mpfr_ceil(cand_hi_f, m_hi);
            mpfr_sub_ui(cand_hi_f, cand_hi_f, 1UL, MPFR_RNDU);

            if (mpfr_equal_p(cand_lo_f, cand_hi_f) && mpfr_fits_ulong_p(cand_lo_f, MPFR_RNDN)) {
                uint64_t cand = (uint64_t)mpfr_get_ui(cand_lo_f, MPFR_RNDN);
                if (cand >= UINT64_C(100000000000000000) && cand < FIB_MOD18) {
                    snprintf(out, 19, "%018" PRIu64, cand);
                    ok = 1;
                }
            }
            mpfr_clears(cand_lo_f, cand_hi_f, (mpfr_ptr)0);
        }
    }

    mpfr_clears(top_lo, top_hi, ln2_lo, ln2_hi, ln10_lo, ln10_hi,
                ln_x_lo, ln_x_hi, log10_lo, log10_hi, e_lo_f, e_hi_f,
                p17_lo, p17_hi, arg_lo, arg_hi, m_lo, m_hi, ten, (mpfr_ptr)0);
    return ok;
}

static int compute_pow10_mpn(uint64_t exp10, mp_ptr *out_limbs, mp_size_t *out_len) {
    if (exp10 == 0ULL) {
        mp_ptr r = (mp_ptr)malloc(sizeof(mp_limb_t));
        if (r == NULL) {
            return -1;
        }
        r[0] = 1;
        *out_limbs = r;
        *out_len = 1;
        return 0;
    }

    mp_ptr res = (mp_ptr)malloc(sizeof(mp_limb_t));
    mp_ptr base = (mp_ptr)malloc(sizeof(mp_limb_t));
    if (res == NULL || base == NULL) {
        free(res);
        free(base);
        return -1;
    }
    res[0] = 1;
    mp_size_t res_len = 1;
    base[0] = 10;
    mp_size_t base_len = 1;

    uint64_t e = exp10;
    while (e > 0ULL) {
        if (e & 1ULL) {
            mp_size_t prod_len = res_len + base_len;
            mp_ptr prod = (mp_ptr)malloc((size_t)prod_len * sizeof(mp_limb_t));
            if (prod == NULL) {
                free(res);
                free(base);
                return -1;
            }
            if (res_len >= base_len) {
                flint_mpn_mul(prod, res, res_len, base, base_len);
            } else {
                flint_mpn_mul(prod, base, base_len, res, res_len);
            }
            MPN_NORM(prod, prod_len);
            free(res);
            res = prod;
            res_len = prod_len;
        }
        e >>= 1;
        if (e > 0ULL) {
            mp_size_t sq_len = 2 * base_len;
            mp_ptr sq = (mp_ptr)malloc((size_t)sq_len * sizeof(mp_limb_t));
            if (sq == NULL) {
                free(res);
                free(base);
                return -1;
            }
            flint_mpn_sqr(sq, base, base_len);
            MPN_NORM(sq, sq_len);
            free(base);
            base = sq;
            base_len = sq_len;
        }
    }
    free(base);
    *out_limbs = res;
    *out_len = res_len;
    return 0;
}

static int top18_exact_division_fallback(mp_srcptr limbs, mp_size_t num_limbs, uint64_t bitlen, char out[19]) {
    if (limbs == NULL || num_limbs <= 0 || bitlen == 0ULL || out == NULL || (bitlen - 1ULL) > (uint64_t)ULONG_MAX) {
        return -1;
    }
    fprintf(stderr, "fib_flint: top18_digits exact division fallback (bitlen=%" PRIu64 ")\n", bitlen);

    /* Estimate e = floor(log10(2) * (bitlen - 1)) as safe lower bound; adjust via exact comparison. */
    uint64_t e_est = 0ULL;
    mpfr_t ln2, ln10, t;
    mpfr_inits2(512, ln2, ln10, t, (mpfr_ptr)0);
    mpfr_const_log2(ln2, MPFR_RNDD);
    mpfr_set_ui(t, 10UL, MPFR_RNDN);
    mpfr_log(ln10, t, MPFR_RNDU);
    mpfr_div(t, ln2, ln10, MPFR_RNDD);
    mpfr_mul_ui(t, t, (unsigned long)(bitlen - 1ULL), MPFR_RNDD);
    mpfr_floor(t, t);
    int fits = mpfr_fits_ulong_p(t, MPFR_RNDN);
    if (fits) {
        e_est = (uint64_t)mpfr_get_ui(t, MPFR_RNDN);
    }
    mpfr_clears(ln2, ln10, t, (mpfr_ptr)0);
    if (!fits) {
        return -1;
    }

    uint64_t exp17 = (e_est >= 17ULL) ? (e_est - 17ULL) : 0ULL;
    mp_ptr div10 = NULL;
    mp_size_t div_len = 0;
    if (compute_pow10_mpn(exp17, &div10, &div_len) != 0) {
        return -1;
    }

    if (div_len <= 0 || num_limbs < div_len || (num_limbs == div_len && mpn_cmp(limbs, div10, div_len) < 0)) {
        free(div10);
        return -1;
    }

    mp_size_t q_alloc = num_limbs - div_len + 1;
    mp_ptr qp = (mp_ptr)malloc((size_t)q_alloc * sizeof(mp_limb_t));
    mp_ptr rp = (mp_ptr)malloc((size_t)div_len * sizeof(mp_limb_t));
    if (qp == NULL || rp == NULL) {
        free(div10);
        free(qp);
        free(rp);
        return -1;
    }

    mpn_tdiv_qr(qp, rp, 0, limbs, num_limbs, div10, div_len);
    mp_size_t qn = q_alloc;
    MPN_NORM(qp, qn);

    char dec_buf[64];
    if (qn == 0) {
        strcpy(dec_buf, "0");
    } else if (qn == 1) {
        u128_to_decimal((fib_u128_t)qp[0], dec_buf, sizeof(dec_buf));
    } else if (qn == 2) {
        fib_u128_t v = ((fib_u128_t)qp[1] << 64) | (fib_u128_t)qp[0];
        u128_to_decimal(v, dec_buf, sizeof(dec_buf));
    } else {
        free(div10);
        free(qp);
        free(rp);
        return -1;
    }

    free(div10);
    free(qp);
    free(rp);

    if (strlen(dec_buf) < 18) {
        return -1;
    }
    memcpy(out, dec_buf, 18);
    out[18] = '\0';
    return 0;
}

int fib_compute_top18(mp_srcptr limbs, mp_size_t num_limbs, uint64_t bitlen, char out[19], int force_exact_fallback) {
    if (out == NULL) {
        return -1;
    }
    if (bitlen == 0ULL || num_limbs == 0) {
        out[0] = '0';
        out[1] = '\0';
        return 0;
    }
    if (limbs == NULL || num_limbs < 0) {
        return -1;
    }
    if (bitlen <= 128ULL) {
        fib_u128_t val = (num_limbs >= 2)
                             ? (((fib_u128_t)limbs[1] << 64) | (fib_u128_t)limbs[0])
                             : (fib_u128_t)limbs[0];
        char tmp[48];
        u128_to_decimal(val, tmp, sizeof(tmp));
        size_t len = strlen(tmp);
        if (len > 18u) {
            len = 18u;
        }
        memcpy(out, tmp, len);
        out[len] = '\0';
        return 0;
    }

    if (!force_exact_fallback) {
        if (fib_try_top18_window(limbs, num_limbs, bitlen, 128u, 320, out)) {
            return 0;
        }
        if (fib_try_top18_window(limbs, num_limbs, bitlen, 256u, 576, out)) {
            return 0;
        }
        if (fib_try_top18_window(limbs, num_limbs, bitlen, 512u, 768, out)) {
            return 0;
        }
    }
    return top18_exact_division_fallback(limbs, num_limbs, bitlen, out);
}

typedef struct {
    mp_srcptr fn;
    mp_size_t fn_len;
    mp_srcptr fnm1;
    mp_size_t fnm1_len;
    const uint64_t *primes;
    uint64_t *fn_mod_p;
    uint64_t *fnm1_mod_p;
    int worker_id;
    int nworkers;
} proof_worker_arg_t;

static void run_proof_worker_slice(const proof_worker_arg_t *arg) {
    for (int task = arg->worker_id; task < 16; task += arg->nworkers) {
        if (task < 8) {
            arg->fn_mod_p[task] = fib_reduce_mod_u64(arg->fn, arg->fn_len, arg->primes[task]);
        } else {
            int p_idx = task - 8;
            arg->fnm1_mod_p[p_idx] = fib_reduce_mod_u64(arg->fnm1, arg->fnm1_len, arg->primes[p_idx]);
        }
    }
}

static void *proof_worker_entry(void *varg) {
    run_proof_worker_slice((const proof_worker_arg_t *)varg);
    return NULL;
}

void fib_reduce_proof_residues(mp_srcptr fn, mp_size_t fn_len,
                               mp_srcptr fnm1, mp_size_t fnm1_len,
                               const uint64_t primes[8], int eff_threads,
                               uint64_t fn_mod_p[8], uint64_t fnm1_mod_p[8]) {
    if (primes == NULL || fn_mod_p == NULL || fnm1_mod_p == NULL) {
        return;
    }
    if (eff_threads <= 1 || (fn_len < 4096 && fnm1_len < 4096)) {
        for (int i = 0; i < 8; i++) {
            fn_mod_p[i] = fib_reduce_mod_u64(fn, fn_len, primes[i]);
            fnm1_mod_p[i] = fib_reduce_mod_u64(fnm1, fnm1_len, primes[i]);
        }
        return;
    }

    int nworkers = (eff_threads > 16) ? 16 : eff_threads;
    pthread_t threads[16];
    proof_worker_arg_t args[16];
    int created[16];
    memset(created, 0, sizeof(created));

    for (int w = 0; w < nworkers; w++) {
        args[w].fn = fn;
        args[w].fn_len = fn_len;
        args[w].fnm1 = fnm1;
        args[w].fnm1_len = fnm1_len;
        args[w].primes = primes;
        args[w].fn_mod_p = fn_mod_p;
        args[w].fnm1_mod_p = fnm1_mod_p;
        args[w].worker_id = w;
        args[w].nworkers = nworkers;
    }

    for (int w = 1; w < nworkers; w++) {
        if (pthread_create(&threads[w], NULL, proof_worker_entry, &args[w]) == 0) {
            created[w] = 1;
        }
    }

    run_proof_worker_slice(&args[0]);
    for (int w = 1; w < nworkers; w++) {
        if (!created[w]) {
            run_proof_worker_slice(&args[w]);
        }
    }
    for (int w = 1; w < nworkers; w++) {
        if (created[w]) {
            (void)pthread_join(threads[w], NULL);
        }
    }
}

typedef struct {
    mp_srcptr fn;
    mp_size_t fn_len;
    uint64_t bitlen;
    char *top18;
    char *mod18;
    int top18_rc;
} commit_aux_job_t;

static void *commit_aux_worker(void *varg) {
    commit_aux_job_t *job = (commit_aux_job_t *)varg;
    fib_compute_mod10e18(job->fn, job->fn_len, job->mod18);
    job->top18_rc = fib_compute_top18(job->fn, job->fn_len, job->bitlen, job->top18, 0);
    mpfr_free_cache();
    flint_cleanup();
    return NULL;
}

int fib_compute_commit_fields(uint64_t n, const fib_pair_t *pair, int eff_threads,
                              char sha_hex[65], char top18[19], char mod18[19]) {
    if (pair == NULL || sha_hex == NULL || top18 == NULL || mod18 == NULL) {
        return -1;
    }

    if (pair->fn_len >= 65536 && eff_threads >= 2) {
        commit_aux_job_t job = { pair->fn, pair->fn_len, pair->bitlen, top18, mod18, -1 };
        pthread_t th;
        if (pthread_create(&th, NULL, commit_aux_worker, &job) == 0) {
            int sha_rc = fib_fibc_compute_sha256(n, pair->bitlen, pair->fn, pair->fn_len, sha_hex);
            (void)pthread_join(th, NULL);
            if (sha_rc != 0 || job.top18_rc != 0) {
                return -1;
            }
            return 0;
        }
    }

    if (fib_fibc_compute_sha256(n, pair->bitlen, pair->fn, pair->fn_len, sha_hex) != 0) {
        return -1;
    }
    if (fib_compute_top18(pair->fn, pair->fn_len, pair->bitlen, top18, 0) != 0) {
        return -1;
    }
    fib_compute_mod10e18(pair->fn, pair->fn_len, mod18);
    return 0;
}

int fib_export_decimal_file(const char *path, mp_srcptr limbs, mp_size_t num_limbs) {
    if (path == NULL || path[0] == '\0' || num_limbs < 0 || (num_limbs > 0 && limbs == NULL)) {
        return -1;
    }
    FILE *fp = fopen(path, "wb");
    if (fp == NULL) {
        return -1;
    }

    const size_t io_buf_sz = 262144u;
    char *io_buf = (char *)malloc(io_buf_sz);
    if (io_buf != NULL) {
        (void)setvbuf(fp, io_buf, _IOFBF, io_buf_sz);
    }

    int rc = 0;
    if (num_limbs == 0) {
        if (fwrite("0\n", 1, 2, fp) != 2) {
            rc = -1;
        }
    } else {
        radix_t rad;
        radix_init(rad, 10UL, 19u);
        slong alloc = radix_set_mpn_need_alloc(num_limbs, rad);
        if (alloc <= 0) {
            rc = -1;
        } else {
            mp_ptr rlimbs = (mp_ptr)flint_malloc((size_t)alloc * sizeof(mp_limb_t));
            if (rlimbs == NULL) {
                rc = -1;
            } else {
                slong rlen = radix_set_mpn(rlimbs, limbs, num_limbs, rad);
                char *dec_str = radix_get_str_decimal(NULL, rlimbs, rlen, 0, rad);
                if (dec_str == NULL) {
                    rc = -1;
                } else {
                    size_t len = strlen(dec_str);
                    if (fwrite(dec_str, 1, len, fp) != len || fputc('\n', fp) == EOF) {
                        rc = -1;
                    }
                    flint_free(dec_str);
                }
                flint_free(rlimbs);
            }
        }
        radix_clear(rad);
    }

    if (ferror(fp)) {
        rc = -1;
    }
    if (fflush(fp) != 0) {
        rc = -1;
    }
    if (fclose(fp) != 0) {
        rc = -1;
    }
    free(io_buf);
    if (rc != 0) {
        unlink(path);
    }
    return rc;
}

#ifndef FIB_FLINT_NO_MAIN

static double elapsed_ms(struct timespec t0, struct timespec t1) {
    double sec = (double)(t1.tv_sec - t0.tv_sec) * 1000.0;
    double nsec = (double)(t1.tv_nsec - t0.tv_nsec) / 1000000.0;
    double d = sec + nsec;
    return (d < 0.0) ? 0.0 : d;
}

static int parse_flag_value(const char *arg, const char *flag, int argc, char **argv, int *idx, const char **out_val) {
    size_t flen = strlen(flag);
    if (strcmp(arg, flag) == 0) {
        if (*idx + 1 >= argc) {
            return -1;
        }
        *idx += 1;
        *out_val = argv[*idx];
        return 1;
    }
    if (strncmp(arg, flag, flen) == 0 && arg[flen] == '=') {
        *out_val = arg + flen + 1;
        return 1;
    }
    return 0;
}

int main(int argc, char **argv) {
    int has_n = 0;
    uint64_t n = 0ULL;
    int has_threads = 0;
    int threads = 0;
    const char *export_bin = NULL;
    int use_zstd = 0;
    const char *export_dec = NULL;
    int decompress_zstd = 0;

    for (int i = 1; i < argc; i++) {
        const char *arg = argv[i];
        const char *val = NULL;
        int matched;

        if (strcmp(arg, "--decompress-zstd") == 0) {
            decompress_zstd = 1;
            continue;
        }
        if (strcmp(arg, "--zstd") == 0) {
            use_zstd = 1;
            continue;
        }

        matched = parse_flag_value(arg, "--n", argc, argv, &i, &val);
        if (matched < 0) {
            fprintf(stderr, "fib_flint: --n requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (fib_parse_strict_uint64(val, strlen(val), &n) != 0) {
                fprintf(stderr, "fib_flint: invalid --n '%s'\n", val);
                return 2;
            }
            has_n = 1;
            continue;
        }

        matched = parse_flag_value(arg, "--threads", argc, argv, &i, &val);
        if (matched < 0) {
            fprintf(stderr, "fib_flint: --threads requires a value\n");
            return 2;
        }
        if (matched > 0) {
            uint64_t tval = 0ULL;
            if (fib_parse_strict_uint64(val, strlen(val), &tval) != 0 || tval > 4096ULL) {
                fprintf(stderr, "fib_flint: invalid --threads %s\n", val);
                return 2;
            }
            threads = (int)tval;
            has_threads = 1;
            continue;
        }

        matched = parse_flag_value(arg, "--export-bin", argc, argv, &i, &val);
        if (matched < 0) {
            fprintf(stderr, "fib_flint: --export-bin requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (val[0] == '\0') {
                fprintf(stderr, "fib_flint: --export-bin must not be empty\n");
                return 2;
            }
            export_bin = val;
            continue;
        }

        matched = parse_flag_value(arg, "--export-dec", argc, argv, &i, &val);
        if (matched < 0) {
            fprintf(stderr, "fib_flint: --export-dec requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (val[0] == '\0') {
                fprintf(stderr, "fib_flint: --export-dec must not be empty\n");
                return 2;
            }
            export_dec = val;
            continue;
        }

        fprintf(stderr, "fib_flint: unknown or unexpected argument %s\n", arg);
        return 2;
    }

    if (decompress_zstd) {
        if (has_n || has_threads || export_bin != NULL || use_zstd || export_dec != NULL) {
            fprintf(stderr, "fib_flint: --decompress-zstd is mutually exclusive with compute flags\n");
            return 2;
        }
        return fib_zstd_decompress_stream(stdin, stdout);
    }

    if (!has_n) {
        fprintf(stderr, "fib_flint: missing required --n <N>\n");
        return 2;
    }
    if (use_zstd && export_bin == NULL) {
        fprintf(stderr, "fib_flint: --zstd requires --export-bin\n");
        return 2;
    }
    if (export_bin != NULL && export_dec != NULL && strcmp(export_bin, export_dec) == 0) {
        fprintf(stderr, "fib_flint: --export-bin and --export-dec must differ\n");
        return 2;
    }

    long nproc = sysconf(_SC_NPROCESSORS_ONLN);
    if (nproc < 1) {
        nproc = 1;
    }
    int eff_threads = 1;
    uint64_t est_ram = 0ULL;
    uint64_t avail_ram = 0ULL;
    if (fib_check_ram_guard(n, threads, nproc, &eff_threads, &est_ram, &avail_ram) != 0) {
        if (avail_ram == 0ULL && est_ram == 0ULL) {
            fprintf(stderr, "fib_flint: failed to read available RAM or invalid thread configuration\n");
        } else {
            fprintf(stderr,
                    "fib_flint: RAM pre-allocation guard exceeded for n=%" PRIu64
                    " (est_ram=%" PRIu64 " bytes, avail=%" PRIu64 " bytes)\n",
                    n, est_ram, avail_ram);
        }
        return 4;
    }

    uint64_t est_bits = fib_estimate_bitlen(n);
    uint64_t est_limbs = (est_bits == 0ULL) ? 0ULL : ((est_bits - 1ULL) / 64ULL + 1ULL);
    if (eff_threads > 1 && est_limbs >= UINT64_C(2048)) {
        flint_set_num_threads(eff_threads);
    }

    struct timespec t_start, t_compute_end, t_verify_start, t_verify_end;
    clock_gettime(CLOCK_MONOTONIC, &t_start);

    fib_pair_t pair;
    if (fib_compute_pair(n, &pair) != 0) {
        fprintf(stderr, "fib_flint: allocation failure computing F(%" PRIu64 ")\n", n);
        mpfr_free_cache();
        flint_cleanup_master();
        return 4;
    }
    clock_gettime(CLOCK_MONOTONIC, &t_compute_end);
    double compute_ms = elapsed_ms(t_start, t_compute_end);

    char sha_hex[65];
    char top18[19];
    char mod18[19];
    if (fib_compute_commit_fields(n, &pair, eff_threads, sha_hex, top18, mod18) != 0) {
        fprintf(stderr, "fib_flint: failed to compute COMMIT fields\n");
        fib_pair_free(&pair);
        mpfr_free_cache();
        flint_cleanup_master();
        return 4;
    }

    if (fib_emit_commit(stdout, n, pair.bitlen, (uint64_t)pair.fn_len, sha_hex, top18, mod18, compute_ms) != 0) {
        fprintf(stderr, "fib_flint: failed to write COMMIT\n");
        fib_pair_free(&pair);
        mpfr_free_cache();
        flint_cleanup_master();
        return 4;
    }

    char challenge_line[FIB_PROTOCOL_MAX_LINE + 1];
    size_t challenge_len = 0;
    if (fib_read_bounded_line(stdin, challenge_line, sizeof(challenge_line), &challenge_len) != 0) {
        fprintf(stderr, "fib_flint: missing or oversized CHALLENGE line\n");
        fib_pair_free(&pair);
        mpfr_free_cache();
        flint_cleanup_master();
        return 2;
    }

    uint64_t primes[8];
    if (fib_parse_challenge_line(challenge_line, challenge_len, primes) != 0) {
        fprintf(stderr, "fib_flint: invalid or composite CHALLENGE primes\n");
        fib_pair_free(&pair);
        mpfr_free_cache();
        flint_cleanup_master();
        return 2;
    }

    clock_gettime(CLOCK_MONOTONIC, &t_verify_start);
    uint64_t fn_mod_p[8];
    uint64_t fnm1_mod_p[8];
    fib_reduce_proof_residues(pair.fn, pair.fn_len, pair.fnm1, pair.fnm1_len,
                              primes, eff_threads, fn_mod_p, fnm1_mod_p);
    int cassini_ok = fib_check_cassini_residues(n, primes, fn_mod_p, fnm1_mod_p);
    clock_gettime(CLOCK_MONOTONIC, &t_verify_end);
    double verify_ms = elapsed_ms(t_verify_start, t_verify_end);

    if (fib_emit_proof(stdout, fn_mod_p, fnm1_mod_p, cassini_ok, pair.doubling_ok, verify_ms) != 0) {
        fprintf(stderr, "fib_flint: failed to write PROOF\n");
        fib_pair_free(&pair);
        mpfr_free_cache();
        flint_cleanup_master();
        return 4;
    }

    if (!cassini_ok || !pair.doubling_ok) {
        fprintf(stderr, "fib_flint: self-check failed (cassini_ok=%d doubling_ok=%d)\n",
                cassini_ok, pair.doubling_ok);
        fib_pair_free(&pair);
        mpfr_free_cache();
        flint_cleanup_master();
        return 3;
    }

    /* Release F(n - 1) immediately after PROOF before exports to lower peak RSS by ~S. */
    free(pair.fnm1);
    pair.fnm1 = NULL;
    pair.fnm1_len = 0;

    /* Post-PROOF export strictly after PROOF + fflush(stdout). */
    if (export_bin != NULL) {
        if (fib_fibc_write_file_ex(export_bin, n, pair.bitlen, pair.fn, pair.fn_len, use_zstd, eff_threads) != 0) {
            fprintf(stderr, "fib_flint: failed to write FIBC export %s\n", export_bin);
            fib_pair_free(&pair);
            mpfr_free_cache();
            flint_cleanup_master();
            return 4;
        }
    }
    if (export_dec != NULL) {
        if (fib_export_decimal_file(export_dec, pair.fn, pair.fn_len) != 0) {
            fprintf(stderr, "fib_flint: failed to write decimal export %s\n", export_dec);
            fib_pair_free(&pair);
            mpfr_free_cache();
            flint_cleanup_master();
            return 4;
        }
    }

    fib_pair_free(&pair);
    mpfr_free_cache();
    flint_cleanup_master();
    return 0;
}

#endif
