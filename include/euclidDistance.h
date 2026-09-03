#ifndef EUCLIDDISTANCE_H
#define EUCLIDDISTANCE_H
#include <vector>
#include "vectorSimilarity.h"

struct EuclidDistance {
    float operator()(
        const float* vec1, 
        const float* vec2, 
        int size
    )
    {
        return euclidDistance(vec1, vec2, size);
    }
};


#endif