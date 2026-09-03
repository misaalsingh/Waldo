#ifndef VECTORSIMILARITY_H
#define VECTORSIMILARITY_H
#include <vector>

float dotProduct(
    const float* vec1,
    const float* vec2,
    int size
);

float magnitude(
    const float* vec,
    int size
);

float euclidDistance(
    const float* vec1, 
    const float* vec2, 
    int size
);

float cosineDistance(
    const float* vec1, 
    const float* vec2, 
    int size 
);

float euclidDistanceSquared(
    const float* vec1,
    const float* vec2,
    int size
);

#endif