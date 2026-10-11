#ifndef BTREE_INDEX_H
#define BTREE_INDEX_H
#include <string>
#include <vector>
#include <map>
#include <algorithm>
#include <functional>

// KeyComparator: numeric comparison for INT/FLOAT, lexicographic for TEXT/VARCHAR/DATE/TIMESTAMP
struct KeyComparator {
    std::string column_type;

    KeyComparator() : column_type("TEXT") {}
    explicit KeyComparator(const std::string& type) : column_type(type) {}

    bool operator()(const std::string& a, const std::string& b) const {
        if (column_type == "INT" || column_type == "FLOAT") {
            try {
                double da = std::stod(a);
                double db = std::stod(b);
                return da < db;
            } catch (...) {
                return a < b;
            }
        }
        // TEXT, VARCHAR, DATE, TIMESTAMP — lexicographic
        return a < b;
    }
};

class BTreeIndex {
private:
    std::string index_name;
    std::string column_name;
    std::string column_type;
    // key → list of row IDs with that key value
    std::map<std::string, std::vector<size_t>, KeyComparator> entries;

public:
    BTreeIndex() : entries(KeyComparator("TEXT")) {}

    BTreeIndex(const std::string& name, const std::string& col, const std::string& type)
        : index_name(name), column_name(col), column_type(type), entries(KeyComparator(type)) {}

    const std::string& get_name() const { return index_name; }
    const std::string& get_column() const { return column_name; }
    const std::string& get_type() const { return column_type; }
    size_t size() const { return entries.size(); }

    void insert(size_t row_id, const std::string& value) {
        entries[value].push_back(row_id);
    }

    void remove(size_t row_id, const std::string& value) {
        auto it = entries.find(value);
        if (it != entries.end()) {
            auto& ids = it->second;
            ids.erase(std::remove(ids.begin(), ids.end(), row_id), ids.end());
            if (ids.empty()) {
                entries.erase(it);
            }
        }
    }

    // Exact equality lookup
    std::vector<size_t> lookup_eq(const std::string& value) const {
        auto it = entries.find(value);
        if (it != entries.end()) {
            return it->second;
        }
        return {};
    }

    // Range lookup with flags: include_min, include_max
    // Empty min/max string means unbounded on that side
    std::vector<size_t> lookup_range(const std::string& min_val, const std::string& max_val,
                                      bool has_min, bool has_max,
                                      bool include_min, bool include_max) const {
        std::vector<size_t> result;

        auto start = entries.begin();
        auto end = entries.end();

        if (has_min) {
            if (include_min) {
                start = entries.lower_bound(min_val);
            } else {
                start = entries.upper_bound(min_val);
            }
        }

        if (has_max) {
            if (include_max) {
                end = entries.upper_bound(max_val);
            } else {
                end = entries.lower_bound(max_val);
            }
        }

        for (auto it = start; it != end; ++it) {
            result.insert(result.end(), it->second.begin(), it->second.end());
        }

        return result;
    }

    // Return all row IDs in sorted key order (for ORDER BY)
    std::vector<size_t> scan_ordered(bool descending) const {
        std::vector<size_t> result;
        if (descending) {
            for (auto it = entries.rbegin(); it != entries.rend(); ++it) {
                result.insert(result.end(), it->second.begin(), it->second.end());
            }
        } else {
            for (const auto& [key, ids] : entries) {
                result.insert(result.end(), ids.begin(), ids.end());
            }
        }
        return result;
    }
};

#endif
