#ifndef KMEANS_H
#define KMEANS_H
#include <vector>
#include <random>
#include <limits>
#include "euclidDistanceSquared.h"

#if defined(__ARM_NEON) || defined(__ARM_NEON__)
    #include <arm_neon.h>
    #define KMEANS_SIMD_NEON 1
#elif defined(__SSE__) || defined(__x86_64__) || defined(_M_X64)
    #include <immintrin.h>
    #define KMEANS_SIMD_SSE 1
#endif

template <typename DistanceFunc>

class KMeans {
    private:

        std::vector<float> centroids;
        std::vector<int> assignments;
        int k;
        int dimensions; 
        std::mt19937 rng;
        std::uniform_int_distribution<> uniform_dist;


    public:

        KMeans(int k, int dimensions) :
        k(k), dimensions(dimensions) {
        };

        const float* get_centroid(int i) const { return centroids.data() + i * dimensions; }



        int assign_vector(const float* input_vec){
            //take the vectors in the mf and compute the dist
            int closest_centriod = -1;
            float min_distance = std::numeric_limits<float>::max(); 
            for (int i = 0; i < k; i++) {
                float d = DistanceFunc()(input_vec, centroids.data() + i * dimensions, dimensions);
                if (d < min_distance) {
                    min_distance = d;
                    closest_centriod = i;
                }
            }
            return closest_centriod;
        };

        void train(const float* vec1, int n_vectors, int n_iterations = 10) {
            std::uniform_int_distribution<int> dist(0, n_vectors - 1);


            // K-means++ initialization
            // Pick first centroid randomly
            int first = dist(rng);
            const float* first_ptr = vec1 + first * dimensions;
            for (int j = 0; j < dimensions; j++) {
                centroids.push_back(first_ptr[j]);
            }

            // distance from vector i to its nearest centroid so far
            std::vector<float> min_dists(n_vectors, std::numeric_limits<float>::max());

            // Step 2: Pick remaining k-1 centroids
            for (int c = 1; c < k; c++) {
                // Update min distances with the centroid we just added (c-1)
                const float* newest_centroid = centroids.data() + (c - 1) * dimensions;
                for (int i = 0; i < n_vectors; i++) {
                    float d = DistanceFunc()(vec1 + i * dimensions, newest_centroid, dimensions);
                    if (d < min_dists[i]) {
                        min_dists[i] = d;
                    }
                }

                // Pick next centroid with probability proportional to distance
                // Farther vectors are more likely to be chosen
                std::discrete_distribution<int> weighted(min_dists.begin(), min_dists.end());
                int next = weighted(rng);

                const float* next_ptr = vec1 + next * dimensions;
                for (int j = 0; j < dimensions; j++) {
                    centroids.push_back(next_ptr[j]);
                }
            }

            assignments.resize(n_vectors, -1);

            for (int iter = 0; iter < n_iterations; iter++) {
                // Assign each vector to its closest centroid, count changes
                int changed = 0;
                for (int i = 0; i < n_vectors; i++) {
                    int new_cluster = assign_vector(vec1 + i * dimensions);
                    if (new_cluster != assignments[i]) {
                        changed++;
                        assignments[i] = new_cluster;
                    }
                }

                // Stop early if less than 1% of vectors changed clusters
                if (iter > 0 && changed < n_vectors / 100) break;

                // Recompute centroids (SIMD-accelerated)
                std::vector<float> sums(k * dimensions, 0.0f);
                std::vector<int> counts(k, 0);
                for (int i = 0; i < n_vectors; i++) {
                    int c = assignments[i];
                    const float* vec_ptr = vec1 + i * dimensions;
                    float* sum_ptr = sums.data() + c * dimensions;

                    // Accumulate 4 floats at a time with SIMD
                    int j = 0;
#if defined(KMEANS_SIMD_NEON)
                    for (; j + 4 <= dimensions; j += 4) {
                        float32x4_t v = vld1q_f32(vec_ptr + j);
                        float32x4_t s = vld1q_f32(sum_ptr + j);
                        vst1q_f32(sum_ptr + j, vaddq_f32(s, v));
                    }
#elif defined(KMEANS_SIMD_SSE)
                    for (; j + 4 <= dimensions; j += 4) {
                        __m128 v = _mm_loadu_ps(vec_ptr + j);
                        __m128 s = _mm_loadu_ps(sum_ptr + j);
                        _mm_storeu_ps(sum_ptr + j, _mm_add_ps(s, v));
                    }
#endif
                    // Scalar remainder
                    for (; j < dimensions; j++) {
                        sum_ptr[j] += vec_ptr[j];
                    }
                    counts[c]++;
                }
                for (int c = 0; c < k; c++) {
                    if (counts[c] > 0) {
                        float* cent_ptr = centroids.data() + c * dimensions;
                        float* sum_ptr = sums.data() + c * dimensions;
                        float inv_count = 1.0f / (float)counts[c];

                        // Divide 4 floats at a time
                        int j = 0;
#if defined(KMEANS_SIMD_NEON)
                        float32x4_t count_vec = vdupq_n_f32((float)counts[c]);
                        for (; j + 4 <= dimensions; j += 4) {
                            float32x4_t s = vld1q_f32(sum_ptr + j);
                            vst1q_f32(cent_ptr + j, vdivq_f32(s, count_vec));
                        }
#elif defined(KMEANS_SIMD_SSE)
                        __m128 inv_count_vec = _mm_set1_ps(inv_count);
                        for (; j + 4 <= dimensions; j += 4) {
                            __m128 s = _mm_loadu_ps(sum_ptr + j);
                            _mm_storeu_ps(cent_ptr + j, _mm_mul_ps(s, inv_count_vec));
                        }
#endif
                        // Scalar remainder
                        for (; j < dimensions; j++) {
                            cent_ptr[j] = sum_ptr[j] * inv_count;
                        }
                    }
                }
            }
        }
    };




#endif