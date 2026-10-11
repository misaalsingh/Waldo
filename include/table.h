#ifndef TABLE_H
#define TABLE_H
#include <string>
#include <vector>
#include <memory>
#include <optional>
#include <unordered_map>
#include <unordered_set>
#include <sstream>
#include <regex>
#include <algorithm>
#include <cmath>
#include "hybridDB.h"
#include "bitmapFilter.h"
#include "euclidDistance.h"
#include "parser.h"
#include "btree_index.h"

// Row type: column_name → optional value (nullopt = NULL)
using Row = std::unordered_map<std::string, std::optional<std::string>>;

// Evaluate a built-in function call against a row (standalone version for WHERE evaluation)
inline std::string evaluate_builtin_function(const Row& row, const FunctionCall& fc) {
    // Resolve arguments
    std::vector<std::string> resolved;
    for (size_t i = 0; i < fc.args.size(); i++) {
        if (fc.arg_is_literal[i]) {
            resolved.push_back(fc.args[i] == "__NULL__" ? "" : fc.args[i]);
        } else {
            auto it = row.find(fc.args[i]);
            if (it != row.end() && it->second.has_value()) {
                resolved.push_back(it->second.value());
            } else {
                resolved.push_back("");
            }
        }
    }

    if (fc.func_name == "UPPER") {
        if (resolved.empty()) return "";
        std::string s = resolved[0];
        std::transform(s.begin(), s.end(), s.begin(), ::toupper);
        return s;
    }
    if (fc.func_name == "LOWER") {
        if (resolved.empty()) return "";
        std::string s = resolved[0];
        std::transform(s.begin(), s.end(), s.begin(), ::tolower);
        return s;
    }
    if (fc.func_name == "LENGTH") {
        return resolved.empty() ? "0" : std::to_string(resolved[0].size());
    }
    if (fc.func_name == "SUBSTRING") {
        if (resolved.size() < 3) return "";
        std::string str = resolved[0];
        int start = std::stoi(resolved[1]) - 1;
        int len = std::stoi(resolved[2]);
        if (start < 0) start = 0;
        if (start >= (int)str.size()) return "";
        return str.substr(start, len);
    }
    if (fc.func_name == "TRIM") {
        if (resolved.empty()) return "";
        std::string s = resolved[0];
        size_t start = s.find_first_not_of(" \t\n\r");
        size_t end = s.find_last_not_of(" \t\n\r");
        if (start == std::string::npos) return "";
        return s.substr(start, end - start + 1);
    }
    if (fc.func_name == "CONCAT") {
        std::string result;
        for (const auto& a : resolved) result += a;
        return result;
    }
    if (fc.func_name == "ABS" || fc.func_name == "ROUND" || fc.func_name == "CEIL" || fc.func_name == "FLOOR") {
        if (resolved.empty()) return "";
        try {
            double v = std::stod(resolved[0]);
            if (fc.func_name == "ABS") v = std::abs(v);
            else if (fc.func_name == "ROUND") v = std::round(v);
            else if (fc.func_name == "CEIL") v = std::ceil(v);
            else if (fc.func_name == "FLOOR") v = std::floor(v);
            std::string s = std::to_string(v);
            if (s.find('.') != std::string::npos) {
                s.erase(s.find_last_not_of('0') + 1);
                if (s.back() == '.') s.pop_back();
            }
            return s;
        } catch (...) { return ""; }
    }
    if (fc.func_name == "COALESCE") {
        for (size_t i = 0; i < fc.args.size(); i++) {
            if (fc.arg_is_literal[i]) {
                if (fc.args[i] != "__NULL__") return resolved[i];
            } else {
                auto it = row.find(fc.args[i]);
                if (it != row.end() && it->second.has_value()) return it->second.value();
            }
        }
        return "";
    }
    return "";
}

// --- Unified WHERE evaluation ---
// Evaluates a single WhereCondition against a row.
// Returns true if the condition is satisfied.
inline bool evaluate_condition(const Row& row, const WhereCondition& cond) {
    // If column side is a function, evaluate it and use the result as the value
    if (cond.has_function && cond.where_function) {
        std::string func_val = evaluate_builtin_function(row, *cond.where_function);
        // Build a temporary condition with the resolved value
        WhereCondition resolved_cond = cond;
        resolved_cond.has_function = false;
        resolved_cond.column = "__func_result__";
        // Create a temporary row with the function result
        Row temp_row = row;
        temp_row["__func_result__"] = func_val;
        return evaluate_condition(temp_row, resolved_cond);
    }

    // IS NULL / IS NOT NULL
    if (cond.op == "IS") {
        auto it = row.find(cond.column);
        // Column not found or value is nullopt → IS NULL is true
        if (it == row.end() || !it->second.has_value()) return true;
        return false;
    }
    if (cond.op == "IS NOT") {
        auto it = row.find(cond.column);
        if (it == row.end() || !it->second.has_value()) return false;
        return true;
    }

    // For all other ops, get the value — if NULL, condition fails (SQL NULL semantics)
    auto it = row.find(cond.column);
    if (it == row.end() || !it->second.has_value()) return false;
    const std::string& val = it->second.value();

    // LIKE pattern matching
    if (cond.op == "LIKE") {
        // Translate SQL LIKE pattern to regex: % → .*, _ → ., escape others
        std::string pattern;
        for (char c : cond.value) {
            if (c == '%') pattern += ".*";
            else if (c == '_') pattern += ".";
            else if (c == '.' || c == '\\' || c == '^' || c == '$' ||
                     c == '+' || c == '?' || c == '(' || c == ')' ||
                     c == '[' || c == ']' || c == '{' || c == '}' || c == '|') {
                pattern += '\\';
                pattern += c;
            } else {
                pattern += c;
            }
        }
        try {
            std::regex re(pattern, std::regex::icase);
            return std::regex_match(val, re);
        } catch (...) {
            return false;
        }
    }

    // IN (v1, v2, ...)
    if (cond.op == "IN") {
        for (const auto& v : cond.in_values) {
            if (val == v) return true;
        }
        return false;
    }

    // BETWEEN v1 AND v2
    if (cond.op == "BETWEEN") {
        try {
            double dval = std::stod(val);
            double dlo = std::stod(cond.value);
            double dhi = std::stod(cond.value2);
            return dval >= dlo && dval <= dhi;
        } catch (...) {
            // String comparison fallback
            return val >= cond.value && val <= cond.value2;
        }
    }

    // Standard comparison operators: =, !=, <, >, <=, >=
    if (cond.op == "=") return val == cond.value;
    if (cond.op == "!=") return val != cond.value;

    // Numeric comparison with string fallback
    try {
        double dval = std::stod(val);
        double dcond = std::stod(cond.value);
        if (cond.op == ">") return dval > dcond;
        if (cond.op == "<") return dval < dcond;
        if (cond.op == ">=") return dval >= dcond;
        if (cond.op == "<=") return dval <= dcond;
    } catch (...) {
        if (cond.op == ">") return val > cond.value;
        if (cond.op == "<") return val < cond.value;
        if (cond.op == ">=") return val >= cond.value;
        if (cond.op == "<=") return val <= cond.value;
    }

    return false;
}

// Evaluate a WhereExpr tree against a row
inline bool evaluate_where(const Row& row, const WhereExpr& expr) {
    switch (expr.type) {
        case WhereExpr::Type::CONDITION:
            // Skip SIMILAR conditions — they're handled separately
            if (expr.condition.op == "SIMILAR") return true;
            return evaluate_condition(row, expr.condition);
        case WhereExpr::Type::AND:
            for (const auto& child : expr.children) {
                if (!evaluate_where(row, child)) return false;
            }
            return true;
        case WhereExpr::Type::OR:
            for (const auto& child : expr.children) {
                if (evaluate_where(row, child)) return true;
            }
            return false;
        case WhereExpr::Type::NOT:
            return !evaluate_where(row, expr.children[0]);
    }
    return false;
}

class Table {
    private:
        std::string name;
        std::vector<ColumnDef> schema;

        // Vector index — only created if table has a VECTOR column
        std::unique_ptr<HybridDB<EuclidDistance>> index;
        int vector_dims = 0;
        std::string vector_column;  // name of the VECTOR column
        bool index_trained = false;

        // Metadata filtering
        BitmapFilter filter;

        // Buffered vectors — accumulated during INSERT, flushed on first SIMILAR query
        std::vector<std::pair<size_t, std::vector<float>>> vector_buffer;

        // Row storage — each row is a map of column_name → optional<string> value
        // The vector column is NOT stored here (it's in HybridDB)
        std::vector<Row> rows;
        std::vector<bool> row_alive;  // soft delete flag
        size_t next_id = 0;

        // Constraint tracking
        std::unordered_set<std::string> pk_values;  // primary key uniqueness
        std::unordered_map<std::string, std::unordered_set<std::string>> unique_values; // col → values
        std::unordered_map<std::string, int> auto_increment_counters; // col → next value

        // B-tree indexes: index_name → BTreeIndex
        std::unordered_map<std::string, BTreeIndex> indexes;

        // Find the primary key column index (-1 if none)
        int pk_column_index() const {
            for (size_t i = 0; i < schema.size(); i++) {
                if (schema[i].primary_key) return (int)i;
            }
            return -1;
        }

    public:
        Table() = default;

        Table(const std::string& name, const std::vector<ColumnDef>& schema)
            : name(name), schema(schema) {
            // Initialize auto-increment counters
            for (const auto& col : schema) {
                if (col.auto_increment) {
                    auto_increment_counters[col.name] = 1;
                }
            }

            // Find the VECTOR column if one exists
            for (const auto& col : schema) {
                if (col.type == "VECTOR") {
                    vector_column = col.name;
                    vector_dims = col.vector_dims;
                    // k=50 clusters, nprobe=3 — reasonable defaults
                    index = std::make_unique<HybridDB<EuclidDistance>>(50, vector_dims, 3);
                    break;
                }
            }
        }

        const std::string& get_name() const { return name; }
        const std::vector<ColumnDef>& get_schema() const { return schema; }
        bool has_vector_column() const { return index != nullptr; }

        // Table is move-only (unique_ptr can't be copied)
        Table(Table&&) = default;
        Table& operator=(Table&&) = default;
        Table(const Table&) = delete;
        Table& operator=(const Table&) = delete;

        // Parse a vector literal string "[0.1,0.2,0.3]" into a vector of floats
        static std::vector<float> parse_vector_literal(const std::string& str) {
            std::vector<float> result;
            // Strip [ and ]
            std::string inner = str.substr(1, str.size() - 2);
            std::stringstream ss(inner);
            std::string token;
            while (std::getline(ss, token, ',')) {
                result.push_back(std::stof(token));
            }
            return result;
        }

        // INSERT — add a row to the table
        // values: parallel to schema columns. "__NULL__" means NULL, "__DEFAULT__" means use default.
        void insert_row(std::vector<std::optional<std::string>> values) {
            if (values.size() != schema.size()) {
                throw std::runtime_error("Value count doesn't match column count");
            }

            // Auto-increment: replace NULL/DEFAULT with next counter value
            for (size_t i = 0; i < schema.size(); i++) {
                if (schema[i].auto_increment && auto_increment_counters.count(schema[i].name)) {
                    if (!values[i].has_value() || values[i].value() == "__NULL__" || values[i].value() == "__DEFAULT__") {
                        values[i] = std::to_string(auto_increment_counters[schema[i].name]);
                        auto_increment_counters[schema[i].name]++;
                    } else {
                        // If an explicit value is provided, update counter to stay ahead
                        try {
                            int v = std::stoi(values[i].value());
                            if (v >= auto_increment_counters[schema[i].name]) {
                                auto_increment_counters[schema[i].name] = v + 1;
                            }
                        } catch (...) {}
                    }
                }
            }

            Row row;
            size_t id = next_id++;
            filter.resize(next_id);  // resize BEFORE setting bits

            for (size_t i = 0; i < schema.size(); i++) {
                const auto& col_def = schema[i];

                if (col_def.type == "VECTOR") {
                    if (values[i].has_value()) {
                        std::vector<float> vec = parse_vector_literal(values[i].value());
                        vector_buffer.push_back({id, vec});
                    }
                    continue;
                }

                std::optional<std::string> val = values[i];

                // Type validation
                if (val.has_value() && val.value() != "__NULL__" && val.value() != "__DEFAULT__") {
                    if (col_def.type == "INT") {
                        try { std::stoi(val.value()); }
                        catch (...) { throw std::runtime_error("Error: invalid INT value '" + val.value() + "' for column '" + col_def.name + "'"); }
                    } else if (col_def.type == "FLOAT") {
                        try { std::stof(val.value()); }
                        catch (...) { throw std::runtime_error("Error: invalid FLOAT value '" + val.value() + "' for column '" + col_def.name + "'"); }
                    } else if (col_def.type == "BOOLEAN") {
                        std::string upper = val.value();
                        for (char& c : upper) c = std::toupper(c);
                        if (upper != "TRUE" && upper != "FALSE" && upper != "1" && upper != "0") {
                            throw std::runtime_error("Error: invalid BOOLEAN value '" + val.value() + "' for column '" + col_def.name + "'");
                        }
                    } else if (col_def.type == "DATE") {
                        const std::string& dv = val.value();
                        if (dv.size() != 10 || dv[4] != '-' || dv[7] != '-') {
                            throw std::runtime_error("Error: invalid DATE value '" + dv + "' for column '" + col_def.name + "' (expected YYYY-MM-DD)");
                        }
                    } else if (col_def.type == "TIMESTAMP") {
                        const std::string& tv = val.value();
                        if (tv.size() != 19 || tv[4] != '-' || tv[7] != '-' || tv[10] != ' ' || tv[13] != ':' || tv[16] != ':') {
                            throw std::runtime_error("Error: invalid TIMESTAMP value '" + tv + "' for column '" + col_def.name + "' (expected YYYY-MM-DD HH:MM:SS)");
                        }
                    } else if (col_def.type == "VARCHAR") {
                        if (col_def.varchar_max_len > 0 && (int)val.value().size() > col_def.varchar_max_len) {
                            throw std::runtime_error("Error: value exceeds VARCHAR(" + std::to_string(col_def.varchar_max_len) + ") limit for column '" + col_def.name + "'");
                        }
                    }
                }

                // Handle NULL
                if (!val.has_value() || val.value() == "__NULL__") {
                    // NOT NULL constraint check
                    if (col_def.not_null && !col_def.has_default) {
                        throw std::runtime_error("Error: column '" + col_def.name + "' cannot be NULL");
                    }
                    if (col_def.has_default) {
                        if (col_def.default_value == "__NULL__") {
                            row[col_def.name] = std::nullopt;
                        } else {
                            row[col_def.name] = col_def.default_value;
                            filter.set(col_def.name, col_def.default_value, id);
                        }
                    } else {
                        row[col_def.name] = std::nullopt;
                    }
                    continue;
                }

                // Handle DEFAULT keyword
                if (val.value() == "__DEFAULT__") {
                    if (col_def.has_default) {
                        if (col_def.default_value == "__NULL__") {
                            row[col_def.name] = std::nullopt;
                        } else {
                            row[col_def.name] = col_def.default_value;
                            filter.set(col_def.name, col_def.default_value, id);
                        }
                    } else {
                        row[col_def.name] = std::nullopt;
                    }
                    continue;
                }

                // Primary key uniqueness check
                if (col_def.primary_key) {
                    if (pk_values.count(val.value())) {
                        next_id--; // rollback ID
                        throw std::runtime_error("Error: duplicate primary key value '" + val.value() + "'");
                    }
                    pk_values.insert(val.value());
                }

                // Unique constraint check
                if (col_def.unique) {
                    if (unique_values[col_def.name].count(val.value())) {
                        next_id--;
                        throw std::runtime_error("Error: duplicate value '" + val.value() + "' violates UNIQUE constraint on column '" + col_def.name + "'");
                    }
                    unique_values[col_def.name].insert(val.value());
                }

                // NOT NULL constraint check
                if (col_def.not_null && !val.has_value()) {
                    next_id--;
                    throw std::runtime_error("Error: column '" + col_def.name + "' cannot be NULL");
                }

                row[col_def.name] = val.value();
                filter.set(col_def.name, val.value(), id);
            }

            // CHECK constraint enforcement
            for (size_t i = 0; i < schema.size(); i++) {
                if (schema[i].check_expr.empty()) continue;
                auto val_it = row.find(schema[i].name);
                if (!val_it->second.has_value()) continue; // NULL passes CHECK

                // Parse check expression: "col op value " (trailing space from parser)
                std::string check = schema[i].check_expr;
                // Trim trailing whitespace
                while (!check.empty() && std::isspace(check.back())) check.pop_back();

                // Tokenize the check expression
                std::istringstream iss(check);
                std::string check_col, check_op, check_val;
                iss >> check_col >> check_op >> check_val;

                if (!check_col.empty() && !check_op.empty() && !check_val.empty()) {
                    WhereCondition wc;
                    wc.column = check_col;
                    wc.op = check_op;
                    wc.value = check_val;
                    if (!evaluate_condition(row, wc)) {
                        next_id--;
                        throw std::runtime_error("Error: CHECK constraint failed for column '" + schema[i].name + "'");
                    }
                }
            }

            rows.push_back(row);
            row_alive.push_back(true);

            // Maintain B-tree indexes
            for (auto& [idx_name, idx] : indexes) {
                auto col_it = row.find(idx.get_column());
                if (col_it != row.end() && col_it->second.has_value()) {
                    idx.insert(rows.size() - 1, col_it->second.value());
                }
            }
        }

        // Convenience overload that takes plain strings (backward compatibility)
        void insert_row(const std::vector<std::string>& values) {
            std::vector<std::optional<std::string>> opt_values;
            for (const auto& v : values) {
                opt_values.push_back(v);
            }
            insert_row(opt_values);
        }

        // Build the vector index from buffered vectors
        // Called lazily on the first SIMILAR query
        void build_index() {
            if (!index || index_trained || vector_buffer.empty()) return;

            // Flatten buffered vectors into contiguous array for training
            int n = vector_buffer.size();
            std::vector<float> flat(n * vector_dims);
            for (int i = 0; i < n; i++) {
                std::copy(vector_buffer[i].second.begin(),
                          vector_buffer[i].second.end(),
                          flat.begin() + i * vector_dims);
            }

            // Adjust cluster count if we have fewer vectors than clusters
            int num_clusters = std::min(50, n);
            index = std::make_unique<HybridDB<EuclidDistance>>(num_clusters, vector_dims, 3);

            // Train centroids
            index->train(flat.data(), n);

            // Insert all buffered vectors
            for (const auto& [id, vec] : vector_buffer) {
                index->insert(id, vec);
            }

            vector_buffer.clear();
            index_trained = true;
        }

        // Convert internal Row (optional<string>) to external string map for results
        static std::unordered_map<std::string, std::string> row_to_string_map(const Row& row) {
            std::unordered_map<std::string, std::string> result;
            for (const auto& [k, v] : row) {
                if (v.has_value()) {
                    result[k] = v.value();
                }
                // NULL values are omitted — the caller checks for missing keys
            }
            return result;
        }

        // SELECT — query the table
        // Returns matching rows as maps of column_name → value
        std::vector<Row> select_rows(
            const std::vector<std::string>& columns,
            const std::optional<WhereExpr>& where_expr,
            const std::vector<float>& similar_vec,
            bool has_similar,
            int limit
        ) {
            std::vector<Row> results;

            if (has_similar && index) {
                // Build index lazily if not yet trained
                build_index();

                // For vector search, we don't use bitmap filtering with the new WhereExpr
                // (bitmap filter only works with simple equality conditions)
                int search_limit = (limit > 0) ? limit : 10;
                std::vector<match> matches = index->query(similar_vec, search_limit);

                // Convert matches to row maps
                for (const auto& m : matches) {
                    size_t id = m.id;
                    if (id < rows.size() && row_alive[id]) {
                        Row row = rows[id];
                        row["_id"] = std::to_string(id);
                        row["_distance"] = std::to_string(m.distance);

                        // Apply WHERE filter if present
                        if (where_expr.has_value() && !evaluate_where(row, where_expr.value())) {
                            continue;
                        }

                        // Filter columns if not SELECT *
                        if (columns.size() == 1 && columns[0] == "*") {
                            results.push_back(row);
                        } else {
                            Row filtered_row;
                            for (const auto& col : columns) {
                                auto it = row.find(col);
                                if (it != row.end()) filtered_row[col] = it->second;
                            }
                            filtered_row["_distance"] = std::to_string(m.distance);
                            results.push_back(filtered_row);
                        }
                    }
                }
            } else {
                // Metadata-only query — scan rows
                for (size_t i = 0; i < rows.size(); i++) {
                    if (!row_alive[i]) continue;

                    // Add _id for internal use
                    Row row = rows[i];
                    row["_id"] = std::to_string(i);

                    // Check WHERE conditions
                    if (where_expr.has_value() && !evaluate_where(row, where_expr.value())) {
                        continue;
                    }

                    if (columns.size() == 1 && columns[0] == "*") {
                        results.push_back(row);
                    } else {
                        Row filtered_row;
                        for (const auto& col : columns) {
                            auto it = row.find(col);
                            if (it != row.end()) filtered_row[col] = it->second;
                        }
                        results.push_back(filtered_row);
                    }

                    if (limit > 0 && (int)results.size() >= limit) break;
                }
            }

            return results;
        }

        // DELETE — soft delete rows matching conditions
        int delete_rows(const std::optional<WhereExpr>& where_expr) {
            int deleted = 0;
            for (size_t i = 0; i < rows.size(); i++) {
                if (!row_alive[i]) continue;

                // If no WHERE, delete all rows
                if (!where_expr.has_value() || evaluate_where(rows[i], where_expr.value())) {
                    // Remove from PK tracking
                    for (const auto& col_def : schema) {
                        if (col_def.primary_key) {
                            auto it = rows[i].find(col_def.name);
                            if (it != rows[i].end() && it->second.has_value()) {
                                pk_values.erase(it->second.value());
                            }
                        }
                        if (col_def.unique) {
                            auto it = rows[i].find(col_def.name);
                            if (it != rows[i].end() && it->second.has_value()) {
                                unique_values[col_def.name].erase(it->second.value());
                            }
                        }
                    }
                    // Remove from B-tree indexes
                    for (auto& [idx_name, idx] : indexes) {
                        auto col_it = rows[i].find(idx.get_column());
                        if (col_it != rows[i].end() && col_it->second.has_value()) {
                            idx.remove(i, col_it->second.value());
                        }
                    }
                    row_alive[i] = false;
                    deleted++;
                }
            }
            return deleted;
        }

        // UPDATE — modify rows matching conditions
        int update_rows(const std::vector<SetClause>& set_clauses,
                        const std::optional<WhereExpr>& where_expr) {
            int updated = 0;
            for (size_t i = 0; i < rows.size(); i++) {
                if (!row_alive[i]) continue;

                if (!where_expr.has_value() || evaluate_where(rows[i], where_expr.value())) {
                    // --- Validate all constraints BEFORE writing any values ---
                    for (const auto& sc : set_clauses) {
                        // Find column definition
                        const ColumnDef* col_def = nullptr;
                        for (const auto& cd : schema) {
                            if (cd.name == sc.column) { col_def = &cd; break; }
                        }
                        if (!col_def) continue;

                        // NOT NULL check
                        if (sc.value == "__NULL__") {
                            if (col_def->not_null || col_def->primary_key) {
                                throw std::runtime_error("Error: column '" + sc.column + "' cannot be NULL");
                            }
                        } else {
                            // Type validation
                            if (col_def->type == "INT") {
                                try { std::stoi(sc.value); }
                                catch (...) { throw std::runtime_error("Error: invalid INT value '" + sc.value + "' for column '" + col_def->name + "'"); }
                            } else if (col_def->type == "FLOAT") {
                                try { std::stof(sc.value); }
                                catch (...) { throw std::runtime_error("Error: invalid FLOAT value '" + sc.value + "' for column '" + col_def->name + "'"); }
                            } else if (col_def->type == "BOOLEAN") {
                                std::string upper = sc.value;
                                for (char& c : upper) c = std::toupper(c);
                                if (upper != "TRUE" && upper != "FALSE" && upper != "1" && upper != "0") {
                                    throw std::runtime_error("Error: invalid BOOLEAN value '" + sc.value + "' for column '" + col_def->name + "'");
                                }
                            } else if (col_def->type == "DATE") {
                                if (sc.value.size() != 10 || sc.value[4] != '-' || sc.value[7] != '-') {
                                    throw std::runtime_error("Error: invalid DATE value '" + sc.value + "' for column '" + col_def->name + "' (expected YYYY-MM-DD)");
                                }
                            } else if (col_def->type == "TIMESTAMP") {
                                if (sc.value.size() != 19 || sc.value[4] != '-' || sc.value[7] != '-' || sc.value[10] != ' ' || sc.value[13] != ':' || sc.value[16] != ':') {
                                    throw std::runtime_error("Error: invalid TIMESTAMP value '" + sc.value + "' for column '" + col_def->name + "' (expected YYYY-MM-DD HH:MM:SS)");
                                }
                            } else if (col_def->type == "VARCHAR") {
                                if (col_def->varchar_max_len > 0 && (int)sc.value.size() > col_def->varchar_max_len) {
                                    throw std::runtime_error("Error: value exceeds VARCHAR(" + std::to_string(col_def->varchar_max_len) + ") limit for column '" + col_def->name + "'");
                                }
                            }

                            // PRIMARY KEY uniqueness check
                            if (col_def->primary_key) {
                                // Get old value for this row
                                auto old_it = rows[i].find(sc.column);
                                std::string old_val = (old_it != rows[i].end() && old_it->second.has_value()) ? old_it->second.value() : "";
                                // Only check if the value is actually changing
                                if (sc.value != old_val && pk_values.count(sc.value)) {
                                    throw std::runtime_error("Error: duplicate primary key value '" + sc.value + "'");
                                }
                            }

                            // UNIQUE constraint check
                            if (col_def->unique) {
                                auto old_it = rows[i].find(sc.column);
                                std::string old_val = (old_it != rows[i].end() && old_it->second.has_value()) ? old_it->second.value() : "";
                                if (sc.value != old_val && unique_values[col_def->name].count(sc.value)) {
                                    throw std::runtime_error("Error: duplicate value '" + sc.value + "' violates UNIQUE constraint on column '" + col_def->name + "'");
                                }
                            }
                        }
                    }

                    // --- CHECK constraint validation (build a preview row) ---
                    Row preview_row = rows[i];
                    for (const auto& sc : set_clauses) {
                        if (sc.value == "__NULL__") {
                            preview_row[sc.column] = std::nullopt;
                        } else {
                            preview_row[sc.column] = sc.value;
                        }
                    }
                    for (const auto& cd : schema) {
                        if (cd.check_expr.empty()) continue;
                        auto val_it = preview_row.find(cd.name);
                        if (!val_it->second.has_value()) continue; // NULL passes CHECK

                        std::string check = cd.check_expr;
                        while (!check.empty() && std::isspace(check.back())) check.pop_back();

                        std::istringstream iss(check);
                        std::string check_col, check_op, check_val;
                        iss >> check_col >> check_op >> check_val;

                        if (!check_col.empty() && !check_op.empty() && !check_val.empty()) {
                            WhereCondition wc;
                            wc.column = check_col;
                            wc.op = check_op;
                            wc.value = check_val;
                            if (!evaluate_condition(preview_row, wc)) {
                                throw std::runtime_error("Error: CHECK constraint failed for column '" + cd.name + "'");
                            }
                        }
                    }

                    // --- All validations passed — now apply changes ---
                    for (const auto& sc : set_clauses) {
                        const ColumnDef* col_def = nullptr;
                        for (const auto& cd : schema) {
                            if (cd.name == sc.column) { col_def = &cd; break; }
                        }

                        // Get old value before updating
                        auto old_it = rows[i].find(sc.column);
                        std::string old_val = (old_it != rows[i].end() && old_it->second.has_value()) ? old_it->second.value() : "";
                        bool had_old_value = (old_it != rows[i].end() && old_it->second.has_value());

                        // Update PK tracking
                        if (col_def && col_def->primary_key) {
                            if (had_old_value) pk_values.erase(old_val);
                            if (sc.value != "__NULL__") pk_values.insert(sc.value);
                        }

                        // Update UNIQUE tracking
                        if (col_def && col_def->unique) {
                            if (had_old_value) unique_values[col_def->name].erase(old_val);
                            if (sc.value != "__NULL__") unique_values[col_def->name].insert(sc.value);
                        }

                        // Update B-tree indexes
                        for (auto& [idx_name, idx] : indexes) {
                            if (idx.get_column() == sc.column) {
                                if (had_old_value) idx.remove(i, old_val);
                                if (sc.value != "__NULL__") idx.insert(i, sc.value);
                            }
                        }

                        // Write the value
                        if (sc.value == "__NULL__") {
                            rows[i][sc.column] = std::nullopt;
                        } else {
                            rows[i][sc.column] = sc.value;
                            filter.set(sc.column, sc.value, i);
                        }
                    }
                    updated++;
                }
            }
            return updated;
        }

        // ALTER TABLE — add a column
        void alter_add_column(const ColumnDef& col) {
            schema.push_back(col);
            // Add nullopt for existing rows
            for (size_t i = 0; i < rows.size(); i++) {
                if (row_alive[i]) {
                    if (col.has_default && col.default_value != "__NULL__") {
                        rows[i][col.name] = col.default_value;
                    } else {
                        rows[i][col.name] = std::nullopt;
                    }
                }
            }
        }

        // ALTER TABLE — drop a column
        void alter_drop_column(const std::string& col_name) {
            // Remove from schema
            schema.erase(
                std::remove_if(schema.begin(), schema.end(),
                    [&](const ColumnDef& c) { return c.name == col_name; }),
                schema.end()
            );
            // Remove from all rows
            for (auto& row : rows) {
                row.erase(col_name);
            }
            // Remove from unique tracking
            unique_values.erase(col_name);
            // Drop any indexes on this column
            for (auto it = indexes.begin(); it != indexes.end(); ) {
                if (it->second.get_column() == col_name) {
                    it = indexes.erase(it);
                } else {
                    ++it;
                }
            }
        }

        // Check if a value exists in a column (for FK validation)
        bool has_value_in_column(const std::string& col_name, const std::string& value) const {
            for (size_t i = 0; i < rows.size(); i++) {
                if (!row_alive[i]) continue;
                auto it = rows[i].find(col_name);
                if (it != rows[i].end() && it->second.has_value() && it->second.value() == value) {
                    return true;
                }
            }
            return false;
        }

        // Check if any row references a value in a column (for FK restrict on delete)
        bool has_reference_to(const std::string& col_name, const std::string& value) const {
            for (size_t i = 0; i < rows.size(); i++) {
                if (!row_alive[i]) continue;
                auto it = rows[i].find(col_name);
                if (it != rows[i].end() && it->second.has_value() && it->second.value() == value) {
                    return true;
                }
            }
            return false;
        }

        // --- B-tree index management ---

        void create_index(const std::string& name, const std::string& col, const std::string& col_type) {
            if (indexes.count(name)) {
                throw std::runtime_error("index '" + name + "' already exists on table '" + this->name + "'");
            }
            // Verify column exists
            bool found = false;
            for (const auto& c : schema) {
                if (c.name == col) { found = true; break; }
            }
            if (!found) {
                throw std::runtime_error("column '" + col + "' does not exist in table '" + this->name + "'");
            }

            BTreeIndex idx(name, col, col_type);
            // Populate from existing rows
            for (size_t i = 0; i < rows.size(); i++) {
                if (!row_alive[i]) continue;
                auto it = rows[i].find(col);
                if (it != rows[i].end() && it->second.has_value()) {
                    idx.insert(i, it->second.value());
                }
            }
            indexes.emplace(name, std::move(idx));
        }

        void drop_index(const std::string& name) {
            auto it = indexes.find(name);
            if (it == indexes.end()) {
                throw std::runtime_error("index '" + name + "' does not exist on table '" + this->name + "'");
            }
            indexes.erase(it);
        }

        const std::unordered_map<std::string, BTreeIndex>& get_indexes() const {
            return indexes;
        }

        BTreeIndex* find_index_for_column(const std::string& col) {
            for (auto& [name, idx] : indexes) {
                if (idx.get_column() == col) return &idx;
            }
            return nullptr;
        }

        // Select rows by candidate row IDs (from index lookup) with optional WHERE filtering
        std::vector<Row> select_rows_with_candidates(
            const std::vector<std::string>& columns,
            const std::optional<WhereExpr>& where_expr,
            const std::vector<size_t>& candidates,
            int limit
        ) {
            std::vector<Row> results;

            for (size_t id : candidates) {
                if (id >= rows.size() || !row_alive[id]) continue;

                Row row = rows[id];
                row["_id"] = std::to_string(id);

                if (where_expr.has_value() && !evaluate_where(row, where_expr.value())) {
                    continue;
                }

                if (columns.size() == 1 && columns[0] == "*") {
                    results.push_back(row);
                } else {
                    Row filtered_row;
                    for (const auto& col : columns) {
                        auto it = row.find(col);
                        if (it != row.end()) filtered_row[col] = it->second;
                    }
                    results.push_back(filtered_row);
                }

                if (limit > 0 && (int)results.size() >= limit) break;
            }

            return results;
        }

        // Get a row by its internal ID (for index-ordered iteration)
        const Row* get_row(size_t id) const {
            if (id < rows.size() && row_alive[id]) return &rows[id];
            return nullptr;
        }

        bool is_row_alive(size_t id) const {
            return id < rows.size() && row_alive[id];
        }

        // --- Undo methods for transaction rollback (Phase 26) ---

        // Returns the row index of the last inserted row
        size_t last_insert_id() const {
            return next_id - 1;
        }

        // Undo an INSERT: mark row dead, remove from pk/unique/index tracking
        void undo_insert(size_t row_index) {
            if (row_index >= rows.size() || !row_alive[row_index]) return;

            const Row& row = rows[row_index];

            // Remove from PK tracking
            for (const auto& col_def : schema) {
                if (col_def.primary_key) {
                    auto it = row.find(col_def.name);
                    if (it != row.end() && it->second.has_value()) {
                        pk_values.erase(it->second.value());
                    }
                }
                if (col_def.unique) {
                    auto it = row.find(col_def.name);
                    if (it != row.end() && it->second.has_value()) {
                        unique_values[col_def.name].erase(it->second.value());
                    }
                }
            }

            // Remove from B-tree indexes
            for (auto& [idx_name, idx] : indexes) {
                auto col_it = row.find(idx.get_column());
                if (col_it != row.end() && col_it->second.has_value()) {
                    idx.remove(row_index, col_it->second.value());
                }
            }

            row_alive[row_index] = false;
        }

        // Undo a DELETE: mark row alive, restore pk/unique/index tracking
        void undo_delete(size_t row_index, const std::string& pk_value,
                         const std::unordered_map<std::string, std::string>& unique_vals_removed) {
            if (row_index >= rows.size()) return;

            row_alive[row_index] = true;

            // Restore PK value
            if (!pk_value.empty()) {
                pk_values.insert(pk_value);
            }

            // Restore unique values
            for (const auto& [col, val] : unique_vals_removed) {
                unique_values[col].insert(val);
            }

            // Restore B-tree indexes
            const Row& row = rows[row_index];
            for (auto& [idx_name, idx] : indexes) {
                auto col_it = row.find(idx.get_column());
                if (col_it != row.end() && col_it->second.has_value()) {
                    idx.insert(row_index, col_it->second.value());
                }
            }
        }

        // Undo an UPDATE: restore old column values, swap pk/unique tracking, update indexes
        void undo_update(size_t row_index,
                         const std::unordered_map<std::string, std::optional<std::string>>& old_values,
                         const std::string& old_pk, const std::string& new_pk,
                         const std::unordered_map<std::string, std::pair<std::string, std::string>>& old_new_unique) {
            if (row_index >= rows.size() || !row_alive[row_index]) return;

            // Swap PK tracking
            if (!new_pk.empty()) pk_values.erase(new_pk);
            if (!old_pk.empty()) pk_values.insert(old_pk);

            // Swap unique tracking
            for (const auto& [col, pair] : old_new_unique) {
                if (!pair.second.empty()) unique_values[col].erase(pair.second);
                if (!pair.first.empty()) unique_values[col].insert(pair.first);
            }

            // Update B-tree indexes: remove new values, insert old values
            for (const auto& [col, old_val] : old_values) {
                for (auto& [idx_name, idx] : indexes) {
                    if (idx.get_column() == col) {
                        // Remove current (new) value
                        auto cur_it = rows[row_index].find(col);
                        if (cur_it != rows[row_index].end() && cur_it->second.has_value()) {
                            idx.remove(row_index, cur_it->second.value());
                        }
                        // Insert old value
                        if (old_val.has_value()) {
                            idx.insert(row_index, old_val.value());
                        }
                    }
                }
            }

            // Restore old column values
            for (const auto& [col, val] : old_values) {
                rows[row_index][col] = val;
            }
        }

        // Remove the last column from the schema (undo ALTER ADD COLUMN)
        void undo_alter_add_column(const std::string& col_name) {
            alter_drop_column(col_name);
        }
};

#endif
