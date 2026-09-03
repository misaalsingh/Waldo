Memory & Pointers                                                                       
  - Raw pointer = memory address. ptr + i moves to the next element                       
  - vec.data() gives a raw pointer to a vector's internal array                           
  - std::vector<float>(ptr, ptr + n) constructs a vector by copying from a pointer range  
  - Flat contiguous storage (std::vector<float>) is faster than nested vectors because it
  avoids pointer chasing and improves cache locality

  C++ File Structure
  - .h files = declarations (what exists), .cpp files = definitions (how it works)
  - Header guards (#ifndef / #define / #endif) prevent duplicate definitions
  - Never #include a .cpp file — only headers
  - Template class implementations must live entirely in the header

  Templates
  - template <typename T> lets the compiler generate type-specific code at compile time
  - Zero runtime overhead vs if/else branching
  - Functor structs with operator() are the idiomatic way to pass behavior as a template
  parameter

  SIMD (NEON)
  - Processes 4 floats simultaneously instead of 1
  - float32x4_t holds 4 floats, vld1q_f32(ptr) loads them
  - Always handle the remainder with a scalar loop for non-multiples of 4
  - vaddvq_f32 reduces 4 lanes to a single float

  Build System
  - CMake add_executable lists all .cpp files for a single binary
  - target_include_directories tells CMake where to find headers


Next steps:
- read up on other stuff:

  For reading material:
  - IVF: look at how Faiss implements IndexIVFFlat
  - Vamana/DiskANN: the Microsoft Research paper "DiskANN: Fast
  Accurate Billion-point Nearest Neighbor Search on a Single
  Node"
  - PQ: the original "Product Quantization for Nearest Neighbor
  Search" paper by Jegou et al.
  - HNSW