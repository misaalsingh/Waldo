#ifndef BITMAP_FILTER_H
#define BITMAP_FILTER_H
#include <vector>
#include <string>
#include <unordered_map>

class BitmapFilter {
    private:
        // bitmaps["category"]["electronics"] = bit array where bit i = 1 means vector i is electronics
        std::unordered_map<std::string, std::unordered_map<std::string, std::vector<uint64_t>>> bitmaps;

        // Total number of uint64_t words needed to cover all vectors
        size_t num_words = 0;

    public:
        // Call this once to set the capacity (how many vectors you'll have)
        void resize(size_t num_vectors) {
            // Each uint64_t holds 64 bits. Round up to cover all vectors.
            // e.g. 100 vectors → (100 + 63) / 64 = 2 words (128 bits)
            num_words = (num_vectors + 63) / 64;
        }

        // Mark that vector_id has this attribute=value
        // e.g. set("category", "electronics", 42)
        void set(const std::string& attr, const std::string& value, size_t vector_id) {
            // Create the bitmap if it doesn't exist yet
            auto& bitmap = bitmaps[attr][value];
            if (bitmap.size() < num_words) {
                bitmap.resize(num_words, 0);
            }

            // Which uint64_t does this vector live in?
            size_t word_index = vector_id / 64;
            // Which bit within that uint64_t?
            size_t bit_index = vector_id % 64;
            // Set that bit to 1
            bitmap[word_index] |= (1ULL << bit_index);
        }

        // Get the bitmap for a given attribute=value
        // Returns an empty vector if the attribute/value doesn't exist
        std::vector<uint64_t> get_bitmap(const std::string& attr, const std::string& value) const {
            auto attr_it = bitmaps.find(attr);
            if (attr_it == bitmaps.end()) return std::vector<uint64_t>(num_words, 0);

            auto val_it = attr_it->second.find(value);
            if (val_it == attr_it->second.end()) return std::vector<uint64_t>(num_words, 0);

            return val_it->second;
        }

        // AND two bitmaps — result has bit set only where BOTH inputs have it set
        // Use for: "category=electronics AND color=red"
        static std::vector<uint64_t> bitmap_and(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b) {
            size_t size = std::min(a.size(), b.size());
            std::vector<uint64_t> result(size);
            for (size_t i = 0; i < size; i++) {
                result[i] = a[i] & b[i];  // 64 vectors filtered per operation
            }
            return result;
        }

        // OR two bitmaps — result has bit set where EITHER input has it set
        // Use for: "category=electronics OR category=clothing"
        static std::vector<uint64_t> bitmap_or(const std::vector<uint64_t>& a, const std::vector<uint64_t>& b) {
            size_t size = std::max(a.size(), b.size());
            std::vector<uint64_t> result(size, 0);
            for (size_t i = 0; i < a.size(); i++) result[i] |= a[i];
            for (size_t i = 0; i < b.size(); i++) result[i] |= b[i];
            return result;
        }

        // Check if a specific vector passes the filter
        static bool test(const std::vector<uint64_t>& bitmap, size_t vector_id) {
            size_t word_index = vector_id / 64;
            size_t bit_index = vector_id % 64;
            if (word_index >= bitmap.size()) return false;
            return (bitmap[word_index] >> bit_index) & 1;
        }
};

#endif
