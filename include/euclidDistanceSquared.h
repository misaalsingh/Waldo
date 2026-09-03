#ifndef EUCLIDDISTANCESQUARED_H
#define EUCLIDDISTANCESQUARED_H
#include <vector>
#include "vectorSimilarity.h"

struct EuclidDistanceSquared {
    float operator()(
        const float* vec1, 
        const float* vec2, 
        int size
    )
    {
        return euclidDistanceSquared(vec1, vec2, size);
    }
};


#endif