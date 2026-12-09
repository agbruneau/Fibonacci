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

static double elapsed_ms(struct timespec t0, struct timespec t1) {
    double sec = (double)(t1.tv_sec - t0.tv_sec) * 1000.0;
    double nsec = (double)(t1.tv_nsec - t0.tv_nsec) / 1000000.0;
    double d = sec + nsec;
    return (d < 0.0) ? 0.0 : d;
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

int fib_compute_commit_fields(uint64_t n, const fib_pair_t *pair, int precision, int eff_threads,
                              char sha_hex[65], char sci_out[FIB_SCI_BUF_CAP]) {
    (void)eff_threads;
    if (pair == NULL || sha_hex == NULL || sci_out == NULL) {
        return -1;
    }
    if (fib_fibc_compute_sha256(n, pair->bitlen, pair->fn, pair->fn_len, sha_hex) != 0) {
        return -1;
    }
    if (fib_format_sci(pair->fn, pair->fn_len, pair->bitlen, precision, sci_out, FIB_SCI_BUF_CAP) != 0) {
        return -1;
    }
    return 0;
}

static int write_fibc_frame_stream(FILE *out, uint64_t n, uint64_t bitlen, mp_srcptr limbs, mp_size_t num_limbs) {
    uint8_t hdr[24];
    fib_fibc_encode_header(hdr, n, bitlen);
    if (fwrite(hdr, 1, sizeof(hdr), out) != sizeof(hdr)) {
        return -1;
    }
    if (num_limbs > 0) {
        if (fwrite(limbs, sizeof(mp_limb_t), (size_t)num_limbs, out) != (size_t)num_limbs) {
            return -1;
        }
    }
    return 0;
}

int fib_list_range(uint64_t start_n, uint64_t end_n, fib_list_format_t fmt, int precision,
                   FILE *bin_out, FILE *sci_out, fib_list_summary_t *out_summary) {
    if (start_n > end_n || precision < FIB_SCI_MIN_PRECISION || precision > FIB_SCI_MAX_PRECISION) {
        return -1;
    }
    if (fmt == FIB_LIST_FMT_BIN && bin_out == NULL) {
        return -1;
    }
    if (fmt == FIB_LIST_FMT_SCI && sci_out == NULL) {
        return -1;
    }

    struct timespec t0, t1;
    clock_gettime(CLOCK_MONOTONIC, &t0);

    uint64_t est_bits = fib_estimate_bitlen(end_n);
    uint64_t est_limbs = (est_bits == 0ULL) ? 1ULL : ((est_bits - 1ULL) / 64ULL + 1ULL);
    if (est_limbs > (UINT64_MAX / sizeof(mp_limb_t)) - 16ULL ||
        est_limbs > (uint64_t)PTRDIFF_MAX - 16ULL) {
        return -1;
    }
    mp_size_t cap = (mp_size_t)est_limbs + 4;
    mp_ptr buf_a = (mp_ptr)malloc((size_t)cap * sizeof(mp_limb_t));
    mp_ptr buf_b = (mp_ptr)malloc((size_t)cap * sizeof(mp_limb_t));
    if (buf_a == NULL || buf_b == NULL) {
        free(buf_a);
        free(buf_b);
        return -1;
    }

    mp_size_t an = 0;
    mp_size_t bn = 0;
    if (start_n == 0ULL) {
        an = 0;
        buf_b[0] = 1;
        bn = 1;
    } else {
        fib_pair_t seed;
        if (fib_compute_pair(start_n, &seed) != 0) {
            free(buf_a);
            free(buf_b);
            return -1;
        }
        if (seed.fn_len > cap || seed.fnm1_len > cap) {
            fib_pair_free(&seed);
            free(buf_a);
            free(buf_b);
            return -1;
        }
        if (seed.fn_len > 0) {
            memcpy(buf_a, seed.fn, (size_t)seed.fn_len * sizeof(mp_limb_t));
            an = seed.fn_len;
        }
        /* buf_b = F(start_n + 1) = F(start_n) + F(start_n - 1). */
        if (seed.fn_len == 0) {
            if (seed.fnm1_len > 0) {
                memcpy(buf_b, seed.fnm1, (size_t)seed.fnm1_len * sizeof(mp_limb_t));
                bn = seed.fnm1_len;
            }
        } else if (seed.fnm1_len == 0) {
            memcpy(buf_b, seed.fn, (size_t)seed.fn_len * sizeof(mp_limb_t));
            bn = seed.fn_len;
        } else if (seed.fn_len >= seed.fnm1_len) {
            mp_limb_t cy = mpn_add(buf_b, seed.fn, seed.fn_len, seed.fnm1, seed.fnm1_len);
            bn = seed.fn_len;
            if (cy != 0) {
                buf_b[bn++] = cy;
            }
        } else {
            mp_limb_t cy = mpn_add(buf_b, seed.fnm1, seed.fnm1_len, seed.fn, seed.fn_len);
            bn = seed.fnm1_len;
            if (cy != 0) {
                buf_b[bn++] = cy;
            }
        }
        fib_pair_free(&seed);
    }

    uint64_t count = 0ULL;
    uint64_t total_bits = 0ULL;
    uint64_t last_bitlen = 0ULL;
    char sci_line[FIB_SCI_BUF_CAP + 2];

    for (uint64_t k = start_n;; k++) {
        uint64_t bitlen = (an > 0) ? ((uint64_t)(an - 1) * 64ULL + u64_bitlen(buf_a[an - 1])) : 0ULL;
        count++;
        total_bits += bitlen;
        last_bitlen = bitlen;

        if (fmt == FIB_LIST_FMT_BIN) {
            if (write_fibc_frame_stream(bin_out, k, bitlen, buf_a, an) != 0) {
                free(buf_a);
                free(buf_b);
                return -1;
            }
        } else if (fmt == FIB_LIST_FMT_SCI) {
            if (fib_format_sci(buf_a, an, bitlen, precision, sci_line, FIB_SCI_BUF_CAP) != 0) {
                free(buf_a);
                free(buf_b);
                return -1;
            }
            size_t slen = strlen(sci_line);
            sci_line[slen++] = '\n';
            if (fwrite(sci_line, 1, slen, sci_out) != slen) {
                free(buf_a);
                free(buf_b);
                return -1;
            }
        }

        if (k == end_n) {
            break;
        }

        /* Advance in-place: (a, b) -> (b, a + b), with bn >= an for all k >= 0. */
        if (an == 0) {
            memcpy(buf_a, buf_b, (size_t)bn * sizeof(mp_limb_t));
            an = bn;
        } else {
            mp_limb_t cy = mpn_add(buf_a, buf_b, bn, buf_a, an);
            an = bn;
            if (cy != 0) {
                buf_a[an++] = cy;
            }
        }
        mp_ptr tmp_p = buf_a;
        buf_a = buf_b;
        buf_b = tmp_p;
        mp_size_t tmp_n = an;
        an = bn;
        bn = tmp_n;
    }

    clock_gettime(CLOCK_MONOTONIC, &t1);

    if (out_summary != NULL) {
        memset(out_summary, 0, sizeof(*out_summary));
        out_summary->count = count;
        out_summary->total_bits = total_bits;
        out_summary->last_n = end_n;
        out_summary->last_bitlen = last_bitlen;
        out_summary->compute_ms = elapsed_ms(t0, t1);
        if (fib_format_sci(buf_a, an, last_bitlen, precision, out_summary->last_sci, FIB_SCI_BUF_CAP) != 0) {
            free(buf_a);
            free(buf_b);
            return -1;
        }
    }

    free(buf_a);
    free(buf_b);
    return 0;
}

int fib_list_stdin(FILE *in, fib_list_format_t fmt, int precision,
                   FILE *bin_out, FILE *sci_out, fib_list_summary_t *out_summary) {
    if (in == NULL || precision < FIB_SCI_MIN_PRECISION || precision > FIB_SCI_MAX_PRECISION) {
        return -1;
    }
    if (fmt == FIB_LIST_FMT_BIN && bin_out == NULL) {
        return -1;
    }
    if (fmt == FIB_LIST_FMT_SCI && sci_out == NULL) {
        return -1;
    }

    struct timespec t0, t1;
    clock_gettime(CLOCK_MONOTONIC, &t0);

    uint64_t count = 0ULL;
    uint64_t total_bits = 0ULL;
    uint64_t last_n = 0ULL;
    uint64_t last_bitlen = 0ULL;
    char last_sci[FIB_SCI_BUF_CAP];
    strcpy(last_sci, "0");

    char line[128];
    char sci_line[FIB_SCI_BUF_CAP + 2];

    while (fgets(line, sizeof(line), in) != NULL) {
        size_t len = strlen(line);
        while (len > 0 && (line[len - 1] == '\n' || line[len - 1] == '\r' || line[len - 1] == ' ' || line[len - 1] == '\t')) {
            line[--len] = '\0';
        }
        if (len == 0) {
            continue;
        }
        uint64_t n = 0ULL;
        if (fib_parse_strict_uint64(line, len, &n) != 0) {
            return -1;
        }

        fib_pair_t pair;
        if (fib_compute_pair(n, &pair) != 0) {
            return -1;
        }

        count++;
        total_bits += pair.bitlen;
        last_n = n;
        last_bitlen = pair.bitlen;

        if (fmt == FIB_LIST_FMT_BIN) {
            if (write_fibc_frame_stream(bin_out, n, pair.bitlen, pair.fn, pair.fn_len) != 0) {
                fib_pair_free(&pair);
                return -1;
            }
        } else if (fmt == FIB_LIST_FMT_SCI) {
            if (fib_format_sci(pair.fn, pair.fn_len, pair.bitlen, precision, sci_line, FIB_SCI_BUF_CAP) != 0) {
                fib_pair_free(&pair);
                return -1;
            }
            size_t slen = strlen(sci_line);
            memcpy(last_sci, sci_line, slen + 1);
            sci_line[slen++] = '\n';
            if (fwrite(sci_line, 1, slen, sci_out) != slen) {
                fib_pair_free(&pair);
                return -1;
            }
        }

        if (out_summary != NULL && fmt != FIB_LIST_FMT_SCI) {
            if (fib_format_sci(pair.fn, pair.fn_len, pair.bitlen, precision, last_sci, FIB_SCI_BUF_CAP) != 0) {
                fib_pair_free(&pair);
                return -1;
            }
        }
        fib_pair_free(&pair);
    }

    if (ferror(in) || count == 0ULL) {
        return -1;
    }

    clock_gettime(CLOCK_MONOTONIC, &t1);
    if (out_summary != NULL) {
        memset(out_summary, 0, sizeof(*out_summary));
        out_summary->count = count;
        out_summary->total_bits = total_bits;
        out_summary->last_n = last_n;
        out_summary->last_bitlen = last_bitlen;
        memcpy(out_summary->last_sci, last_sci, sizeof(out_summary->last_sci));
        out_summary->compute_ms = elapsed_ms(t0, t1);
    }
    return 0;
}

#ifndef FIB_FLINT_NO_MAIN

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

static int parse_range_spec(const char *raw, uint64_t *out_start, uint64_t *out_end) {
    const char *dots = strstr(raw, "..");
    if (dots == NULL || strstr(dots + 2, "..") != NULL) {
        return -1;
    }
    size_t s_len = (size_t)(dots - raw);
    const char *e_str = dots + 2;
    size_t e_len = strlen(e_str);
    uint64_t s = 0ULL, e = 0ULL;
    if (fib_parse_strict_uint64(raw, s_len, &s) != 0 ||
        fib_parse_strict_uint64(e_str, e_len, &e) != 0 ||
        s > e) {
        return -1;
    }
    *out_start = s;
    *out_end = e;
    return 0;
}

static int run_list_mode(int is_range, uint64_t start_n, uint64_t end_n,
                         fib_list_format_t fmt, int precision,
                         const char *export_bin, int threads, long nproc) {
    if (threads > 1) {
        flint_set_num_threads(threads);
    } else if (threads == 0 && nproc > 1 && is_range && end_n >= 1000000ULL) {
        flint_set_num_threads(nproc > 8 ? 8 : (int)nproc);
    }

    const size_t io_buf_sz = 262144u;
    char *io_buf = (char *)malloc(io_buf_sz);
    FILE *bin_fp = NULL;
    FILE *sci_fp = NULL;
    int emit_summary = (fmt == FIB_LIST_FMT_NONE || export_bin != NULL);

    if (fmt == FIB_LIST_FMT_BIN) {
        if (export_bin != NULL) {
            bin_fp = fopen(export_bin, "wb");
            if (bin_fp == NULL) {
                free(io_buf);
                fprintf(stderr, "fib_flint: failed to open %s\n", export_bin);
                flint_cleanup_master();
                return 4;
            }
            if (io_buf != NULL) {
                (void)setvbuf(bin_fp, io_buf, _IOFBF, io_buf_sz);
            }
        } else {
            bin_fp = stdout;
            if (io_buf != NULL) {
                (void)setvbuf(stdout, io_buf, _IOFBF, io_buf_sz);
            }
        }
    } else if (fmt == FIB_LIST_FMT_SCI) {
        sci_fp = stdout;
        if (io_buf != NULL) {
            (void)setvbuf(stdout, io_buf, _IOFBF, io_buf_sz);
        }
    }

    fib_list_summary_t summary;
    int rc;
    if (is_range) {
        rc = fib_list_range(start_n, end_n, fmt, precision, bin_fp, sci_fp, emit_summary ? &summary : NULL);
    } else {
        rc = fib_list_stdin(stdin, fmt, precision, bin_fp, sci_fp, emit_summary ? &summary : NULL);
    }

    if (export_bin != NULL && bin_fp != NULL) {
        if (fflush(bin_fp) != 0 || fclose(bin_fp) != 0) {
            rc = -1;
        }
        if (rc != 0) {
            unlink(export_bin);
        }
    } else {
        if (fflush(stdout) != 0) {
            rc = -1;
        }
        if (fmt == FIB_LIST_FMT_BIN || fmt == FIB_LIST_FMT_SCI) {
            (void)setvbuf(stdout, NULL, _IOLBF, 0);
        }
    }

    if (rc != 0) {
        free(io_buf);
        fprintf(stderr, "fib_flint: list computation failed\n");
        flint_cleanup_master();
        return 4;
    }

    if (emit_summary) {
        if (fib_emit_list_result(stdout, &summary) != 0) {
            free(io_buf);
            fprintf(stderr, "fib_flint: failed to emit LIST_RESULT\n");
            flint_cleanup_master();
            return 4;
        }
    }

    free(io_buf);
    flint_cleanup_master();
    return 0;
}

int main(int argc, char **argv) {
    int has_n = 0;
    uint64_t n = 0ULL;
    int has_list_range = 0;
    uint64_t range_start = 0ULL;
    uint64_t range_end = 0ULL;
    int list_stdin = 0;
    fib_list_format_t list_fmt = FIB_LIST_FMT_NONE;
    int precision = FIB_SCI_DEFAULT_PRECISION;
    int has_threads = 0;
    int threads = 0;
    const char *export_bin = NULL;
    int use_zstd = 0;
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
        if (strcmp(arg, "--list-stdin") == 0) {
            list_stdin = 1;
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

        matched = parse_flag_value(arg, "--list-range", argc, argv, &i, &val);
        if (matched < 0) {
            fprintf(stderr, "fib_flint: --list-range requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (parse_range_spec(val, &range_start, &range_end) != 0) {
                fprintf(stderr, "fib_flint: invalid --list-range '%s'\n", val);
                return 2;
            }
            has_list_range = 1;
            continue;
        }

        matched = parse_flag_value(arg, "--format", argc, argv, &i, &val);
        if (matched < 0) {
            fprintf(stderr, "fib_flint: --format requires a value\n");
            return 2;
        }
        if (matched > 0) {
            if (strcmp(val, "none") == 0) {
                list_fmt = FIB_LIST_FMT_NONE;
            } else if (strcmp(val, "bin") == 0) {
                list_fmt = FIB_LIST_FMT_BIN;
            } else if (strcmp(val, "sci") == 0) {
                list_fmt = FIB_LIST_FMT_SCI;
            } else {
                fprintf(stderr, "fib_flint: invalid --format '%s'\n", val);
                return 2;
            }
            continue;
        }

        matched = parse_flag_value(arg, "--precision", argc, argv, &i, &val);
        if (matched < 0) {
            fprintf(stderr, "fib_flint: --precision requires a value\n");
            return 2;
        }
        if (matched > 0) {
            uint64_t pval = 0ULL;
            if (fib_parse_strict_uint64(val, strlen(val), &pval) != 0 ||
                pval < (uint64_t)FIB_SCI_MIN_PRECISION || pval > (uint64_t)FIB_SCI_MAX_PRECISION) {
                fprintf(stderr, "fib_flint: invalid --precision '%s'\n", val);
                return 2;
            }
            precision = (int)pval;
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

        fprintf(stderr, "fib_flint: unknown or unexpected argument %s\n", arg);
        return 2;
    }

    if (decompress_zstd) {
        if (has_n || has_list_range || list_stdin || has_threads || export_bin != NULL || use_zstd) {
            fprintf(stderr, "fib_flint: --decompress-zstd is mutually exclusive with compute flags\n");
            return 2;
        }
        return fib_zstd_decompress_stream(stdin, stdout);
    }

    long nproc = sysconf(_SC_NPROCESSORS_ONLN);
    if (nproc < 1) {
        nproc = 1;
    }

    if (has_list_range || list_stdin) {
        if (has_n || (has_list_range && list_stdin) || use_zstd) {
            fprintf(stderr, "fib_flint: invalid flag combination for list mode\n");
            return 2;
        }
        if (export_bin != NULL) {
            list_fmt = FIB_LIST_FMT_BIN;
        }
        return run_list_mode(has_list_range, range_start, range_end, list_fmt, precision, export_bin, threads, nproc);
    }

    if (!has_n) {
        fprintf(stderr, "fib_flint: missing required --n <N>\n");
        return 2;
    }
    if (use_zstd && export_bin == NULL) {
        fprintf(stderr, "fib_flint: --zstd requires --export-bin\n");
        return 2;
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
        flint_cleanup_master();
        return 4;
    }
    clock_gettime(CLOCK_MONOTONIC, &t_compute_end);
    double compute_ms = elapsed_ms(t_start, t_compute_end);

    char sha_hex[65];
    char sci_out[FIB_SCI_BUF_CAP];
    if (fib_compute_commit_fields(n, &pair, precision, eff_threads, sha_hex, sci_out) != 0) {
        fprintf(stderr, "fib_flint: failed to compute COMMIT fields\n");
        fib_pair_free(&pair);
        flint_cleanup_master();
        return 4;
    }

    if (fib_emit_commit(stdout, n, pair.bitlen, (uint64_t)pair.fn_len, sha_hex, sci_out, compute_ms) != 0) {
        fprintf(stderr, "fib_flint: failed to write COMMIT\n");
        fib_pair_free(&pair);
        flint_cleanup_master();
        return 4;
    }

    char challenge_line[FIB_PROTOCOL_MAX_LINE + 1];
    size_t challenge_len = 0;
    if (fib_read_bounded_line(stdin, challenge_line, sizeof(challenge_line), &challenge_len) != 0) {
        fprintf(stderr, "fib_flint: missing or oversized CHALLENGE line\n");
        fib_pair_free(&pair);
        flint_cleanup_master();
        return 2;
    }

    uint64_t primes[8];
    if (fib_parse_challenge_line(challenge_line, challenge_len, primes) != 0) {
        fprintf(stderr, "fib_flint: invalid or composite CHALLENGE primes\n");
        fib_pair_free(&pair);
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
        flint_cleanup_master();
        return 4;
    }

    if (!cassini_ok || !pair.doubling_ok) {
        fprintf(stderr, "fib_flint: self-check failed (cassini_ok=%d doubling_ok=%d)\n",
                cassini_ok, pair.doubling_ok);
        fib_pair_free(&pair);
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
            flint_cleanup_master();
            return 4;
        }
    }

    fib_pair_free(&pair);
    flint_cleanup_master();
    return 0;
}

#endif
