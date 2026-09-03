#ifndef COSINEDISTANCE_H
#define COSINEDISTANCE_H
#include <vector>
#include "match.h"
#include "vectorSimilarity.h"

struct CosineDistance {
    float operator()(
        const float* vec1, 
        const float* vec2, 
        int size
    )
    {
        return cosineDistance(vec1, vec2, size);    
    }
};

#endif