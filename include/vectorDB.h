#ifndef VECTORDB_H
#define VECTORDB_H
#include <vector>
#include "match.h"
#include "vectorSimilarity.h"
#include <stdexcept>
#include <algorithm>

template <typename DistanceFunc>

class vectorDB {
    private:
        std::vector<float> bigVec; //big vectoring storing data for everything else
        int dimensions = 0;
        int counter= 0;
    public:
        vectorDB(int dim) {
            dimensions = dim;
        };

        void addVec(std::vector<float> vec1){
            if (dimensions != vec1.size()) {
        throw std::invalid_argument("Vector Dimension mismatch");
            }
            else {
                for(float v : vec1) {
                    bigVec.push_back(v);
                }
            }
        };

        std::vector<match> searchVec(std::vector<float> vec1, int n) {
            std::vector<match> matches;
            int idx = 0;
    
            //idea is to loop through the big mf
                //i -> counter * dim 
            while (idx * dimensions < bigVec.size()) {
                float* ptr1 = bigVec.data() + idx * dimensions;
                //store dimensions and then calculate distance
                match m;
                m.id = idx;
                m.distance = DistanceFunc()(vec1.data(), ptr1, dimensions);
                m.v = std::vector<float>(ptr1, ptr1 + dimensions);
                idx += 1;
                matches.push_back(m);
            }
                    
            std::sort(matches.begin(), matches.end(), [](const match& a, const match& b) {
                return a.distance < b.distance;
            });

            return std::vector<match> (matches.begin(), matches.begin() + n);
}
};

#endif