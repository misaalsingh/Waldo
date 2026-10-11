#ifndef EXECUTOR_H
#define EXECUTOR_H
#include <string>
#include <unordered_map>
#include <unordered_set>
#include <map>
#include <iostream>
#include <algorithm>
#include <numeric>
#include <cmath>
#include <optional>
#include <sstream>
#include "lexer.h"
#include "parser.h"
#include "table.h"

// Undo types for transaction rollback
enum class UndoType {
    INSERT_UNDO,
    DELETE_UNDO,
    UPDATE_UNDO,
    CREATE_TABLE_UNDO,
    DROP_TABLE_UNDO,
    CREATE_VIEW_UNDO,
    DROP_VIEW_UNDO,
    TRUNCATE_UNDO,
    ALTER_ADD_UNDO,
    CREATE_INDEX_UNDO,
    DROP_INDEX_UNDO
};

// Undo log entry — captures enough state to reverse a single mutation
struct UndoEntry {
    UndoType type;
    std::string table_name;

    // INSERT_UNDO: row index to un-insert
    size_t row_index = 0;

    // DELETE_UNDO: row index + captured state to restore
    std::string pk_value;
    std::unordered_map<std::string, std::string> unique_vals_removed;

    // UPDATE_UNDO: row index + old column values + old/new pk/unique
    std::unordered_map<std::string, std::optional<std::string>> old_values;
    std::string old_pk;
    std::string new_pk;
    std::unordered_map<std::string, std::pair<std::string, std::string>> old_new_unique;

    // DROP_TABLE_UNDO / TRUNCATE_UNDO: stash the entire table
    std::unique_ptr<Table> stashed_table;

    // VIEW: stash view name + select statement
    std::string view_name;
    std::unique_ptr<SelectStatement> stashed_view;

    // ALTER_ADD_UNDO: column name to remove
    std::string column_name;

    // INDEX: index info for recreating
    std::string index_name;
    std::string index_column;
    std::string index_col_type;

    // Move-only (because of unique_ptr members)
    UndoEntry() = default;
    UndoEntry(UndoEntry&&) = default;
    UndoEntry& operator=(UndoEntry&&) = default;
    UndoEntry(const UndoEntry&) = delete;
    UndoEntry& operator=(const UndoEntry&) = delete;
};

class Executor {
    private:
        // The database catalog — table_name → Table
        std::unordered_map<std::string, Table> tables;

        // View catalog — view_name → stored SelectStatement
        std::unordered_map<std::string, SelectStatement> views;

        // Transaction state (Phase 26)
        bool in_transaction = false;
        std::vector<UndoEntry> undo_log;

    public:
        // Main entry point — takes raw SQL, lexes, parses, executes
        std::string execute(const std::string& sql) {
            try {
                Lexer lexer(sql);
                std::vector<Token> tokens = lexer.tokenize();
                Parser parser(tokens);

                std::string stmt_type = parser.get_statement_type();

                if (stmt_type == "CREATE") {
                    if (parser.peek_next_keyword() == "VIEW") {
                        return execute_create_view(parser.create_view());
                    }
                    if (parser.peek_next_keyword() == "INDEX") {
                        return execute_create_index(parser.create_index());
                    }
                    return execute_create(parser.create());
                } else if (stmt_type == "INSERT") {
                    return execute_insert(parser.insert());
                } else if (stmt_type == "SELECT") {
                    auto sel = parser.select();
                    if (parser.has_set_op()) {
                        return execute_compound(parser.compound(std::move(sel)));
                    }
                    return execute_select(sel);
                } else if (stmt_type == "DELETE") {
                    return execute_delete(parser.del());
                } else if (stmt_type == "UPDATE") {
                    return execute_update(parser.update());
                } else if (stmt_type == "DROP") {
                    if (parser.peek_next_keyword() == "VIEW") {
                        return execute_drop_view(parser.drop_view());
                    }
                    if (parser.peek_next_keyword() == "INDEX") {
                        return execute_drop_index(parser.drop_index());
                    }
                    return execute_drop(parser.drop());
                } else if (stmt_type == "SHOW") {
                    if (parser.peek_next_keyword() == "INDEXES") {
                        return execute_show_indexes(parser.show_indexes());
                    }
                    return execute_show(parser.show());
                } else if (stmt_type == "DESCRIBE") {
                    return execute_describe(parser.describe());
                } else if (stmt_type == "ALTER") {
                    return execute_alter(parser.alter());
                } else if (stmt_type == "TRUNCATE") {
                    return execute_truncate(parser.truncate());
                } else if (stmt_type == "BEGIN") {
                    parser.begin();
                    return execute_begin();
                } else if (stmt_type == "COMMIT") {
                    parser.commit();
                    return execute_commit();
                } else if (stmt_type == "ROLLBACK") {
                    parser.rollback();
                    return execute_rollback();
                } else {
                    return "Error: unknown statement type '" + stmt_type + "'";
                }
            } catch (const std::exception& e) {
                return std::string("Error: ") + e.what();
            }
        }

    private:
        // Helper: get string value from optional, returns "NULL" for nullopt
        static std::string opt_to_string(const std::optional<std::string>& v) {
            return v.has_value() ? v.value() : "NULL";
        }

        // Helper: check if a table name refers to an INFORMATION_SCHEMA virtual table
        bool is_information_schema(const std::string& name) const {
            std::string upper = name;
            std::transform(upper.begin(), upper.end(), upper.begin(), ::toupper);
            return upper == "INFORMATION_SCHEMA.TABLES" || upper == "INFORMATION_SCHEMA.COLUMNS";
        }

        // Helper: generate virtual rows for INFORMATION_SCHEMA tables
        std::vector<Row> generate_information_schema_rows(const std::string& name) const {
            std::string upper = name;
            std::transform(upper.begin(), upper.end(), upper.begin(), ::toupper);

            std::vector<Row> rows;

            if (upper == "INFORMATION_SCHEMA.TABLES") {
                // One row per real table
                for (const auto& [tbl_name, tbl] : tables) {
                    Row row;
                    row["TABLE_CATALOG"] = "waldo";
                    row["TABLE_SCHEMA"] = "public";
                    row["TABLE_NAME"] = tbl_name;
                    row["TABLE_TYPE"] = "BASE TABLE";
                    rows.push_back(std::move(row));
                }
                // One row per view
                for (const auto& [view_name, view_sel] : views) {
                    Row row;
                    row["TABLE_CATALOG"] = "waldo";
                    row["TABLE_SCHEMA"] = "public";
                    row["TABLE_NAME"] = view_name;
                    row["TABLE_TYPE"] = "VIEW";
                    rows.push_back(std::move(row));
                }
                // Sort by table name for deterministic output
                std::sort(rows.begin(), rows.end(), [](const Row& a, const Row& b) {
                    return a.at("TABLE_NAME").value_or("") < b.at("TABLE_NAME").value_or("");
                });
            } else if (upper == "INFORMATION_SCHEMA.COLUMNS") {
                for (const auto& [tbl_name, tbl] : tables) {
                    const auto& schema = tbl.get_schema();
                    for (size_t i = 0; i < schema.size(); ++i) {
                        const auto& col = schema[i];
                        if (col.type == "VECTOR") continue; // skip internal vector columns

                        Row row;
                        row["TABLE_CATALOG"] = "waldo";
                        row["TABLE_SCHEMA"] = "public";
                        row["TABLE_NAME"] = tbl_name;
                        row["COLUMN_NAME"] = col.name;
                        row["ORDINAL_POSITION"] = std::to_string(i + 1);
                        row["COLUMN_DEFAULT"] = col.has_default ? std::optional<std::string>(col.default_value) : std::nullopt;
                        row["IS_NULLABLE"] = col.not_null ? "NO" : "YES";
                        row["DATA_TYPE"] = col.type;
                        row["CHARACTER_MAXIMUM_LENGTH"] = col.varchar_max_len > 0
                            ? std::optional<std::string>(std::to_string(col.varchar_max_len))
                            : std::nullopt;
                        rows.push_back(std::move(row));
                    }
                }
                // Sort by table name, then ordinal position
                std::sort(rows.begin(), rows.end(), [](const Row& a, const Row& b) {
                    auto ta = a.at("TABLE_NAME").value_or("");
                    auto tb = b.at("TABLE_NAME").value_or("");
                    if (ta != tb) return ta < tb;
                    return std::stoi(a.at("ORDINAL_POSITION").value_or("0")) <
                           std::stoi(b.at("ORDINAL_POSITION").value_or("0"));
                });
            }

            return rows;
        }

        std::string execute_create(const CreateTableStatement& stmt) {
            if (tables.count(stmt.table_name)) {
                return "Error: table '" + stmt.table_name + "' already exists";
            }
            if (views.count(stmt.table_name)) {
                return "Error: a view named '" + stmt.table_name + "' already exists";
            }

            tables.emplace(stmt.table_name, Table(stmt.table_name, stmt.columns));

            if (in_transaction) {
                UndoEntry undo;
                undo.type = UndoType::CREATE_TABLE_UNDO;
                undo.table_name = stmt.table_name;
                undo_log.push_back(std::move(undo));
            }

            std::string result = "Created table '" + stmt.table_name + "' (";
            for (size_t i = 0; i < stmt.columns.size(); i++) {
                if (i > 0) result += ", ";
                result += stmt.columns[i].name + " " + stmt.columns[i].type;
                if (stmt.columns[i].type == "VECTOR") {
                    result += "(" + std::to_string(stmt.columns[i].vector_dims) + ")";
                } else if (stmt.columns[i].type == "VARCHAR" && stmt.columns[i].varchar_max_len > 0) {
                    result += "(" + std::to_string(stmt.columns[i].varchar_max_len) + ")";
                }
                if (stmt.columns[i].auto_increment) result += " AUTO_INCREMENT";
                if (stmt.columns[i].primary_key) result += " PRIMARY KEY";
                if (stmt.columns[i].not_null && !stmt.columns[i].primary_key) result += " NOT NULL";
                if (stmt.columns[i].unique) result += " UNIQUE";
                if (stmt.columns[i].has_default) {
                    result += " DEFAULT " + (stmt.columns[i].default_value == "__NULL__" ? "NULL" : stmt.columns[i].default_value);
                }
            }
            result += ")";
            return result;
        }

        std::string execute_insert(const InsertStatement& stmt) {
            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }

            Table& table = it->second;
            const auto& schema = table.get_schema();
            int total_inserted = 0;

            // INSERT ... SELECT: execute the source query and insert each row
            if (stmt.from_select && stmt.select_source) {
                auto [src_rows, src_cols] = execute_select_internal(*stmt.select_source);
                for (const auto& src_row : src_rows) {
                    std::vector<std::optional<std::string>> final_values;

                    if (!stmt.columns.empty()) {
                        // Column-list INSERT: map by column name
                        final_values.resize(schema.size());
                        for (size_t i = 0; i < schema.size(); i++) {
                            if (schema[i].has_default) {
                                final_values[i] = "__DEFAULT__";
                            } else {
                                final_values[i] = "__NULL__";
                            }
                        }
                        for (size_t j = 0; j < stmt.columns.size() && j < src_cols.size(); j++) {
                            for (size_t k = 0; k < schema.size(); k++) {
                                if (schema[k].name == stmt.columns[j]) {
                                    auto val_it = src_row.find(src_cols[j]);
                                    if (val_it != src_row.end() && val_it->second.has_value()) {
                                        final_values[k] = val_it->second.value();
                                    }
                                    break;
                                }
                            }
                        }
                    } else {
                        // No column list: map positionally
                        for (size_t j = 0; j < src_cols.size() && j < schema.size(); j++) {
                            auto val_it = src_row.find(src_cols[j]);
                            if (val_it != src_row.end() && val_it->second.has_value()) {
                                final_values.push_back(val_it->second.value());
                            } else {
                                final_values.push_back("__NULL__");
                            }
                        }
                        // Pad remaining columns
                        while (final_values.size() < schema.size()) {
                            final_values.push_back("__NULL__");
                        }
                    }

                    table.insert_row(final_values);
                    total_inserted++;

                    // Record undo for transaction
                    if (in_transaction) {
                        UndoEntry undo;
                        undo.type = UndoType::INSERT_UNDO;
                        undo.table_name = stmt.table_name;
                        undo.row_index = table.last_insert_id();
                        undo_log.push_back(std::move(undo));
                    }
                }
                return "Inserted " + std::to_string(total_inserted) + " row(s) into '" + stmt.table_name + "'";
            }

            for (const auto& raw_values : stmt.value_rows) {
                std::vector<std::optional<std::string>> final_values;

                if (!stmt.columns.empty()) {
                    // Column-list INSERT: map specified columns, fill others with NULL/DEFAULT
                    final_values.resize(schema.size());

                    // Initialize all to nullopt (will trigger DEFAULT/NULL logic in insert_row)
                    for (size_t i = 0; i < schema.size(); i++) {
                        if (schema[i].has_default) {
                            final_values[i] = "__DEFAULT__";
                        } else {
                            final_values[i] = "__NULL__";
                        }
                    }

                    // Map provided values to their column positions
                    for (size_t j = 0; j < stmt.columns.size() && j < raw_values.size(); j++) {
                        // Find schema index for this column
                        for (size_t k = 0; k < schema.size(); k++) {
                            if (schema[k].name == stmt.columns[j]) {
                                final_values[k] = raw_values[j];
                                break;
                            }
                        }
                    }
                } else {
                    // No column list — values map directly to schema
                    for (const auto& v : raw_values) {
                        final_values.push_back(v);
                    }
                }

                // FK validation (executor has access to all tables)
                for (size_t i = 0; i < schema.size() && i < final_values.size(); i++) {
                    if (schema[i].is_foreign_key && final_values[i].has_value() &&
                        final_values[i].value() != "__NULL__" && final_values[i].value() != "__DEFAULT__") {
                        auto ref_it = tables.find(schema[i].ref_table);
                        if (ref_it == tables.end()) {
                            return "Error: referenced table '" + schema[i].ref_table + "' does not exist";
                        }
                        if (!ref_it->second.has_value_in_column(schema[i].ref_column, final_values[i].value())) {
                            return "Error: foreign key violation — value '" + final_values[i].value() +
                                   "' does not exist in " + schema[i].ref_table + "(" + schema[i].ref_column + ")";
                        }
                    }
                }

                table.insert_row(final_values);
                total_inserted++;

                // Record undo for transaction
                if (in_transaction) {
                    UndoEntry undo;
                    undo.type = UndoType::INSERT_UNDO;
                    undo.table_name = stmt.table_name;
                    undo.row_index = table.last_insert_id();
                    undo_log.push_back(std::move(undo));
                }
            }

            return "Inserted " + std::to_string(total_inserted) + " row(s) into '" + stmt.table_name + "'";
        }

        // Helper: try to compare as numbers, fall back to string
        static bool compare_values(const std::string& a, const std::string& b, bool descending) {
            try {
                double da = std::stod(a);
                double db = std::stod(b);
                return descending ? da > db : da < db;
            } catch (...) {
                return descending ? a > b : a < b;
            }
        }

        // Helper: format rows as a table given ordered column names
        static std::string format_table(
            const std::vector<Row>& results,
            const std::vector<std::string>& col_names
        ) {
            if (results.empty()) return "(0 rows)";

            // Calculate column widths
            std::vector<size_t> widths;
            for (const auto& col : col_names) {
                widths.push_back(col.size());
            }
            for (const auto& row : results) {
                for (size_t i = 0; i < col_names.size(); i++) {
                    auto it = row.find(col_names[i]);
                    std::string val = "NULL";
                    if (it != row.end() && it->second.has_value()) {
                        val = it->second.value();
                    }
                    widths[i] = std::max(widths[i], val.size());
                }
            }

            std::string output;

            // Header
            for (size_t i = 0; i < col_names.size(); i++) {
                if (i > 0) output += " | ";
                output += col_names[i];
                output += std::string(widths[i] - col_names[i].size(), ' ');
            }
            output += "\n";

            // Separator
            for (size_t i = 0; i < col_names.size(); i++) {
                if (i > 0) output += "-+-";
                output += std::string(widths[i], '-');
            }
            output += "\n";

            // Rows
            for (const auto& row : results) {
                for (size_t i = 0; i < col_names.size(); i++) {
                    if (i > 0) output += " | ";
                    auto it = row.find(col_names[i]);
                    std::string val = "NULL";
                    if (it != row.end() && it->second.has_value()) {
                        val = it->second.value();
                    }
                    output += val;
                    output += std::string(widths[i] - val.size(), ' ');
                }
                output += "\n";
            }

            output += "(" + std::to_string(results.size()) + " rows)";
            return output;
        }

        // Evaluate a built-in function call against a row
        static std::optional<std::string> evaluate_function(const Row& row, const FunctionCall& fc) {
            // Resolve arguments: column refs become values, literals stay as-is
            std::vector<std::string> resolved;
            for (size_t i = 0; i < fc.args.size(); i++) {
                if (fc.arg_is_literal[i]) {
                    if (fc.args[i] == "__NULL__") {
                        resolved.push_back("");
                    } else {
                        resolved.push_back(fc.args[i]);
                    }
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
                if (resolved.empty()) return std::nullopt;
                std::string s = resolved[0];
                std::transform(s.begin(), s.end(), s.begin(), ::toupper);
                return s;
            }
            if (fc.func_name == "LOWER") {
                if (resolved.empty()) return std::nullopt;
                std::string s = resolved[0];
                std::transform(s.begin(), s.end(), s.begin(), ::tolower);
                return s;
            }
            if (fc.func_name == "LENGTH") {
                if (resolved.empty()) return std::nullopt;
                return std::to_string(resolved[0].size());
            }
            if (fc.func_name == "SUBSTRING") {
                if (resolved.size() < 3) return std::nullopt;
                std::string str = resolved[0];
                int start = std::stoi(resolved[1]) - 1; // 1-indexed
                int len = std::stoi(resolved[2]);
                if (start < 0) start = 0;
                if (start >= (int)str.size()) return "";
                return str.substr(start, len);
            }
            if (fc.func_name == "TRIM") {
                if (resolved.empty()) return std::nullopt;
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
            if (fc.func_name == "ABS") {
                if (resolved.empty()) return std::nullopt;
                try {
                    double v = std::abs(std::stod(resolved[0]));
                    std::string s = std::to_string(v);
                    if (s.find('.') != std::string::npos) {
                        s.erase(s.find_last_not_of('0') + 1);
                        if (s.back() == '.') s.pop_back();
                    }
                    return s;
                } catch (...) { return std::nullopt; }
            }
            if (fc.func_name == "ROUND") {
                if (resolved.empty()) return std::nullopt;
                try {
                    double v = std::round(std::stod(resolved[0]));
                    std::string s = std::to_string(v);
                    if (s.find('.') != std::string::npos) {
                        s.erase(s.find_last_not_of('0') + 1);
                        if (s.back() == '.') s.pop_back();
                    }
                    return s;
                } catch (...) { return std::nullopt; }
            }
            if (fc.func_name == "CEIL") {
                if (resolved.empty()) return std::nullopt;
                try {
                    double v = std::ceil(std::stod(resolved[0]));
                    std::string s = std::to_string(v);
                    if (s.find('.') != std::string::npos) {
                        s.erase(s.find_last_not_of('0') + 1);
                        if (s.back() == '.') s.pop_back();
                    }
                    return s;
                } catch (...) { return std::nullopt; }
            }
            if (fc.func_name == "FLOOR") {
                if (resolved.empty()) return std::nullopt;
                try {
                    double v = std::floor(std::stod(resolved[0]));
                    std::string s = std::to_string(v);
                    if (s.find('.') != std::string::npos) {
                        s.erase(s.find_last_not_of('0') + 1);
                        if (s.back() == '.') s.pop_back();
                    }
                    return s;
                } catch (...) { return std::nullopt; }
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
                return std::nullopt;
            }
            return std::nullopt;
        }

        // Evaluate an expression for a row (arithmetic, CASE, etc.)
        static std::optional<std::string> evaluate_expr(const Row& row, const SelectExprItem& expr) {
            if (expr.kind == SelectExprItem::Kind::ARITHMETIC) {
                // Get left value
                double left_val = 0;
                auto lit = row.find(expr.arith_left);
                if (lit != row.end() && lit->second.has_value()) {
                    try { left_val = std::stod(lit->second.value()); }
                    catch (...) { return std::nullopt; }
                } else {
                    // Maybe it's a literal number
                    try { left_val = std::stod(expr.arith_left); }
                    catch (...) { return std::nullopt; }
                }

                double right_val = 0;
                auto rit = row.find(expr.arith_right);
                if (rit != row.end() && rit->second.has_value()) {
                    try { right_val = std::stod(rit->second.value()); }
                    catch (...) { return std::nullopt; }
                } else {
                    try { right_val = std::stod(expr.arith_right); }
                    catch (...) { return std::nullopt; }
                }

                double result = 0;
                if (expr.arith_op == "+") result = left_val + right_val;
                else if (expr.arith_op == "-") result = left_val - right_val;
                else if (expr.arith_op == "*") result = left_val * right_val;
                else if (expr.arith_op == "/") {
                    if (right_val == 0) return std::nullopt;
                    result = left_val / right_val;
                }
                else if (expr.arith_op == "%") {
                    if (right_val == 0) return std::nullopt;
                    result = std::fmod(left_val, right_val);
                }

                // Format: remove trailing zeros for clean output
                std::string s = std::to_string(result);
                // Remove trailing zeros after decimal
                if (s.find('.') != std::string::npos) {
                    s.erase(s.find_last_not_of('0') + 1, std::string::npos);
                    if (s.back() == '.') s.pop_back();
                }
                return s;
            }

            if (expr.kind == SelectExprItem::Kind::FUNCTION) {
                return evaluate_function(row, expr.function);
            }

            if (expr.kind == SelectExprItem::Kind::CASE_EXPR) {
                for (const auto& cw : expr.case_whens) {
                    WhereCondition full_cond = cw.condition;
                    // Build a temporary Row-compatible condition check
                    Row temp_row = row;
                    if (evaluate_condition(temp_row, full_cond)) {
                        return cw.result;
                    }
                }
                if (!expr.case_else.empty()) {
                    return expr.case_else;
                }
                return std::nullopt;
            }

            return std::nullopt;
        }

        // Evaluate a WHERE condition that may contain subqueries
        bool evaluate_subquery_condition(const Row& row, const WhereCondition& cond) {
            if (!cond.has_subquery || !cond.subquery) {
                return evaluate_condition(row, cond);
            }

            if (cond.op == "EXISTS") {
                auto [sub_rows, sub_cols] = execute_select_internal(*cond.subquery);
                return !sub_rows.empty();
            }

            if (cond.op == "IN") {
                auto [sub_rows, sub_cols] = execute_select_internal(*cond.subquery);
                // Get column value from current row
                auto it = row.find(cond.column);
                if (it == row.end() || !it->second.has_value()) return false;
                const std::string& val = it->second.value();
                // Check if value exists in first column of subquery results
                for (const auto& sub_row : sub_rows) {
                    if (!sub_cols.empty()) {
                        auto sub_it = sub_row.find(sub_cols[0]);
                        if (sub_it != sub_row.end() && sub_it->second.has_value() &&
                            sub_it->second.value() == val) {
                            return true;
                        }
                    }
                }
                return false;
            }

            return evaluate_condition(row, cond);
        }

        // Evaluate a full WhereExpr tree, with subquery support
        bool evaluate_where_full(const Row& row, const WhereExpr& expr) {
            switch (expr.type) {
                case WhereExpr::Type::CONDITION:
                    if (expr.condition.op == "SIMILAR") return true;
                    if (expr.condition.has_subquery) {
                        return evaluate_subquery_condition(row, expr.condition);
                    }
                    return evaluate_condition(row, expr.condition);
                case WhereExpr::Type::AND:
                    for (const auto& child : expr.children) {
                        if (!evaluate_where_full(row, child)) return false;
                    }
                    return true;
                case WhereExpr::Type::OR:
                    for (const auto& child : expr.children) {
                        if (evaluate_where_full(row, child)) return true;
                    }
                    return false;
                case WhereExpr::Type::NOT:
                    return !evaluate_where_full(row, expr.children[0]);
            }
            return false;
        }

        // Check if a WhereExpr tree contains any subqueries
        static bool has_subqueries(const WhereExpr& expr) {
            if (expr.type == WhereExpr::Type::CONDITION) {
                return expr.condition.has_subquery;
            }
            for (const auto& child : expr.children) {
                if (has_subqueries(child)) return true;
            }
            return false;
        }

        // Internal: returns rows + column names (used by INSERT...SELECT and subqueries)
        std::pair<std::vector<Row>, std::vector<std::string>> execute_select_internal(const SelectStatement& stmt) {
            std::vector<Row> results;

            if (!stmt.joins.empty()) {
                // --- Multi-JOIN execution with LEFT/RIGHT/FULL support ---
                auto base_it = tables.find(stmt.table_name);
                if (base_it == tables.end())
                    throw std::runtime_error("table '" + stmt.table_name + "' does not exist");

                // Start with all rows from the base table, prefixed
                std::vector<float> no_vec;
                auto base_rows = base_it->second.select_rows({"*"}, std::nullopt, no_vec, false, -1);
                std::string base_name = stmt.table_name;

                // Track which table names are in the running result (for column prefixing)
                std::vector<std::string> joined_tables = { base_name };

                // Prefix base rows
                for (auto& row : base_rows) {
                    Row prefixed;
                    for (const auto& [k, v] : row) {
                        if (k == "_id") continue;
                        prefixed[k] = v;
                        prefixed[base_name + "." + k] = v;
                    }
                    row = std::move(prefixed);
                }

                results = std::move(base_rows);

                // Iteratively join each table
                for (const auto& jc : stmt.joins) {
                    auto right_it = tables.find(jc.join_table);
                    if (right_it == tables.end())
                        throw std::runtime_error("table '" + jc.join_table + "' does not exist");

                    auto right_rows = right_it->second.select_rows({"*"}, std::nullopt, no_vec, false, -1);
                    std::string right_name = jc.join_table;
                    // Use alias if provided
                    std::string right_label = jc.join_table_alias.empty() ? right_name : jc.join_table_alias;

                    // Get right table schema for NULL-filling
                    const auto& right_schema = right_it->second.get_schema();

                    std::vector<Row> joined;
                    std::vector<bool> left_matched(results.size(), false);
                    std::vector<bool> right_matched(right_rows.size(), false);

                    // Resolve join column names — they might be prefixed (t1.col) or unprefixed
                    std::string left_col = jc.left_column;
                    std::string right_col = jc.right_column;
                    // If left_table is specified in the ON clause, use prefixed form
                    std::string left_lookup = jc.left_table.empty() ? left_col : jc.left_table + "." + left_col;
                    std::string right_lookup = jc.right_table.empty() ? right_col : jc.right_table + "." + right_col;

                    for (size_t li = 0; li < results.size(); li++) {
                        const auto& lrow = results[li];
                        bool found_match = false;

                        for (size_t ri = 0; ri < right_rows.size(); ri++) {
                            const auto& rrow = right_rows[ri];

                            // Get left join key — try prefixed first, then unprefixed
                            auto l_it = lrow.find(left_lookup);
                            if (l_it == lrow.end()) l_it = lrow.find(left_col);
                            // Get right join key
                            auto r_it = rrow.find(right_col);

                            if (l_it == lrow.end() || r_it == rrow.end()) continue;
                            if (!l_it->second.has_value() || !r_it->second.has_value()) continue;
                            if (l_it->second.value() != r_it->second.value()) continue;

                            // Match found — merge rows
                            found_match = true;
                            left_matched[li] = true;
                            right_matched[ri] = true;

                            Row merged = lrow;
                            for (const auto& [k, v] : rrow) {
                                if (k == "_id") continue;
                                merged[right_label + "." + k] = v;
                                if (merged.find(k) == merged.end()) {
                                    merged[k] = v;
                                }
                            }
                            joined.push_back(merged);
                        }

                        // LEFT or FULL: emit unmatched left rows with NULLs for right
                        if (!found_match && (jc.type == JoinType::LEFT || jc.type == JoinType::FULL)) {
                            Row merged = lrow;
                            for (const auto& col_def : right_schema) {
                                if (col_def.type == "VECTOR") continue;
                                merged[right_label + "." + col_def.name] = std::nullopt;
                                if (merged.find(col_def.name) == merged.end()) {
                                    merged[col_def.name] = std::nullopt;
                                }
                            }
                            joined.push_back(merged);
                        }
                    }

                    // RIGHT or FULL: emit unmatched right rows with NULLs for left
                    if (jc.type == JoinType::RIGHT || jc.type == JoinType::FULL) {
                        for (size_t ri = 0; ri < right_rows.size(); ri++) {
                            if (right_matched[ri]) continue;

                            Row merged;
                            // NULL-fill all columns from previously joined tables
                            if (!results.empty()) {
                                for (const auto& [k, v] : results[0]) {
                                    merged[k] = std::nullopt;
                                }
                            }
                            // Add right row values
                            for (const auto& [k, v] : right_rows[ri]) {
                                if (k == "_id") continue;
                                merged[right_label + "." + k] = v;
                                merged[k] = v;
                            }
                            joined.push_back(merged);
                        }
                    }

                    results = std::move(joined);
                    joined_tables.push_back(right_label);
                }

                // Apply WHERE conditions on merged results
                if (stmt.where_expr.has_value()) {
                    bool use_full = has_subqueries(stmt.where_expr.value());
                    std::vector<Row> filtered;
                    for (const auto& row : results) {
                        if (use_full ? evaluate_where_full(row, stmt.where_expr.value())
                                     : evaluate_where(row, stmt.where_expr.value())) {
                            filtered.push_back(row);
                        }
                    }
                    results = std::move(filtered);
                }
            } else if (stmt.has_subquery_source && stmt.subquery_source) {
                // --- FROM (SELECT ...) AS alias — subquery source ---
                auto [sub_rows, sub_cols] = execute_select_internal(*stmt.subquery_source);
                results = std::move(sub_rows);

                // Apply WHERE filter (with subquery support)
                if (stmt.where_expr.has_value()) {
                    bool use_full = has_subqueries(stmt.where_expr.value());
                    std::vector<Row> filtered;
                    for (const auto& row : results) {
                        if (use_full ? evaluate_where_full(row, stmt.where_expr.value())
                                     : evaluate_where(row, stmt.where_expr.value())) {
                            filtered.push_back(row);
                        }
                    }
                    results = std::move(filtered);
                }
            } else if (is_information_schema(stmt.table_name)) {
                // --- INFORMATION_SCHEMA virtual table ---
                results = generate_information_schema_rows(stmt.table_name);

                // Apply WHERE filter
                if (stmt.where_expr.has_value()) {
                    bool use_full = has_subqueries(stmt.where_expr.value());
                    std::vector<Row> filtered;
                    for (const auto& row : results) {
                        if (use_full ? evaluate_where_full(row, stmt.where_expr.value())
                                     : evaluate_where(row, stmt.where_expr.value())) {
                            filtered.push_back(row);
                        }
                    }
                    results = std::move(filtered);
                }
            } else if (tables.find(stmt.table_name) == tables.end() && views.count(stmt.table_name)) {
                // --- View expansion: execute the stored SELECT, then apply outer query on top ---
                auto [view_rows, view_cols] = execute_select_internal(views[stmt.table_name]);
                results = std::move(view_rows);

                // Apply outer WHERE filter
                if (stmt.where_expr.has_value()) {
                    bool use_full = has_subqueries(stmt.where_expr.value());
                    std::vector<Row> filtered;
                    for (const auto& row : results) {
                        if (use_full ? evaluate_where_full(row, stmt.where_expr.value())
                                     : evaluate_where(row, stmt.where_expr.value())) {
                            filtered.push_back(row);
                        }
                    }
                    results = std::move(filtered);
                }
            } else {
                // --- Single table execution ---
                auto it = tables.find(stmt.table_name);
                if (it == tables.end())
                    throw std::runtime_error("table '" + stmt.table_name + "' does not exist");

                // Check if WHERE has subqueries — if so, we need full eval in post-processing
                bool where_has_subqueries = stmt.where_expr.has_value() && has_subqueries(stmt.where_expr.value());

                // For aggregates/group by, always fetch all columns
                bool need_all_cols = stmt.has_aggregates || !stmt.group_by_columns.empty() || where_has_subqueries;
                // Also need all cols if we have expressions (arithmetic, CASE)
                for (const auto& expr : stmt.select_exprs) {
                    if (expr.kind == SelectExprItem::Kind::ARITHMETIC ||
                        expr.kind == SelectExprItem::Kind::CASE_EXPR ||
                        expr.kind == SelectExprItem::Kind::FUNCTION) {
                        need_all_cols = true;
                        break;
                    }
                }

                std::vector<std::string> fetch_cols = need_all_cols
                    ? std::vector<std::string>{"*"} : stmt.columns;

                // --- Try index-aware execution ---
                bool used_index = false;

                // Index-aware WHERE: simple CONDITION on an indexed column
                if (!used_index && stmt.where_expr.has_value() && !where_has_subqueries &&
                    !stmt.has_similar && stmt.joins.empty()) {
                    const WhereExpr& wexpr = stmt.where_expr.value();
                    if (wexpr.type == WhereExpr::Type::CONDITION && !wexpr.condition.has_function &&
                        !wexpr.condition.has_subquery) {
                        const WhereCondition& cond = wexpr.condition;
                        BTreeIndex* idx = it->second.find_index_for_column(cond.column);
                        if (idx) {
                            std::vector<size_t> candidates;
                            bool can_use = false;

                            if (cond.op == "=") {
                                candidates = idx->lookup_eq(cond.value);
                                can_use = true;
                            } else if (cond.op == ">") {
                                candidates = idx->lookup_range(cond.value, "", true, false, false, false);
                                can_use = true;
                            } else if (cond.op == ">=") {
                                candidates = idx->lookup_range(cond.value, "", true, false, true, false);
                                can_use = true;
                            } else if (cond.op == "<") {
                                candidates = idx->lookup_range("", cond.value, false, true, false, false);
                                can_use = true;
                            } else if (cond.op == "<=") {
                                candidates = idx->lookup_range("", cond.value, false, true, false, true);
                                can_use = true;
                            } else if (cond.op == "BETWEEN") {
                                candidates = idx->lookup_range(cond.value, cond.value2, true, true, true, true);
                                can_use = true;
                            }

                            if (can_use) {
                                // When ORDER BY is present, fetch all candidates (no early limit)
                                int fetch_limit = (!stmt.order_by_column.empty() || stmt.has_aggregates ||
                                                   !stmt.group_by_columns.empty() || stmt.distinct)
                                    ? -1 : stmt.limit;
                                // Still apply full WHERE (index gives candidates, WHERE validates)
                                results = it->second.select_rows_with_candidates(
                                    fetch_cols, stmt.where_expr, candidates, fetch_limit);
                                used_index = true;
                            }
                        }
                    }
                }

                // Fallback: full table scan
                if (!used_index) {
                    // When ORDER BY is present, fetch all rows (sort needs everything)
                    int fetch_limit = (!stmt.order_by_column.empty() || stmt.has_aggregates ||
                                       !stmt.group_by_columns.empty() || stmt.distinct || where_has_subqueries)
                        ? -1 : stmt.limit;

                    // Pass WHERE to table only if it doesn't have subqueries
                    auto table_where = where_has_subqueries ? std::nullopt : stmt.where_expr;

                    results = it->second.select_rows(
                        fetch_cols,
                        table_where,
                        stmt.similar_vector,
                        stmt.has_similar,
                        fetch_limit
                    );

                    // Post-filter with subquery-aware evaluator
                    if (where_has_subqueries && stmt.where_expr.has_value()) {
                        std::vector<Row> filtered;
                        for (const auto& row : results) {
                            if (evaluate_where_full(row, stmt.where_expr.value())) {
                                filtered.push_back(row);
                            }
                        }
                        results = std::move(filtered);
                    }
                }
            }

            // --- GROUP BY + Aggregates ---
            if (stmt.has_aggregates || !stmt.group_by_columns.empty()) {
                // Group rows
                std::map<std::string, std::vector<Row>> groups;
                for (const auto& row : results) {
                    std::string key;
                    for (const auto& gc : stmt.group_by_columns) {
                        auto it = row.find(gc);
                        key += (it != row.end() && it->second.has_value() ? it->second.value() : "NULL") + "|";
                    }
                    if (key.empty()) key = "__all__";
                    groups[key].push_back(row);
                }

                // Compute aggregates per group
                std::vector<Row> agg_results;
                for (const auto& [key, group_rows] : groups) {
                    Row result_row;

                    // Add group by column values from first row
                    for (const auto& gc : stmt.group_by_columns) {
                        auto it = group_rows[0].find(gc);
                        result_row[gc] = (it != group_rows[0].end()) ? it->second : std::optional<std::string>(std::nullopt);
                    }

                    // Compute each select expression
                    for (size_t i = 0; i < stmt.select_exprs.size(); i++) {
                        const auto& expr = stmt.select_exprs[i];
                        const std::string& display = stmt.columns[i];

                        if (expr.kind == SelectExprItem::Kind::COLUMN) {
                            // Plain column — take from first row
                            auto it = group_rows[0].find(expr.column);
                            result_row[display] = (it != group_rows[0].end()) ? it->second : std::optional<std::string>(std::nullopt);
                        } else if (expr.kind == SelectExprItem::Kind::AGGREGATE) {
                            if (expr.aggregate.func == "COUNT") {
                                if (expr.aggregate.column == "*") {
                                    result_row[display] = std::to_string(group_rows.size());
                                } else if (expr.aggregate.distinct) {
                                    // COUNT(DISTINCT col)
                                    std::unordered_set<std::string> seen;
                                    for (const auto& r : group_rows) {
                                        auto it = r.find(expr.aggregate.column);
                                        if (it != r.end() && it->second.has_value()) {
                                            seen.insert(it->second.value());
                                        }
                                    }
                                    result_row[display] = std::to_string(seen.size());
                                } else {
                                    // COUNT(col) — count non-NULL
                                    int count = 0;
                                    for (const auto& r : group_rows) {
                                        auto it = r.find(expr.aggregate.column);
                                        if (it != r.end() && it->second.has_value()) count++;
                                    }
                                    result_row[display] = std::to_string(count);
                                }
                            } else {
                                // SUM, AVG, MIN, MAX — need numeric values
                                double sum = 0, mn = 1e308, mx = -1e308;
                                int count = 0;
                                for (const auto& r : group_rows) {
                                    auto it = r.find(expr.aggregate.column);
                                    if (it != r.end() && it->second.has_value()) {
                                        try {
                                            double v = std::stod(it->second.value());
                                            sum += v;
                                            mn = std::min(mn, v);
                                            mx = std::max(mx, v);
                                            count++;
                                        } catch (...) {}
                                    }
                                }
                                if (expr.aggregate.func == "SUM") {
                                    // Format cleanly
                                    std::string s = std::to_string(sum);
                                    if (s.find('.') != std::string::npos) {
                                        s.erase(s.find_last_not_of('0') + 1);
                                        if (s.back() == '.') s.pop_back();
                                    }
                                    result_row[display] = s;
                                } else if (expr.aggregate.func == "AVG") {
                                    if (count > 0) {
                                        std::string s = std::to_string(sum / count);
                                        if (s.find('.') != std::string::npos) {
                                            s.erase(s.find_last_not_of('0') + 1);
                                            if (s.back() == '.') s.pop_back();
                                        }
                                        result_row[display] = s;
                                    } else {
                                        result_row[display] = std::nullopt;
                                    }
                                } else if (expr.aggregate.func == "MIN") {
                                    if (count > 0) {
                                        std::string s = std::to_string(mn);
                                        if (s.find('.') != std::string::npos) {
                                            s.erase(s.find_last_not_of('0') + 1);
                                            if (s.back() == '.') s.pop_back();
                                        }
                                        result_row[display] = s;
                                    } else {
                                        result_row[display] = std::nullopt;
                                    }
                                } else if (expr.aggregate.func == "MAX") {
                                    if (count > 0) {
                                        std::string s = std::to_string(mx);
                                        if (s.find('.') != std::string::npos) {
                                            s.erase(s.find_last_not_of('0') + 1);
                                            if (s.back() == '.') s.pop_back();
                                        }
                                        result_row[display] = s;
                                    } else {
                                        result_row[display] = std::nullopt;
                                    }
                                }
                            }
                        } else if (expr.kind == SelectExprItem::Kind::ARITHMETIC ||
                                   expr.kind == SelectExprItem::Kind::CASE_EXPR ||
                                   expr.kind == SelectExprItem::Kind::FUNCTION) {
                            // Evaluate against first row of group
                            result_row[display] = evaluate_expr(group_rows[0], expr);
                        }
                    }
                    agg_results.push_back(result_row);
                }
                results = std::move(agg_results);

                // --- HAVING ---
                if (stmt.having_expr.has_value()) {
                    std::vector<Row> filtered;
                    for (const auto& row : results) {
                        if (evaluate_where(row, stmt.having_expr.value())) {
                            filtered.push_back(row);
                        }
                    }
                    results = std::move(filtered);
                }
            }

            // --- Evaluate expressions (arithmetic, CASE, FUNCTION) for non-aggregate queries ---
            if (!stmt.has_aggregates && stmt.group_by_columns.empty()) {
                bool has_exprs = false;
                for (const auto& expr : stmt.select_exprs) {
                    if (expr.kind == SelectExprItem::Kind::ARITHMETIC ||
                        expr.kind == SelectExprItem::Kind::CASE_EXPR ||
                        expr.kind == SelectExprItem::Kind::FUNCTION) {
                        has_exprs = true;
                        break;
                    }
                }
                if (has_exprs) {
                    for (auto& row : results) {
                        for (size_t i = 0; i < stmt.select_exprs.size(); i++) {
                            const auto& expr = stmt.select_exprs[i];
                            if (expr.kind == SelectExprItem::Kind::ARITHMETIC ||
                                expr.kind == SelectExprItem::Kind::CASE_EXPR ||
                                expr.kind == SelectExprItem::Kind::FUNCTION) {
                                row[stmt.columns[i]] = evaluate_expr(row, expr);
                            }
                        }
                    }
                }
            }

            // --- ORDER BY ---
            if (!stmt.order_by_column.empty() && results.size() > 1) {
                bool sorted_by_index = false;

                // Try index-based ORDER BY for single-table, non-aggregate, non-distinct queries
                if (!stmt.has_aggregates && stmt.group_by_columns.empty() && !stmt.distinct &&
                    stmt.joins.empty() && !stmt.has_subquery_source) {
                    auto tbl_it = tables.find(stmt.table_name);
                    if (tbl_it != tables.end()) {
                        BTreeIndex* idx = tbl_it->second.find_index_for_column(stmt.order_by_column);
                        if (idx) {
                            // Get row IDs in index order
                            auto ordered_ids = idx->scan_ordered(stmt.order_by_desc);

                            // Build a set of _id values in current results for quick lookup
                            std::unordered_set<std::string> result_ids;
                            for (const auto& row : results) {
                                auto id_it = row.find("_id");
                                if (id_it != row.end() && id_it->second.has_value()) {
                                    result_ids.insert(id_it->second.value());
                                }
                            }

                            // Build a map from _id to row for reordering
                            std::unordered_map<std::string, const Row*> id_to_row;
                            for (const auto& row : results) {
                                auto id_it = row.find("_id");
                                if (id_it != row.end() && id_it->second.has_value()) {
                                    id_to_row[id_it->second.value()] = &row;
                                }
                            }

                            std::vector<Row> sorted;
                            for (size_t rid : ordered_ids) {
                                std::string rid_str = std::to_string(rid);
                                if (result_ids.count(rid_str)) {
                                    auto ptr = id_to_row.find(rid_str);
                                    if (ptr != id_to_row.end()) {
                                        sorted.push_back(*ptr->second);
                                    }
                                }
                            }
                            // Include any rows without _id (shouldn't happen, but be safe)
                            if (sorted.size() == results.size()) {
                                results = std::move(sorted);
                                sorted_by_index = true;
                            }
                        }
                    }
                }

                if (!sorted_by_index) {
                    std::sort(results.begin(), results.end(),
                        [&](const Row& a, const Row& b) {
                            auto ait = a.find(stmt.order_by_column);
                            auto bit = b.find(stmt.order_by_column);
                            std::string av = (ait != a.end() && ait->second.has_value()) ? ait->second.value() : "";
                            std::string bv = (bit != b.end() && bit->second.has_value()) ? bit->second.value() : "";
                            return compare_values(av, bv, stmt.order_by_desc);
                        }
                    );
                }
            }

            // --- DISTINCT ---
            if (stmt.distinct) {
                std::vector<Row> unique_rows;
                std::unordered_set<std::string> seen;
                for (const auto& row : results) {
                    // Build a key from all column values
                    std::string key;
                    for (const auto& col : stmt.columns) {
                        auto it = row.find(col);
                        if (it != row.end() && it->second.has_value()) {
                            key += it->second.value();
                        } else {
                            key += "NULL";
                        }
                        key += "|";
                    }
                    if (seen.insert(key).second) {
                        unique_rows.push_back(row);
                    }
                }
                results = std::move(unique_rows);
            }

            // --- LIMIT (post-sort/aggregate/distinct) ---
            if (stmt.limit > 0 && (int)results.size() > stmt.limit) {
                results.resize(stmt.limit);
            }

            // --- Column filtering for non-* selects (when not aggregated) ---
            if (!stmt.has_aggregates && stmt.group_by_columns.empty() &&
                !(stmt.columns.size() == 1 && stmt.columns[0] == "*")) {
                std::vector<Row> filtered;
                for (const auto& row : results) {
                    Row fr;
                    for (size_t i = 0; i < stmt.select_exprs.size(); i++) {
                        const auto& expr = stmt.select_exprs[i];
                        const std::string& display = stmt.columns[i];

                        if (expr.kind == SelectExprItem::Kind::COLUMN) {
                            // Look up by original column name, store by display name
                            auto it = row.find(expr.column);
                            if (it != row.end()) {
                                fr[display] = it->second;
                            } else {
                                // Try display name (might already be mapped)
                                auto it2 = row.find(display);
                                if (it2 != row.end()) fr[display] = it2->second;
                            }
                        } else {
                            // Arithmetic/CASE — already computed and stored under display name
                            auto it = row.find(display);
                            if (it != row.end()) fr[display] = it->second;
                        }
                    }
                    filtered.push_back(fr);
                }
                results = std::move(filtered);
            }

            // --- Format output ---
            std::vector<std::string> col_names;
            if (stmt.has_aggregates || !stmt.group_by_columns.empty()) {
                col_names = stmt.columns;
            } else if (stmt.columns.size() == 1 && stmt.columns[0] == "*") {
                if (!results.empty()) {
                    if (!stmt.joins.empty()) {
                        // Multi-table JOIN: use prefixed column names in schema order
                        // Base table columns
                        auto tbl_it = tables.find(stmt.table_name);
                        if (tbl_it != tables.end()) {
                            for (const auto& col_def : tbl_it->second.get_schema()) {
                                if (col_def.type != "VECTOR") {
                                    std::string prefixed = stmt.table_name + "." + col_def.name;
                                    col_names.push_back(prefixed);
                                }
                            }
                        }
                        // Joined table columns
                        for (const auto& jc : stmt.joins) {
                            std::string label = jc.join_table_alias.empty() ? jc.join_table : jc.join_table_alias;
                            auto jt_it = tables.find(jc.join_table);
                            if (jt_it != tables.end()) {
                                for (const auto& col_def : jt_it->second.get_schema()) {
                                    if (col_def.type != "VECTOR") {
                                        std::string prefixed = label + "." + col_def.name;
                                        col_names.push_back(prefixed);
                                    }
                                }
                            }
                        }
                    } else if (is_information_schema(stmt.table_name)) {
                        // INFORMATION_SCHEMA: hardcoded column order
                        std::string upper = stmt.table_name;
                        std::transform(upper.begin(), upper.end(), upper.begin(), ::toupper);
                        if (upper == "INFORMATION_SCHEMA.TABLES") {
                            col_names = {"TABLE_CATALOG", "TABLE_SCHEMA", "TABLE_NAME", "TABLE_TYPE"};
                        } else if (upper == "INFORMATION_SCHEMA.COLUMNS") {
                            col_names = {"TABLE_CATALOG", "TABLE_SCHEMA", "TABLE_NAME", "COLUMN_NAME",
                                         "ORDINAL_POSITION", "COLUMN_DEFAULT", "IS_NULLABLE", "DATA_TYPE",
                                         "CHARACTER_MAXIMUM_LENGTH"};
                        }
                    } else if (views.count(stmt.table_name)) {
                        // View: use the view's select column list for ordering
                        const auto& view_sel = views[stmt.table_name];
                        if (view_sel.columns.size() == 1 && view_sel.columns[0] == "*") {
                            // View is SELECT * — get schema from underlying table
                            auto tbl_it = tables.find(view_sel.table_name);
                            if (tbl_it != tables.end()) {
                                for (const auto& col_def : tbl_it->second.get_schema()) {
                                    if (col_def.type != "VECTOR") {
                                        col_names.push_back(col_def.name);
                                    }
                                }
                            }
                        } else {
                            col_names = view_sel.columns;
                        }
                    } else {
                        // Single table: use schema order
                        auto tbl_it = tables.find(stmt.table_name);
                        if (tbl_it != tables.end()) {
                            for (const auto& col_def : tbl_it->second.get_schema()) {
                                if (col_def.type != "VECTOR") {
                                    col_names.push_back(col_def.name);
                                }
                            }
                        }
                    }
                    // Add any extra keys from the result that aren't in col_names (like _distance)
                    for (const auto& [key, val] : results[0]) {
                        if (std::find(col_names.begin(), col_names.end(), key) == col_names.end() && key != "_id") {
                            // Skip unprefixed duplicates in JOIN mode
                            if (!stmt.joins.empty()) {
                                bool is_unprefixed_dup = false;
                                for (const auto& cn : col_names) {
                                    if (cn.size() > key.size() && cn.substr(cn.size() - key.size() - 1) == "." + key) {
                                        is_unprefixed_dup = true;
                                        break;
                                    }
                                }
                                if (is_unprefixed_dup) continue;
                            }
                            col_names.push_back(key);
                        }
                    }
                }
            } else {
                col_names = stmt.columns;
            }

            return {results, col_names};
        }

        std::string execute_select(const SelectStatement& stmt) {
            auto [results, col_names] = execute_select_internal(stmt);
            return format_table(results, col_names);
        }

        std::string execute_delete(const DeleteStatement& stmt) {
            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }

            // FK RESTRICT: check if any other table has a FK referencing this table
            const auto& del_schema = it->second.get_schema();

            // Find which columns of this table are referenced by FKs in other tables
            struct FKRef {
                std::string child_table;
                std::string child_column;
                std::string parent_column;
            };
            std::vector<FKRef> fk_refs;
            for (const auto& [tname, tbl] : tables) {
                if (tname == stmt.table_name) continue;
                for (const auto& col : tbl.get_schema()) {
                    if (col.is_foreign_key && col.ref_table == stmt.table_name) {
                        fk_refs.push_back({tname, col.name, col.ref_column});
                    }
                }
            }

            // If there are FK references, pre-scan to validate before deleting
            if (!fk_refs.empty()) {
                // Get rows that would be deleted
                std::vector<float> no_vec;
                auto candidate_rows = it->second.select_rows({"*"}, stmt.where_expr, no_vec, false, -1);

                for (const auto& row : candidate_rows) {
                    for (const auto& fk : fk_refs) {
                        auto val_it = row.find(fk.parent_column);
                        if (val_it != row.end() && val_it->second.has_value()) {
                            auto child_it = tables.find(fk.child_table);
                            if (child_it != tables.end() &&
                                child_it->second.has_reference_to(fk.child_column, val_it->second.value())) {
                                return "Error: cannot delete from '" + stmt.table_name +
                                       "' — foreign key constraint from '" + fk.child_table +
                                       "(" + fk.child_column + ")' references value '" +
                                       val_it->second.value() + "'";
                            }
                        }
                    }
                }
            }

            // Capture undo info before deleting (need to know which rows will be deleted)
            if (in_transaction) {
                std::vector<float> no_vec;
                auto candidate_rows = it->second.select_rows({"*"}, stmt.where_expr, no_vec, false, -1);
                for (const auto& row : candidate_rows) {
                    auto id_it = row.find("_id");
                    if (id_it == row.end() || !id_it->second.has_value()) continue;
                    size_t row_idx = std::stoull(id_it->second.value());

                    UndoEntry undo;
                    undo.type = UndoType::DELETE_UNDO;
                    undo.table_name = stmt.table_name;
                    undo.row_index = row_idx;

                    // Capture pk value
                    for (const auto& col_def : del_schema) {
                        if (col_def.primary_key) {
                            auto vit = row.find(col_def.name);
                            if (vit != row.end() && vit->second.has_value()) {
                                undo.pk_value = vit->second.value();
                            }
                        }
                        if (col_def.unique) {
                            auto vit = row.find(col_def.name);
                            if (vit != row.end() && vit->second.has_value()) {
                                undo.unique_vals_removed[col_def.name] = vit->second.value();
                            }
                        }
                    }

                    undo_log.push_back(std::move(undo));
                }
            }

            int deleted = it->second.delete_rows(stmt.where_expr);
            return "Deleted " + std::to_string(deleted) + " row(s) from '" + stmt.table_name + "'";
        }

        std::string execute_update(const UpdateStatement& stmt) {
            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }

            const auto& upd_schema = it->second.get_schema();

            // FK RESTRICT (parent side): if updating a column that is referenced by
            // another table's FK, check that no child row references the OLD value
            struct FKRef {
                std::string child_table;
                std::string child_column;
                std::string parent_column;
            };
            std::vector<FKRef> fk_refs;
            for (const auto& [tname, tbl] : tables) {
                if (tname == stmt.table_name) continue;
                for (const auto& col : tbl.get_schema()) {
                    if (col.is_foreign_key && col.ref_table == stmt.table_name) {
                        fk_refs.push_back({tname, col.name, col.ref_column});
                    }
                }
            }

            // Check which SET clauses touch parent-referenced columns
            for (const auto& sc : stmt.set_clauses) {
                for (const auto& fk : fk_refs) {
                    if (sc.column == fk.parent_column) {
                        // Get rows that match the WHERE (these are the rows being updated)
                        std::vector<float> no_vec;
                        auto candidate_rows = it->second.select_rows({"*"}, stmt.where_expr, no_vec, false, -1);
                        for (const auto& row : candidate_rows) {
                            auto val_it = row.find(fk.parent_column);
                            if (val_it != row.end() && val_it->second.has_value()) {
                                // Only check if the value is actually changing
                                if (val_it->second.value() != sc.value) {
                                    auto child_it = tables.find(fk.child_table);
                                    if (child_it != tables.end() &&
                                        child_it->second.has_reference_to(fk.child_column, val_it->second.value())) {
                                        return "Error: cannot update '" + stmt.table_name +
                                               "' — foreign key constraint from '" + fk.child_table +
                                               "(" + fk.child_column + ")' references value '" +
                                               val_it->second.value() + "'";
                                    }
                                }
                            }
                        }
                    }
                }
            }

            // FK validation (child side): if updating a FK column, verify the new
            // value exists in the referenced parent table
            for (const auto& sc : stmt.set_clauses) {
                if (sc.value == "__NULL__") continue;
                for (const auto& col : upd_schema) {
                    if (col.name == sc.column && col.is_foreign_key) {
                        auto ref_it = tables.find(col.ref_table);
                        if (ref_it == tables.end()) {
                            return "Error: referenced table '" + col.ref_table + "' does not exist";
                        }
                        if (!ref_it->second.has_value_in_column(col.ref_column, sc.value)) {
                            return "Error: foreign key violation — value '" + sc.value +
                                   "' does not exist in " + col.ref_table + "(" + col.ref_column + ")";
                        }
                    }
                }
            }

            // Capture undo info before updating
            if (in_transaction) {
                std::vector<float> no_vec;
                auto candidate_rows = it->second.select_rows({"*"}, stmt.where_expr, no_vec, false, -1);
                for (const auto& row : candidate_rows) {
                    auto id_it = row.find("_id");
                    if (id_it == row.end() || !id_it->second.has_value()) continue;
                    size_t row_idx = std::stoull(id_it->second.value());

                    UndoEntry undo;
                    undo.type = UndoType::UPDATE_UNDO;
                    undo.table_name = stmt.table_name;
                    undo.row_index = row_idx;

                    // Capture old values for each SET column
                    for (const auto& sc : stmt.set_clauses) {
                        auto vit = row.find(sc.column);
                        if (vit != row.end()) {
                            undo.old_values[sc.column] = vit->second;
                        } else {
                            undo.old_values[sc.column] = std::nullopt;
                        }

                        // Track pk changes
                        for (const auto& col_def : upd_schema) {
                            if (col_def.name == sc.column && col_def.primary_key) {
                                if (vit != row.end() && vit->second.has_value()) {
                                    undo.old_pk = vit->second.value();
                                }
                                if (sc.value != "__NULL__") {
                                    undo.new_pk = sc.value;
                                }
                            }
                            if (col_def.name == sc.column && col_def.unique) {
                                std::string old_uv = (vit != row.end() && vit->second.has_value()) ? vit->second.value() : "";
                                std::string new_uv = (sc.value != "__NULL__") ? sc.value : "";
                                undo.old_new_unique[col_def.name] = {old_uv, new_uv};
                            }
                        }
                    }

                    undo_log.push_back(std::move(undo));
                }
            }

            int updated = it->second.update_rows(stmt.set_clauses, stmt.where_expr);
            return "Updated " + std::to_string(updated) + " row(s) in '" + stmt.table_name + "'";
        }

        std::string execute_drop(const DropTableStatement& stmt) {
            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }

            if (in_transaction) {
                UndoEntry undo;
                undo.type = UndoType::DROP_TABLE_UNDO;
                undo.table_name = stmt.table_name;
                undo.stashed_table = std::make_unique<Table>(std::move(it->second));
                undo_log.push_back(std::move(undo));
                tables.erase(it);
            } else {
                tables.erase(it);
            }

            return "Dropped table '" + stmt.table_name + "'";
        }

        std::string execute_show(const ShowTablesStatement&) {
            if (tables.empty() && views.empty()) return "(0 tables)";
            std::string output = "Tables:\n";
            for (const auto& [name, table] : tables) {
                output += "  " + name + " (table)\n";
            }
            for (const auto& [name, sel] : views) {
                output += "  " + name + " (view)\n";
            }
            return output;
        }

        std::string execute_describe(const DescribeStatement& stmt) {
            // Check views first
            auto view_it = views.find(stmt.table_name);
            if (view_it != views.end()) {
                auto [view_rows, view_cols] = execute_select_internal(view_it->second);
                std::string output = "View '" + stmt.table_name + "':\n";
                for (const auto& col : view_cols) {
                    output += "  " + col + "\n";
                }
                return output;
            }

            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }
            const auto& schema = it->second.get_schema();
            std::string output = "Table '" + stmt.table_name + "':\n";
            for (const auto& col : schema) {
                output += "  " + col.name + " " + col.type;
                if (col.type == "VECTOR") {
                    output += "(" + std::to_string(col.vector_dims) + ")";
                } else if (col.type == "VARCHAR" && col.varchar_max_len > 0) {
                    output += "(" + std::to_string(col.varchar_max_len) + ")";
                }
                if (col.auto_increment) output += " AUTO_INCREMENT";
                if (col.primary_key) output += " PRIMARY KEY";
                if (col.not_null && !col.primary_key) output += " NOT NULL";
                if (col.unique) output += " UNIQUE";
                if (col.has_default) {
                    output += " DEFAULT " + (col.default_value == "__NULL__" ? "NULL" : col.default_value);
                }
                if (col.is_foreign_key) {
                    output += " REFERENCES " + col.ref_table + "(" + col.ref_column + ")";
                }
                output += "\n";
            }
            // Show indexes if any
            const auto& idxs = it->second.get_indexes();
            if (!idxs.empty()) {
                output += "Indexes:\n";
                for (const auto& [name, idx] : idxs) {
                    output += "  " + name + " ON " + idx.get_column() + "\n";
                }
            }
            return output;
        }

        std::string execute_alter(const AlterTableStatement& stmt) {
            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }

            if (stmt.action == AlterTableStatement::Action::ADD_COLUMN) {
                it->second.alter_add_column(stmt.new_column);

                if (in_transaction) {
                    UndoEntry undo;
                    undo.type = UndoType::ALTER_ADD_UNDO;
                    undo.table_name = stmt.table_name;
                    undo.column_name = stmt.new_column.name;
                    undo_log.push_back(std::move(undo));
                }

                return "Added column '" + stmt.new_column.name + "' to '" + stmt.table_name + "'";
            } else {
                it->second.alter_drop_column(stmt.drop_column);
                return "Dropped column '" + stmt.drop_column + "' from '" + stmt.table_name + "'";
            }
        }

        std::string execute_compound(const CompoundSelectStatement& stmt) {
            auto [left_rows, left_cols] = execute_select_internal(stmt.left);
            auto [right_rows, right_cols] = execute_select_internal(stmt.right);

            // Validate same column count
            if (left_cols.size() != right_cols.size()) {
                return "Error: UNION/INTERSECT/EXCEPT requires same number of columns";
            }

            // Use left column names for output
            std::vector<std::string> col_names = left_cols;

            // Normalize right rows to use left column names
            std::vector<Row> norm_right;
            for (const auto& rrow : right_rows) {
                Row norm;
                for (size_t i = 0; i < right_cols.size(); i++) {
                    auto it = rrow.find(right_cols[i]);
                    if (it != rrow.end()) {
                        norm[left_cols[i]] = it->second;
                    } else {
                        norm[left_cols[i]] = std::nullopt;
                    }
                }
                norm_right.push_back(norm);
            }

            // Helper: build a dedup key from a row
            auto make_key = [&](const Row& row) {
                std::string key;
                for (const auto& col : col_names) {
                    auto it = row.find(col);
                    if (it != row.end() && it->second.has_value()) {
                        key += it->second.value();
                    } else {
                        key += "NULL";
                    }
                    key += "|";
                }
                return key;
            };

            std::vector<Row> results;

            switch (stmt.op) {
                case SetOpType::UNION_ALL: {
                    // Concatenate both result sets
                    results = left_rows;
                    results.insert(results.end(), norm_right.begin(), norm_right.end());
                    break;
                }
                case SetOpType::UNION: {
                    // Concatenate + deduplicate
                    std::unordered_set<std::string> seen;
                    for (const auto& row : left_rows) {
                        std::string key = make_key(row);
                        if (seen.insert(key).second) {
                            results.push_back(row);
                        }
                    }
                    for (const auto& row : norm_right) {
                        std::string key = make_key(row);
                        if (seen.insert(key).second) {
                            results.push_back(row);
                        }
                    }
                    break;
                }
                case SetOpType::INTERSECT: {
                    // Keep rows present in both
                    std::unordered_set<std::string> right_keys;
                    for (const auto& row : norm_right) {
                        right_keys.insert(make_key(row));
                    }
                    std::unordered_set<std::string> seen;
                    for (const auto& row : left_rows) {
                        std::string key = make_key(row);
                        if (right_keys.count(key) && seen.insert(key).second) {
                            results.push_back(row);
                        }
                    }
                    break;
                }
                case SetOpType::EXCEPT: {
                    // Keep rows from left not in right
                    std::unordered_set<std::string> right_keys;
                    for (const auto& row : norm_right) {
                        right_keys.insert(make_key(row));
                    }
                    std::unordered_set<std::string> seen;
                    for (const auto& row : left_rows) {
                        std::string key = make_key(row);
                        if (!right_keys.count(key) && seen.insert(key).second) {
                            results.push_back(row);
                        }
                    }
                    break;
                }
            }

            return format_table(results, col_names);
        }

        std::string execute_create_view(const CreateViewStatement& stmt) {
            if (tables.count(stmt.view_name)) {
                return "Error: a table named '" + stmt.view_name + "' already exists";
            }
            if (views.count(stmt.view_name)) {
                return "Error: view '" + stmt.view_name + "' already exists";
            }
            views[stmt.view_name] = stmt.select_statement;

            if (in_transaction) {
                UndoEntry undo;
                undo.type = UndoType::CREATE_VIEW_UNDO;
                undo.view_name = stmt.view_name;
                undo_log.push_back(std::move(undo));
            }

            return "Created view '" + stmt.view_name + "'";
        }

        std::string execute_drop_view(const DropViewStatement& stmt) {
            auto it = views.find(stmt.view_name);
            if (it == views.end()) {
                return "Error: view '" + stmt.view_name + "' does not exist";
            }

            if (in_transaction) {
                UndoEntry undo;
                undo.type = UndoType::DROP_VIEW_UNDO;
                undo.view_name = stmt.view_name;
                undo.stashed_view = std::make_unique<SelectStatement>(it->second);
                undo_log.push_back(std::move(undo));
            }

            views.erase(it);
            return "Dropped view '" + stmt.view_name + "'";
        }

        std::string execute_truncate(const TruncateStatement& stmt) {
            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }

            if (in_transaction) {
                UndoEntry undo;
                undo.type = UndoType::TRUNCATE_UNDO;
                undo.table_name = stmt.table_name;
                undo.stashed_table = std::make_unique<Table>(std::move(it->second));
                undo_log.push_back(std::move(undo));
                tables.erase(it);
                tables.emplace(stmt.table_name, Table(stmt.table_name, undo_log.back().stashed_table->get_schema()));
            } else {
                auto schema = it->second.get_schema();
                tables.erase(it);
                tables.emplace(stmt.table_name, Table(stmt.table_name, schema));
            }

            return "Truncated table '" + stmt.table_name + "'";
        }

        std::string execute_create_index(const CreateIndexStatement& stmt) {
            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }
            // Find column type from schema
            std::string col_type = "TEXT";
            for (const auto& col : it->second.get_schema()) {
                if (col.name == stmt.column_name) {
                    col_type = col.type;
                    break;
                }
            }
            try {
                it->second.create_index(stmt.index_name, stmt.column_name, col_type);
            } catch (const std::exception& e) {
                return std::string("Error: ") + e.what();
            }

            if (in_transaction) {
                UndoEntry undo;
                undo.type = UndoType::CREATE_INDEX_UNDO;
                undo.table_name = stmt.table_name;
                undo.index_name = stmt.index_name;
                undo_log.push_back(std::move(undo));
            }

            return "Created index '" + stmt.index_name + "' on " + stmt.table_name + "(" + stmt.column_name + ")";
        }

        std::string execute_drop_index(const DropIndexStatement& stmt) {
            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }

            if (in_transaction) {
                // Capture index info before dropping
                const auto& idxs = it->second.get_indexes();
                auto idx_it = idxs.find(stmt.index_name);
                if (idx_it != idxs.end()) {
                    UndoEntry undo;
                    undo.type = UndoType::DROP_INDEX_UNDO;
                    undo.table_name = stmt.table_name;
                    undo.index_name = stmt.index_name;
                    undo.index_column = idx_it->second.get_column();
                    undo.index_col_type = idx_it->second.get_type();
                    undo_log.push_back(std::move(undo));
                }
            }

            try {
                it->second.drop_index(stmt.index_name);
            } catch (const std::exception& e) {
                return std::string("Error: ") + e.what();
            }
            return "Dropped index '" + stmt.index_name + "' from '" + stmt.table_name + "'";
        }

        std::string execute_show_indexes(const ShowIndexesStatement& stmt) {
            auto it = tables.find(stmt.table_name);
            if (it == tables.end()) {
                return "Error: table '" + stmt.table_name + "' does not exist";
            }
            const auto& idxs = it->second.get_indexes();
            if (idxs.empty()) return "(0 indexes)";

            std::string output = "Indexes on '" + stmt.table_name + "':\n";
            for (const auto& [name, idx] : idxs) {
                output += "  " + name + " ON " + idx.get_column() + " (" + idx.get_type() + ", " + std::to_string(idx.size()) + " keys)\n";
            }
            return output;
        }

        // --- Transaction handlers (Phase 26) ---

        std::string execute_begin() {
            if (in_transaction) {
                return "Error: transaction already in progress";
            }
            in_transaction = true;
            undo_log.clear();
            return "BEGIN";
        }

        std::string execute_commit() {
            if (!in_transaction) {
                return "Error: no transaction in progress";
            }
            in_transaction = false;
            undo_log.clear(); // discard undo log — changes are permanent
            return "COMMIT";
        }

        std::string execute_rollback() {
            if (!in_transaction) {
                return "Error: no transaction in progress";
            }
            apply_undo_log();
            in_transaction = false;
            undo_log.clear();
            return "ROLLBACK";
        }

        void apply_undo_log() {
            // Apply in reverse order
            for (int i = (int)undo_log.size() - 1; i >= 0; i--) {
                auto& entry = undo_log[i];
                switch (entry.type) {
                    case UndoType::INSERT_UNDO: {
                        auto it = tables.find(entry.table_name);
                        if (it != tables.end()) {
                            it->second.undo_insert(entry.row_index);
                        }
                        break;
                    }
                    case UndoType::DELETE_UNDO: {
                        auto it = tables.find(entry.table_name);
                        if (it != tables.end()) {
                            it->second.undo_delete(entry.row_index, entry.pk_value, entry.unique_vals_removed);
                        }
                        break;
                    }
                    case UndoType::UPDATE_UNDO: {
                        auto it = tables.find(entry.table_name);
                        if (it != tables.end()) {
                            it->second.undo_update(entry.row_index, entry.old_values,
                                                    entry.old_pk, entry.new_pk, entry.old_new_unique);
                        }
                        break;
                    }
                    case UndoType::CREATE_TABLE_UNDO: {
                        tables.erase(entry.table_name);
                        break;
                    }
                    case UndoType::DROP_TABLE_UNDO: {
                        if (entry.stashed_table) {
                            tables.emplace(entry.table_name, std::move(*entry.stashed_table));
                        }
                        break;
                    }
                    case UndoType::CREATE_VIEW_UNDO: {
                        views.erase(entry.view_name);
                        break;
                    }
                    case UndoType::DROP_VIEW_UNDO: {
                        if (entry.stashed_view) {
                            views[entry.view_name] = *entry.stashed_view;
                        }
                        break;
                    }
                    case UndoType::TRUNCATE_UNDO: {
                        if (entry.stashed_table) {
                            tables.erase(entry.table_name);
                            tables.emplace(entry.table_name, std::move(*entry.stashed_table));
                        }
                        break;
                    }
                    case UndoType::ALTER_ADD_UNDO: {
                        auto it = tables.find(entry.table_name);
                        if (it != tables.end()) {
                            it->second.undo_alter_add_column(entry.column_name);
                        }
                        break;
                    }
                    case UndoType::CREATE_INDEX_UNDO: {
                        auto it = tables.find(entry.table_name);
                        if (it != tables.end()) {
                            try { it->second.drop_index(entry.index_name); } catch (...) {}
                        }
                        break;
                    }
                    case UndoType::DROP_INDEX_UNDO: {
                        auto it = tables.find(entry.table_name);
                        if (it != tables.end()) {
                            try {
                                it->second.create_index(entry.index_name, entry.index_column, entry.index_col_type);
                            } catch (...) {}
                        }
                        break;
                    }
                }
            }
        }
};

#endif
