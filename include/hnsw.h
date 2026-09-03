#ifndef HNSW_H
#define HNSW_H
#include <queue>
#include <unordered_map>
#include <vector>
#include <random>
#include <cmath>
#include <algorithm>
#include <unordered_set>
#include "match.h"
#include "vectorSimilarity.h"



struct DistNode {
    float dist;
    size_t id;

    bool operator<(const DistNode& other) const {
        return dist < other.dist;
    }

    bool operator>(const DistNode& other) const {
        return dist > other.dist;
    }
};

struct Node {
    size_t id;
    int max_level;
    std::vector<std::vector<size_t>> neighbors; // neighbors[layer] = list of neighbor ids
};

template <typename DistanceFunc>

class HNSW  {
    private:
        std::vector<Node> nodes;
        int visited_counter = 0;
        std::vector<int> visited;
        std::vector<float> bigVec;
        int dimensions;
        size_t enter_node = -1;
        int current_max_level = -1;

        int M;
        int efConstruction;
        int efSearch;
        double mL; // Decay factor (usually 1/log(M))
        
        std::mt19937 rng;
        std::uniform_real_distribution<> uniform_dist;

    int getRandomLevel() {
        int level = (int)(-log(uniform_dist(rng)) * mL);
        return std::max(0, level);
    };

    public:
        HNSW(int dims, int M_val = 16, int efC = 200, int efS = 50)
            : dimensions(dims), M(M_val), efConstruction(efC), efSearch(efS) {
            mL = 1.0 / std::log(M);
            rng.seed(1337);
            uniform_dist = std::uniform_real_distribution<>(0.0, 1.0);
        }

        const float* get_vector(size_t id) const { return bigVec.data() + id * dimensions; }

        std::priority_queue<DistNode, std::vector<DistNode>, std::less<DistNode>>
        
        search_layer(const std::vector<float>& query, const std::vector<size_t>& enter_points, int level, int ef) {   
            std::priority_queue<DistNode, std::vector<DistNode>, std::less<DistNode>> v;
            std::priority_queue<DistNode, std::vector<DistNode>, std::greater<DistNode>> C;
            visited_counter += 1;

            for (size_t ep : enter_points) {
                float d = DistanceFunc()(query.data(), bigVec.data() + ep * dimensions, dimensions);
                visited[ep] = visited_counter;
                C.push({d, ep});
                v.push({d, ep});
            }
        
        while (!C.empty()) {
            DistNode curr = C.top();
            C.pop();

            DistNode farthest_result = v.top();
            if (curr.dist > farthest_result.dist) {
                break; // Prune search if we are moving away
            }

            for (size_t neighbor : nodes[curr.id].neighbors[level]) {
                if (visited[neighbor] != visited_counter) {
                    visited[neighbor] = visited_counter;
                    float d = DistanceFunc()(query.data(), bigVec.data() + neighbor * dimensions, dimensions);
                    
                    farthest_result = v.top();
                    if (d < farthest_result.dist || v.size() < ef) {
                        C.push({d, neighbor});
                        v.push({d, neighbor});

                        if (v.size() > ef) {
                            v.pop(); // Remove the farthest element
                        }
                    }
                }
            }
        }
        return v;
    }

        void insert(size_t id, const std::vector<float>& vec) {
            bigVec.insert(bigVec.end(), vec.begin(), vec.end());
            int rL = getRandomLevel();
            Node newNode;
            newNode.id = id;
            newNode.max_level = rL;
            newNode.neighbors.resize(rL + 1);
            visited.push_back(0);
            nodes.push_back(newNode);

            if (enter_node == (size_t)-1) {
                enter_node = id;
                current_max_level = newNode.max_level;
                return;
            }

            size_t curr_obj = enter_node;
            float curr_dist = DistanceFunc()(vec.data(), bigVec.data() + curr_obj * dimensions, dimensions);

            // Greedy navigate layers above new node's level
            for (int l = current_max_level; l > rL; --l) {
                bool changed = true;
                while (changed) {
                    changed = false;
                    for (size_t neighbor : nodes[curr_obj].neighbors[l]) {
                        float d = DistanceFunc()(vec.data(), bigVec.data() + neighbor * dimensions, dimensions);
                        if (d < curr_dist) {
                            curr_dist = d;
                            curr_obj = neighbor;
                            changed = true;
                        }
                    }
                }
            }

            // At layers the new node belongs to, find and connect neighbors
            for (int l = std::min(rL, current_max_level); l >= 0; --l) {
                auto results = search_layer(vec, {curr_obj}, l, efConstruction);

                // results is a max-heap, so drain it into a vector to get closest first
                std::vector<DistNode> candidates;
                while (!results.empty()) {
                    candidates.push_back(results.top());
                    results.pop();
                }
                // candidates is now farthest-first, reverse to get closest-first
                std::reverse(candidates.begin(), candidates.end());

                // Connect to top M closest neighbors
                int count = 0;
                for (const auto& dn : candidates) {
                    if (count >= M) break;
                    nodes[id].neighbors[l].push_back(dn.id);

                    // Bidirectional connection
                    if (nodes[dn.id].neighbors.size() > (size_t)l) {
                        nodes[dn.id].neighbors[l].push_back(id);
                        // Trim if over max connections
                        if (nodes[dn.id].neighbors[l].size() > (size_t)(M * 2)) {
                            nodes[dn.id].neighbors[l].resize(M * 2);
                        }
                    }
                    count++;
                }
            }


            // Update entry point if new node has higher level
            if (rL > current_max_level) {
                enter_node = id;
                current_max_level = rL;
            }
        }

        std::vector<DistNode> query(const std::vector<float>& query_vec, int k) {
            size_t curr_obj = enter_node;
            float curr_dist = DistanceFunc()(query_vec.data(), bigVec.data() + curr_obj * dimensions, dimensions);

            for (int l = current_max_level; l>=1; --l) {
                bool changed = true;
                while (changed) {
                    changed = false;
                    for (size_t neighbor : nodes[curr_obj].neighbors[l]) {
                        float d = DistanceFunc()(query_vec.data(), bigVec.data() + neighbor * dimensions, dimensions);
                        if (d < curr_dist) {
                            curr_dist = d;
                            curr_obj = neighbor;
                            changed = true;
                        }
                    }
                }
            }
            auto results = search_layer(query_vec, {curr_obj}, 0 , efSearch);

            std::vector<DistNode> topK;

            while (!results.empty() && topK.size() < (size_t)k) {
                topK.push_back(results.top());
                results.pop();
            }
            return topK;

        };
};


#endif