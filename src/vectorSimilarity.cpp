#include <vector>
#include <cmath>
#include <arm_neon.h>
#include "vectorSimilarity.h"


float dotProduct(
    const float* vec1,
    const float* vec2,
    int size
)
{
    int i = 0;
    float dot = 0;
    float32x4_t sum = vdupq_n_f32(0);

    for(; i <=size - 4; i+=4) {
        float32x4_t f1= vld1q_f32(vec1 + i);
        float32x4_t f2 = vld1q_f32(vec2 + i);
        sum = vaddq_f32(sum, vmulq_f32(f1, f2));
    }
    dot = vaddvq_f32(sum);

    for(; i< size; i++) {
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
    float32x4_t sum = vdupq_n_f32(0);

    for(; i<=size-4; i+=4) {
        float32x4_t f = vld1q_f32(vec + i);
        sum = vaddq_f32(sum, vmulq_f32(f, f));
    }
    mag = vaddvq_f32(sum);
    for(; i<size; i++) {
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
    float32x4_t sum = vdupq_n_f32(0);
    float res = 0;
    int i = 0;
    for(; i <= size - 4; i+=4) {
        float32x4_t f1 = vld1q_f32(vec1 + i);
        float32x4_t f2 = vld1q_f32(vec2 + i);
        float32x4_t d = vmulq_f32(vsubq_f32(f1, f2), vsubq_f32(f1, f2)); 
        sum = vaddq_f32(sum, d);
    }
    res = vaddvq_f32(sum);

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
    float32x4_t sum = vdupq_n_f32(0);
    float res = 0;
    int i = 0;
    for(; i <= size - 4; i+=4) {
        float32x4_t f1 = vld1q_f32(vec1 + i);
        float32x4_t f2 = vld1q_f32(vec2 + i);
        float32x4_t d = vmulq_f32(vsubq_f32(f1, f2), vsubq_f32(f1, f2)); 
        sum = vaddq_f32(sum, d);
    }
    res = vaddvq_f32(sum);

    for (; i < size; i++){
        res += (vec1[i] - vec2[i]) * (vec1[i] - vec2[i]);
    }
    return res;
}

//   - vld1q_f32(ptr) — load 4 floats from a pointer into a float32x4_t
//   - vsubq_f32(a, b) — subtract two float32x4_t
//   - vmulq_f32(a, b) — multiply two float32x4_t
//   - vaddq_f32(a, b) — add two float32x4_t