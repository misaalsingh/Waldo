#include <vector>
#include <cmath>
#include "vectorSimilarity.h"

#if defined(__ARM_NEON) || defined(__ARM_NEON__)
    #include <arm_neon.h>
    #define SIMD_NEON 1
#elif defined(__SSE__) || defined(__x86_64__) || defined(_M_X64)
    #include <immintrin.h>
    #define SIMD_SSE 1
#endif


float dotProduct(
    const float* vec1,
    const float* vec2,
    int size
)
{
    int i = 0;
    float dot = 0;

#if defined(SIMD_NEON)
    float32x4_t sum = vdupq_n_f32(0);
    for(; i <= size - 4; i += 4) {
        float32x4_t f1 = vld1q_f32(vec1 + i);
        float32x4_t f2 = vld1q_f32(vec2 + i);
        sum = vaddq_f32(sum, vmulq_f32(f1, f2));
    }
    dot = vaddvq_f32(sum);
#elif defined(SIMD_SSE)
    __m128 sum = _mm_setzero_ps();
    for(; i <= size - 4; i += 4) {
        __m128 f1 = _mm_loadu_ps(vec1 + i);
        __m128 f2 = _mm_loadu_ps(vec2 + i);
        sum = _mm_add_ps(sum, _mm_mul_ps(f1, f2));
    }
    // Horizontal sum: sum all 4 lanes
    __m128 shuf = _mm_movehdup_ps(sum);
    __m128 s = _mm_add_ps(sum, shuf);
    shuf = _mm_movehl_ps(shuf, s);
    s = _mm_add_ss(s, shuf);
    dot = _mm_cvtss_f32(s);
#endif

    for(; i < size; i++) {
        dot += (vec1[i] * vec2[i]);
    }
    return dot;
}

float magnitude(
    const float* vec,
    int size
)
{
    float mag = 0;
    int i = 0;

#if defined(SIMD_NEON)
    float32x4_t sum = vdupq_n_f32(0);
    for(; i <= size - 4; i += 4) {
        float32x4_t f = vld1q_f32(vec + i);
        sum = vaddq_f32(sum, vmulq_f32(f, f));
    }
    mag = vaddvq_f32(sum);
#elif defined(SIMD_SSE)
    __m128 sum = _mm_setzero_ps();
    for(; i <= size - 4; i += 4) {
        __m128 f = _mm_loadu_ps(vec + i);
        sum = _mm_add_ps(sum, _mm_mul_ps(f, f));
    }
    __m128 shuf = _mm_movehdup_ps(sum);
    __m128 s = _mm_add_ps(sum, shuf);
    shuf = _mm_movehl_ps(shuf, s);
    s = _mm_add_ss(s, shuf);
    mag = _mm_cvtss_f32(s);
#endif

    for(; i < size; i++) {
        mag += (vec[i] * vec[i]);
    }
    return sqrt(mag);
}

float cosineDistance(
    const float* vec1,
    const float* vec2,
    int size
)
{
    // dot(a,b) / (mag(a) * mag(B))
    return 1 - dotProduct(vec1, vec2, size) / (magnitude(vec1, size) * magnitude(vec2, size));
}

float euclidDistance(
    const float* vec1,
    const float* vec2,
    int size
    )
{
    float res = 0;
    int i = 0;

#if defined(SIMD_NEON)
    float32x4_t sum = vdupq_n_f32(0);
    for(; i <= size - 4; i += 4) {
        float32x4_t f1 = vld1q_f32(vec1 + i);
        float32x4_t f2 = vld1q_f32(vec2 + i);
        float32x4_t d = vmulq_f32(vsubq_f32(f1, f2), vsubq_f32(f1, f2));
        sum = vaddq_f32(sum, d);
    }
    res = vaddvq_f32(sum);
#elif defined(SIMD_SSE)
    __m128 sum = _mm_setzero_ps();
    for(; i <= size - 4; i += 4) {
        __m128 f1 = _mm_loadu_ps(vec1 + i);
        __m128 f2 = _mm_loadu_ps(vec2 + i);
        __m128 d = _mm_sub_ps(f1, f2);
        sum = _mm_add_ps(sum, _mm_mul_ps(d, d));
    }
    __m128 shuf = _mm_movehdup_ps(sum);
    __m128 s = _mm_add_ps(sum, shuf);
    shuf = _mm_movehl_ps(shuf, s);
    s = _mm_add_ss(s, shuf);
    res = _mm_cvtss_f32(s);
#endif

    for (; i < size; i++){
        res += (vec1[i] - vec2[i]) * (vec1[i] - vec2[i]);
    }
    return sqrt(res);
}

float euclidDistanceSquared(
    const float* vec1,
    const float* vec2,
    int size
) {
    float res = 0;
    int i = 0;

#if defined(SIMD_NEON)
    float32x4_t sum = vdupq_n_f32(0);
    for(; i <= size - 4; i += 4) {
        float32x4_t f1 = vld1q_f32(vec1 + i);
        float32x4_t f2 = vld1q_f32(vec2 + i);
        float32x4_t d = vmulq_f32(vsubq_f32(f1, f2), vsubq_f32(f1, f2));
        sum = vaddq_f32(sum, d);
    }
    res = vaddvq_f32(sum);
#elif defined(SIMD_SSE)
    __m128 sum = _mm_setzero_ps();
    for(; i <= size - 4; i += 4) {
        __m128 f1 = _mm_loadu_ps(vec1 + i);
        __m128 f2 = _mm_loadu_ps(vec2 + i);
        __m128 d = _mm_sub_ps(f1, f2);
        sum = _mm_add_ps(sum, _mm_mul_ps(d, d));
    }
    __m128 shuf = _mm_movehdup_ps(sum);
    __m128 s = _mm_add_ps(sum, shuf);
    shuf = _mm_movehl_ps(shuf, s);
    s = _mm_add_ss(s, shuf);
    res = _mm_cvtss_f32(s);
#endif

    for (; i < size; i++){
        res += (vec1[i] - vec2[i]) * (vec1[i] - vec2[i]);
    }
    return res;
}