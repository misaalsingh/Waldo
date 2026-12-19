cmake_minimum_required(VERSION 3.20)                                                                      
project(VecDB VERSION 0.1 LANGUAGES CXX)

set(CMAKE_CXX_STANDARD 20)
set(CMAKE_CXX_STANDARD_REQUIRED ON)
set(CMAKE_CXX_FLAGS_RELEASE "-O3")
set(CMAKE_BUILD_TYPE Release)

# Enable SIMD flags per architecture
if(CMAKE_SYSTEM_PROCESSOR MATCHES "x86_64|AMD64|amd64")
    add_compile_options(-march=native)
endif()

add_executable(vecdb src/main.cpp src/vectorSimilarity.cpp)
target_include_directories(vecdb PRIVATE include)

add_library(vecdb_shared SHARED api/vecdb_capi.cpp src/vectorSimilarity.cpp)
target_include_directories(vecdb_shared PRIVATE include api)
set_target_properties(vecdb_shared PROPERTIES
    OUTPUT_NAME vecdb
    LIBRARY_OUTPUT_DIRECTORY ${CMAKE_BINARY_DIR}/lib
)