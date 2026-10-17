#ifndef METADATA_H
#define METADATA_H

#include <string>
#include <vector>
#include <map>
#include "lexer.h"
#include "parser.h"

struct QueryMetadata {
    enum OpType { READ, WRITE, DDL, CONTROL };
    OpType op = READ;
    std::vector<std::string> tables;
    std::map<std::string, std::string> equality_bindings;  // col -> value
    bool is_mutating = false;
    std::string error;  // empty if no parse error

    // Phase 33: cross-shard query support
    std::string order_by_column;
    bool order_by_desc = false;
    int limit = -1;  // -1 = no limit
    std::vector<std::string> group_by_columns;
    bool has_aggregates = false;
    bool has_joins = false;

    struct AggInfo {
        std::string func;    // "COUNT", "SUM", "AVG", "MIN", "MAX", or "" for non-agg
        std::string column;  // "*" or column name
        bool distinct = false;
    };
    std::vector<AggInfo> aggregates;  // one per SELECT expr
};

// Recursively walk a WhereExpr tree and collect leaf conditions where op == "="
inline void walk_where_equality(const WhereExpr& expr, std::map<std::string, std::string>& bindings) {
    switch (expr.type) {
        case WhereExpr::Type::CONDITION:
            if (expr.condition.op == "=") {
                bindings[expr.condition.column] = expr.condition.value;
            }
            break;
        case WhereExpr::Type::AND:
            for (const auto& child : expr.children) {
                walk_where_equality(child, bindings);
            }
            break;
        case WhereExpr::Type::OR:
            // OR conditions don't produce reliable equality bindings for routing
            // e.g. WHERE id = 1 OR id = 2 doesn't pin to a single shard
            break;
        case WhereExpr::Type::NOT:
            // NOT conditions don't produce useful equality bindings
            break;
    }
}

inline QueryMetadata extract_metadata(const std::string& sql) {
    QueryMetadata meta;

    try {
        Lexer lexer(sql);
        auto tokens = lexer.tokenize();
        Parser parser(tokens);

        std::string stmt_type = parser.get_statement_type();

        if (stmt_type == "SELECT") {
            meta.op = QueryMetadata::READ;
            meta.is_mutating = false;

            auto stmt = parser.select();

            // Check for compound SELECT (UNION/INTERSECT/EXCEPT)
            if (parser.has_set_op()) {
                auto compound = parser.compound(std::move(stmt));
                meta.tables.push_back(compound.left.table_name);
                meta.tables.push_back(compound.right.table_name);
                // No equality bindings for compound selects
                return meta;
            }

            meta.tables.push_back(stmt.table_name);
            for (const auto& join : stmt.joins) {
                meta.tables.push_back(join.join_table);
            }

            if (stmt.where_expr.has_value()) {
                walk_where_equality(stmt.where_expr.value(), meta.equality_bindings);
            }

            // Phase 33: populate cross-shard query fields
            meta.order_by_column = stmt.order_by_column;
            meta.order_by_desc = stmt.order_by_desc;
            meta.limit = stmt.limit;
            meta.group_by_columns = stmt.group_by_columns;
            meta.has_aggregates = stmt.has_aggregates;
            meta.has_joins = !stmt.joins.empty();

            for (const auto& expr : stmt.select_exprs) {
                QueryMetadata::AggInfo info;
                if (expr.kind == SelectExprItem::Kind::AGGREGATE) {
                    info.func = expr.aggregate.func;
                    info.column = expr.aggregate.column;
                    info.distinct = expr.aggregate.distinct;
                } else {
                    info.func = "";
                    info.column = expr.display_name;
                    info.distinct = false;
                }
                meta.aggregates.push_back(info);
            }

        } else if (stmt_type == "INSERT") {
            meta.op = QueryMetadata::WRITE;
            meta.is_mutating = true;

            auto stmt = parser.insert();
            meta.tables.push_back(stmt.table_name);

            // Zip columns + first value row into equality bindings
            if (!stmt.from_select && !stmt.value_rows.empty() && !stmt.columns.empty()) {
                const auto& first_row = stmt.value_rows[0];
                for (size_t i = 0; i < stmt.columns.size() && i < first_row.size(); i++) {
                    meta.equality_bindings[stmt.columns[i]] = first_row[i];
                }
            }

        } else if (stmt_type == "UPDATE") {
            meta.op = QueryMetadata::WRITE;
            meta.is_mutating = true;

            auto stmt = parser.update();
            meta.tables.push_back(stmt.table_name);

            if (stmt.where_expr.has_value()) {
                walk_where_equality(stmt.where_expr.value(), meta.equality_bindings);
            }

        } else if (stmt_type == "DELETE") {
            meta.op = QueryMetadata::WRITE;
            meta.is_mutating = true;

            auto stmt = parser.del();
            meta.tables.push_back(stmt.table_name);

            if (stmt.where_expr.has_value()) {
                walk_where_equality(stmt.where_expr.value(), meta.equality_bindings);
            }

        } else if (stmt_type == "CREATE") {
            meta.op = QueryMetadata::DDL;
            meta.is_mutating = true;

            std::string next = parser.peek_next_keyword();
            if (next == "TABLE") {
                auto stmt = parser.create();
                meta.tables.push_back(stmt.table_name);
            } else if (next == "VIEW") {
                auto stmt = parser.create_view();
                meta.tables.push_back(stmt.view_name);
            } else if (next == "INDEX") {
                auto stmt = parser.create_index();
                meta.tables.push_back(stmt.table_name);
            }

        } else if (stmt_type == "DROP") {
            meta.op = QueryMetadata::DDL;
            meta.is_mutating = true;

            std::string next = parser.peek_next_keyword();
            if (next == "TABLE") {
                auto stmt = parser.drop();
                meta.tables.push_back(stmt.table_name);
            } else if (next == "VIEW") {
                auto stmt = parser.drop_view();
                meta.tables.push_back(stmt.view_name);
            } else if (next == "INDEX") {
                auto stmt = parser.drop_index();
                meta.tables.push_back(stmt.table_name);
            }

        } else if (stmt_type == "ALTER") {
            meta.op = QueryMetadata::DDL;
            meta.is_mutating = true;

            auto stmt = parser.alter();
            meta.tables.push_back(stmt.table_name);

        } else if (stmt_type == "TRUNCATE") {
            meta.op = QueryMetadata::DDL;
            meta.is_mutating = true;

            auto stmt = parser.truncate();
            meta.tables.push_back(stmt.table_name);

        } else if (stmt_type == "SHOW") {
            meta.op = QueryMetadata::READ;
            meta.is_mutating = false;

            // Peek to determine SHOW TABLES vs SHOW INDEXES
            std::string next = parser.peek_next_keyword();
            if (next == "INDEXES") {
                auto stmt = parser.show_indexes();
                meta.tables.push_back(stmt.table_name);
            } else {
                parser.show();
                // SHOW TABLES — no specific table
            }

        } else if (stmt_type == "DESCRIBE") {
            meta.op = QueryMetadata::READ;
            meta.is_mutating = false;

            auto stmt = parser.describe();
            meta.tables.push_back(stmt.table_name);

        } else if (stmt_type == "BEGIN") {
            meta.op = QueryMetadata::CONTROL;
            meta.is_mutating = false;
            parser.begin();

        } else if (stmt_type == "COMMIT") {
            meta.op = QueryMetadata::CONTROL;
            meta.is_mutating = false;
            parser.commit();

        } else if (stmt_type == "ROLLBACK") {
            meta.op = QueryMetadata::CONTROL;
            meta.is_mutating = false;
            parser.rollback();

        } else {
            meta.error = "Unknown statement type: " + stmt_type;
        }

    } catch (const std::exception& e) {
        meta.error = e.what();
    } catch (...) {
        meta.error = "Unknown parse error";
    }

    return meta;
}

#endif
