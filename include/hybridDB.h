#ifndef HYBRIDDB_H
#define HYBRIDDB_H
#include <vector>
#include <future>
#include <algorithm>
#include "hnsw.h"
#include "kmeans.h"
#include "match.h"
#include "bitmapFilter.h"

template <typename DistanceFunc>

class HybridDB {
    private:
        int k;
        int dimensions;
        int nprobe;
        KMeans<DistanceFunc> kmeans;
        std::vector<HNSW<DistanceFunc>> clusters;
        std::vector<std::vector<size_t>> local_to_global; // local_to_global[cluster][local_id] = global_id

    public:
        HybridDB(int k, int dims, int nprobe)
            : k(k), dimensions(dims), nprobe(nprobe), kmeans(k, dims) {
            clusters.resize(k, HNSW<DistanceFunc>(dims));
            local_to_global.resize(k);
        }


        // Step 1: Train centroids on a dataset
        // You pass in raw float data (same format as bigVec — flat, contiguous)
        // This just wraps your existing KMeans::train
        void train(const float* data, int n_vectors, int n_iterations = 20) {
            kmeans.train(data, n_vectors, n_iterations);
        }

        // Step 2: Insert a vector with a global ID
        // Assigns it to nearest centroid, then inserts into that cluster's HNSW
        void insert(size_t global_id, const std::vector<float>& vec) {
            // KMeans::assign_vector returns the cluster index
            int cluster = kmeans.assign_vector(vec.data());

            // The local ID within this cluster's HNSW is just how many
            // vectors are already in that cluster
            size_t local_id = local_to_global[cluster].size();

            // Record the mapping so we can translate back later
            local_to_global[cluster].push_back(global_id);

            // Insert into that cluster's HNSW graph
            clusters[cluster].insert(local_id, vec);
        }

        // Batch insert — assigns all vectors to clusters, then builds each
        // cluster's HNSW in parallel (one thread per cluster)
        void batch_insert(const float* data, int n_vectors) {
            // Step 1: Assign each vector to a cluster, group into buckets
            // buckets[cluster] = list of (global_id, vector) pairs
            std::vector<std::vector<std::pair<size_t, std::vector<float>>>> buckets(k);

            for (int i = 0; i < n_vectors; i++) {
                const float* vec_ptr = data + i * dimensions;
                int cluster = kmeans.assign_vector(vec_ptr);
                std::vector<float> vec(vec_ptr, vec_ptr + dimensions);
                buckets[cluster].push_back({(size_t)i, vec});
            }

            // Step 2: Insert into each cluster's HNSW in parallel
            std::vector<std::future<void>> futures;
            for (int c = 0; c < k; c++) {
                if (buckets[c].empty()) continue;
                futures.push_back(std::async(std::launch::async,
                    [this, c, &buckets]() {
                        for (auto& [global_id, vec] : buckets[c]) {
                            size_t local_id = local_to_global[c].size();
                            local_to_global[c].push_back(global_id);
                            clusters[c].insert(local_id, vec);
                        }
                    }));
            }

            // Step 3: Wait for all clusters to finish
            for (auto& f : futures) {
                f.get();
            }
        }

        // Query with no filter — calls filtered version with empty filter
        std::vector<match> query(const std::vector<float>& query_vec, int top_n) {
            std::vector<uint64_t> empty;
            return query(query_vec, top_n, empty);
        }

        // Query with bitmap filter — only returns results where the bit is set
        std::vector<match> query(const std::vector<float>& query_vec, int top_n, const std::vector<uint64_t>& filter) {
            bool has_filter = !filter.empty();

            int fetch_n = top_n;
            int probes = std::min(nprobe, k);

            if (has_filter) {
                // Count how many vectors pass the filter using popcount
                // __builtin_popcountll counts the number of 1-bits in a uint64_t
                size_t passing = 0;
                for (uint64_t word : filter) {
                    passing += __builtin_popcountll(word);
                }

                // selectivity = fraction of vectors that pass (0.0 to 1.0)
                size_t total_vectors = filter.size() * 64;
                double selectivity = (total_vectors > 0) ? (double)passing / total_vectors : 1.0;

                // Scale inversely: if 5% pass, multiply by 1/0.05 = 20x
                // Clamp the multiplier so we don't go overboard
                double multiplier = (selectivity > 0.01) ? 1.0 / selectivity : 100.0;

                fetch_n = std::min((int)(top_n * multiplier), top_n * 100);
                probes = std::min((int)(nprobe * std::max(multiplier / 5.0, 1.0)), k);
            }

            // --- Phase A: Find the closest nprobe centroids ---
            std::vector<DistNode> centroid_dists;
            for (int i = 0; i < k; i++) {
                float d = DistanceFunc()(
                    query_vec.data(),
                    kmeans.get_centroid(i),
                    dimensions
                );
                centroid_dists.push_back({d, (size_t)i});
            }

            std::sort(centroid_dists.begin(), centroid_dists.end(),
                [](const DistNode& a, const DistNode& b) {
                    return a.dist < b.dist;
                });

            // --- Phase B: Search the top nprobe clusters' HNSW graphs ---
            std::vector<DistNode> all_candidates;
            // Loop 1: Launch all the async tasks, store each future in a vector
                                                                                  
            std::vector<std::future<std::vector<DistNode>>> futures;                        
            for (int i = 0; i < probes; i++) {                                              
                int cluster = centroid_dists[i].id;                                       
                if (local_to_global[cluster].empty()) continue;                             
                futures.push_back(std::async(std::launch::async,
                        [this, &query_vec, &filter, has_filter, fetch_n] (int cluster) -> std::vector<DistNode> {
                            std::vector<DistNode> candidates;
                            std::vector<DistNode> local_results = clusters[cluster].query(query_vec, fetch_n);
                            for (const DistNode& dn : local_results) {
                                size_t global_id = local_to_global[cluster][dn.id];
                                // If we have a filter, skip vectors that don't pass it
                                if (has_filter && !BitmapFilter::test(filter, global_id)) continue;
                                candidates.push_back({dn.dist, global_id});
                            }
                            return candidates;
                        }, cluster));
            }


            // Loop 2: Collect results from each future
              for (auto& f : futures) {
                std::vector<DistNode> candidates = f.get();
                all_candidates.insert(all_candidates.end(), candidates.begin(),
                candidates.end());
            }
            
            // --- Phase C: Merge and return top_n overall ---
            std::sort(all_candidates.begin(), all_candidates.end(),
                [](const DistNode& a, const DistNode& b) {
                    return a.dist < b.dist;
                });

            std::vector<match> results;
            for (int i = 0; i < top_n && i < (int)all_candidates.size(); i++) {
                match m;
                m.id = all_candidates[i].id;
                m.distance = all_candidates[i].dist;
                results.push_back(m);
            }
            return results;
        }
};

#endif





