#ifndef PARSER_H
#define PARSER_H
#include <string>
#include <vector>
#include <optional>
#include <memory>
#include <stdexcept>
#include "lexer.h"

// Shared by SELECT, DELETE, UPDATE — any statement with WHERE
// Forward-declare for subquery support
struct SelectStatement;
struct FunctionCall;

struct WhereCondition {
    std::string column;
    std::string op;       // "=", ">", "<", ">=", "<=", "!=", "IS", "IS NOT", "LIKE", "IN", "BETWEEN"
    std::string value;
    std::vector<std::string> in_values;  // for IN (v1, v2, ...)
    std::string value2;                  // for BETWEEN v1 AND v2 (value2 = upper bound)
    bool has_function = false;
    std::shared_ptr<FunctionCall> where_function;  // function on the column side
    bool has_subquery = false;
    std::shared_ptr<SelectStatement> subquery;     // for IN (SELECT ...)
};

// WhereExpr — tree structure for AND/OR/NOT
struct WhereExpr {
    enum class Type { CONDITION, AND, OR, NOT };
    Type type;
    WhereCondition condition;        // leaf — only used when type == CONDITION
    std::vector<WhereExpr> children; // AND/OR: 2+ children, NOT: 1 child

    // Convenience constructors
    static WhereExpr make_condition(WhereCondition cond) {
        WhereExpr e;
        e.type = Type::CONDITION;
        e.condition = std::move(cond);
        return e;
    }
    static WhereExpr make_and(std::vector<WhereExpr> kids) {
        WhereExpr e;
        e.type = Type::AND;
        e.children = std::move(kids);
        return e;
    }
    static WhereExpr make_or(std::vector<WhereExpr> kids) {
        WhereExpr e;
        e.type = Type::OR;
        e.children = std::move(kids);
        return e;
    }
    static WhereExpr make_not(WhereExpr child) {
        WhereExpr e;
        e.type = Type::NOT;
        e.children.push_back(std::move(child));
        return e;
    }
};

// Aggregate expression: COUNT(*), SUM(col), AVG(col), MIN(col), MAX(col)
struct AggregateExpr {
    std::string func;    // "COUNT", "SUM", "AVG", "MIN", "MAX"
    std::string column;  // "*" for COUNT(*), or column name
    bool distinct = false; // COUNT(DISTINCT col)
};

// Built-in function call: UPPER(col), LENGTH(col), SUBSTRING(col, 1, 3), etc.
struct FunctionCall {
    std::string func_name;
    std::vector<std::string> args;
    std::vector<bool> arg_is_literal; // true = literal, false = column ref
};

// Expression in SELECT list — plain column, aggregate, or arithmetic
struct SelectExprItem {
    enum class Kind { COLUMN, AGGREGATE, ARITHMETIC, CASE_EXPR, FUNCTION };
    Kind kind = Kind::COLUMN;

    // For COLUMN
    std::string column;

    // For AGGREGATE
    AggregateExpr aggregate;

    // For ARITHMETIC: left op right
    std::string arith_left;
    std::string arith_op;  // +, -, *, /
    std::string arith_right;

    // For FUNCTION
    FunctionCall function;

    // For CASE
    struct CaseWhen {
        WhereCondition condition;
        std::string result;
    };
    std::vector<CaseWhen> case_whens;
    std::string case_else;

    // Display name (alias or generated)
    std::string display_name;
    std::string alias; // AS alias
};

// JOIN types
enum class JoinType { INNER, LEFT, RIGHT, FULL };

// JOIN table ON t1.col = t2.col
struct JoinClause {
    JoinType type = JoinType::INNER;
    std::string join_table;
    std::string join_table_alias;
    std::string left_table;
    std::string left_column;
    std::string right_table;
    std::string right_column;
};

// SELECT name, age FROM customers WHERE age > 20 ORDER BY age DESC LIMIT 5;
struct SelectStatement {
    std::string table_name;
    std::string table_alias;
    std::vector<std::string> columns;
    std::optional<WhereExpr> where_expr;  // new tree-based WHERE
    int limit = -1;
    std::vector<float> similar_vector;  // populated when SIMILAR([...]) is used
    bool has_similar = false;

    // ORDER BY
    std::string order_by_column;
    bool order_by_desc = false;

    // GROUP BY + aggregates
    std::vector<std::string> group_by_columns;
    std::vector<SelectExprItem> select_exprs;  // parallel to columns
    bool has_aggregates = false;

    // HAVING
    std::optional<WhereExpr> having_expr;

    // DISTINCT
    bool distinct = false;

    // JOINs (supports multiple)
    std::vector<JoinClause> joins;

    // Subquery source: FROM (SELECT ...) AS alias
    bool has_subquery_source = false;
    std::shared_ptr<SelectStatement> subquery_source;
    std::string subquery_alias;
};

// INSERT INTO customers VALUES (1, 'Jim Jones', 25);
struct InsertStatement {
    std::string table_name;
    std::vector<std::string> columns;  // optional column list
    std::vector<std::vector<std::string>> value_rows;  // multi-row support
    bool from_select = false;
    std::shared_ptr<SelectStatement> select_source;  // for INSERT ... SELECT
};

// CREATE TABLE products (id INT, name TEXT, price FLOAT);
struct ColumnDef {
    std::string name;
    std::string type;
    int vector_dims = 0;  // only used when type == "VECTOR"
    int varchar_max_len = 0;  // only used when type == "VARCHAR"
    bool auto_increment = false;

    // Constraints
    bool primary_key = false;
    bool not_null = false;
    bool unique = false;
    bool has_default = false;
    std::string default_value;
    std::string check_expr;

    // Foreign key (set via table-level constraint)
    bool is_foreign_key = false;
    std::string ref_table;
    std::string ref_column;
};

struct CreateTableStatement {
    std::string table_name;
    std::vector<ColumnDef> columns;
};

// DELETE FROM customers WHERE id = 1;
struct DeleteStatement {
    std::string table_name;
    std::optional<WhereExpr> where_expr;
};

// UPDATE customers SET age = 26 WHERE name = 'Jim Jones';
struct SetClause {
    std::string column;
    std::string value;
};

struct UpdateStatement {
    std::string table_name;
    std::vector<SetClause> set_clauses;
    std::optional<WhereExpr> where_expr;
};

// DROP TABLE name;
struct DropTableStatement {
    std::string table_name;
};

// SHOW TABLES;
struct ShowTablesStatement {};

// DESCRIBE table;
struct DescribeStatement {
    std::string table_name;
};

// Set operations
enum class SetOpType { UNION, UNION_ALL, INTERSECT, EXCEPT };

struct CompoundSelectStatement {
    SelectStatement left;
    SetOpType op;
    SelectStatement right;
};

// TRUNCATE TABLE name;
struct TruncateStatement {
    std::string table_name;
};

// ALTER TABLE name ADD COLUMN col TYPE / DROP COLUMN col;
struct AlterTableStatement {
    std::string table_name;
    enum class Action { ADD_COLUMN, DROP_COLUMN };
    Action action;
    ColumnDef new_column;      // for ADD COLUMN
    std::string drop_column;   // for DROP COLUMN
};

// CREATE VIEW name AS SELECT ...;
struct CreateViewStatement {
    std::string view_name;
    SelectStatement select_statement;
};

// DROP VIEW name;
struct DropViewStatement {
    std::string view_name;
};

// CREATE INDEX idx ON table(col);
struct CreateIndexStatement {
    std::string index_name;
    std::string table_name;
    std::string column_name;
};

// DROP INDEX idx ON table;
struct DropIndexStatement {
    std::string index_name;
    std::string table_name;
};

// SHOW INDEXES ON table;
struct ShowIndexesStatement {
    std::string table_name;
};

// Transaction statements
struct BeginStatement {};
struct CommitStatement {};
struct RollbackStatement {};

class Parser {
    private:
        std::vector<Token> tokens;
        size_t pos;

        // Return the current token without advancing
        Token current_token() {
            if (pos >= tokens.size()) return {TokenType::END_OF_INPUT, ""};
            return tokens[pos];
        }

        // Move to the next token
        void advance() {
            if (pos < tokens.size()) pos++;
        }

        // Expect a specific token type and value — advance if it matches, throw if not
        // If value is empty, any value of that type is accepted
        Token expect(TokenType type, const std::string& value = "") {
            Token t = current_token();
            if (t.type != type || (!value.empty() && t.value != value)) {
                throw std::runtime_error(
                    "Parse error: expected '" + value + "' but got '" + t.value + "'"
                );
            }
            advance();
            return t;
        }

        // --- WHERE expression parsing: OR (lowest) → AND → NOT → condition (highest) ---

        // parse_or_expr: condition (OR condition)*
        WhereExpr parse_or_expr() {
            WhereExpr left = parse_and_expr();

            while (current_token().type == TokenType::KEYWORD && current_token().value == "OR") {
                advance(); // consume OR
                WhereExpr right = parse_and_expr();
                left = WhereExpr::make_or({std::move(left), std::move(right)});
            }
            return left;
        }

        // parse_and_expr: not_expr (AND not_expr)*
        WhereExpr parse_and_expr() {
            WhereExpr left = parse_not_expr();

            while (current_token().type == TokenType::KEYWORD && current_token().value == "AND") {
                advance(); // consume AND
                WhereExpr right = parse_not_expr();
                left = WhereExpr::make_and({std::move(left), std::move(right)});
            }
            return left;
        }

        // parse_not_expr: [NOT] primary_condition
        WhereExpr parse_not_expr() {
            if (current_token().type == TokenType::KEYWORD && current_token().value == "NOT") {
                advance(); // consume NOT
                WhereExpr child = parse_not_expr();
                return WhereExpr::make_not(std::move(child));
            }
            return parse_primary_condition();
        }

        // parse_primary_condition: parenthesized expression or leaf condition (including SIMILAR)
        WhereExpr parse_primary_condition() {
            // EXISTS (SELECT ...)
            if (current_token().type == TokenType::KEYWORD && current_token().value == "EXISTS") {
                advance(); // consume EXISTS
                expect(TokenType::PUNCTUATION, "(");
                WhereCondition cond;
                cond.column = "__exists__";
                cond.op = "EXISTS";
                cond.has_subquery = true;
                cond.subquery = std::make_shared<SelectStatement>(parse_select());
                expect(TokenType::PUNCTUATION, ")");
                return WhereExpr::make_condition(std::move(cond));
            }

            // Parenthesized sub-expression
            if (current_token().type == TokenType::PUNCTUATION && current_token().value == "(") {
                advance(); // skip (
                WhereExpr expr = parse_or_expr();
                expect(TokenType::PUNCTUATION, ")");
                return expr;
            }

            // SIMILAR([...]) — vector search condition (not a real WHERE condition)
            if (current_token().type == TokenType::KEYWORD && current_token().value == "SIMILAR") {
                // Return a sentinel condition — the caller (parse_select) handles similar_vector
                // We need to parse it here but signal it differently
                WhereCondition cond;
                cond.column = "__similar__";
                cond.op = "SIMILAR";
                advance(); // consume SIMILAR
                expect(TokenType::PUNCTUATION, "(");
                expect(TokenType::PUNCTUATION, "[");
                std::string vec_str;
                while (!(current_token().type == TokenType::PUNCTUATION && current_token().value == "]")) {
                    if (current_token().type == TokenType::NUMBER_LIT) {
                        if (!vec_str.empty()) vec_str += ",";
                        vec_str += current_token().value;
                    }
                    advance();
                }
                advance(); // skip ]
                expect(TokenType::PUNCTUATION, ")");
                cond.value = vec_str; // store as comma-separated floats
                return WhereExpr::make_condition(std::move(cond));
            }

            // Regular condition: column op value / IS NULL / IS NOT NULL / LIKE / IN / BETWEEN
            WhereCondition cond;

            // Check if column side is a function call
            if (current_token().type == TokenType::KEYWORD && is_builtin_function(current_token().value)) {
                FunctionCall fc = parse_function_call();
                cond.has_function = true;
                cond.where_function = std::make_shared<FunctionCall>(fc);
                cond.column = fc.func_name + "(...)"; // placeholder for display
            } else {
                cond.column = parse_column_name();
            }

            // Check for IS [NOT] NULL
            if (current_token().type == TokenType::KEYWORD && current_token().value == "IS") {
                advance(); // consume IS
                if (current_token().type == TokenType::KEYWORD && current_token().value == "NOT") {
                    advance(); // consume NOT
                    expect(TokenType::KEYWORD, "NULL");
                    cond.op = "IS NOT";
                    cond.value = "NULL";
                } else {
                    expect(TokenType::KEYWORD, "NULL");
                    cond.op = "IS";
                    cond.value = "NULL";
                }
                return WhereExpr::make_condition(std::move(cond));
            }

            // Check for NOT LIKE / NOT IN / NOT BETWEEN
            bool negated = false;
            if (current_token().type == TokenType::KEYWORD && current_token().value == "NOT") {
                negated = true;
                advance();
            }

            // LIKE 'pattern'
            if (current_token().type == TokenType::KEYWORD && current_token().value == "LIKE") {
                advance(); // consume LIKE
                cond.op = "LIKE";
                cond.value = expect(TokenType::STRING_LIT).value;
                WhereExpr expr = WhereExpr::make_condition(std::move(cond));
                if (negated) return WhereExpr::make_not(std::move(expr));
                return expr;
            }

            // IN (v1, v2, ...) or IN (SELECT ...)
            if (current_token().type == TokenType::KEYWORD && current_token().value == "IN") {
                advance(); // consume IN
                expect(TokenType::PUNCTUATION, "(");

                // Check for subquery: IN (SELECT ...)
                if (current_token().type == TokenType::KEYWORD && current_token().value == "SELECT") {
                    cond.op = "IN";
                    cond.has_subquery = true;
                    cond.subquery = std::make_shared<SelectStatement>(parse_select());
                    expect(TokenType::PUNCTUATION, ")");
                    WhereExpr expr = WhereExpr::make_condition(std::move(cond));
                    if (negated) return WhereExpr::make_not(std::move(expr));
                    return expr;
                }

                // Regular IN list
                cond.op = "IN";
                while (!(current_token().type == TokenType::PUNCTUATION && current_token().value == ")")) {
                    Token val = current_token();
                    if (val.type == TokenType::NUMBER_LIT || val.type == TokenType::STRING_LIT || val.type == TokenType::IDENTIFIER) {
                        cond.in_values.push_back(val.value);
                    }
                    advance(); // skip value or comma
                }
                expect(TokenType::PUNCTUATION, ")");
                WhereExpr expr = WhereExpr::make_condition(std::move(cond));
                if (negated) return WhereExpr::make_not(std::move(expr));
                return expr;
            }

            // BETWEEN v1 AND v2
            if (current_token().type == TokenType::KEYWORD && current_token().value == "BETWEEN") {
                advance(); // consume BETWEEN
                cond.op = "BETWEEN";
                Token v1 = current_token();
                cond.value = v1.value;
                advance();
                expect(TokenType::KEYWORD, "AND");
                Token v2 = current_token();
                cond.value2 = v2.value;
                advance();
                WhereExpr expr = WhereExpr::make_condition(std::move(cond));
                if (negated) return WhereExpr::make_not(std::move(expr));
                return expr;
            }

            // If we had NOT but none of the above matched, it's an error
            if (negated) {
                throw std::runtime_error("Parse error: expected LIKE, IN, or BETWEEN after NOT");
            }

            // Standard comparison operator: =, !=, <, >, <=, >=
            cond.op = expect(TokenType::OPERATOR).value;

            // Value can be a number, string, identifier, or NULL
            Token val = current_token();
            if (val.type == TokenType::NUMBER_LIT ||
                val.type == TokenType::STRING_LIT ||
                val.type == TokenType::IDENTIFIER) {
                cond.value = val.value;
                advance();
            } else if (val.type == TokenType::KEYWORD && val.value == "NULL") {
                cond.value = "NULL";
                advance();
            } else if (val.type == TokenType::KEYWORD && (val.value == "TRUE" || val.value == "FALSE")) {
                cond.value = val.value;
                advance();
            } else {
                throw std::runtime_error("Parse error: expected value after operator");
            }

            return WhereExpr::make_condition(std::move(cond));
        }

        // Parse WHERE clause — returns a WhereExpr tree
        WhereExpr parse_where() {
            expect(TokenType::KEYWORD, "WHERE");
            return parse_or_expr();
        }

        // SELECT [DISTINCT] [columns | aggregates] FROM table
        // [INNER] JOIN table ON t1.col = t2.col
        // [WHERE conditions | SIMILAR(...)]
        // [GROUP BY columns]
        // [HAVING conditions]
        // [ORDER BY column [ASC|DESC]]
        // [LIMIT n]
        SelectStatement parse_select() {
            SelectStatement stmt;
            expect(TokenType::KEYWORD, "SELECT");

            // Optional DISTINCT
            if (current_token().type == TokenType::KEYWORD && current_token().value == "DISTINCT") {
                stmt.distinct = true;
                advance();
            }

            // Parse column list: *, identifiers, dotted names, aggregate functions, CASE, arithmetic
            if (current_token().type == TokenType::OPERATOR && current_token().value == "*") {
                stmt.columns.push_back("*");
                SelectExprItem item;
                item.kind = SelectExprItem::Kind::COLUMN;
                item.column = "*";
                item.display_name = "*";
                stmt.select_exprs.push_back(item);
                advance();
            } else {
                while (true) {
                    Token t = current_token();
                    // Check for CASE WHEN
                    if (t.type == TokenType::KEYWORD && t.value == "CASE") {
                        SelectExprItem item;
                        item.kind = SelectExprItem::Kind::CASE_EXPR;
                        advance(); // consume CASE
                        while (current_token().type == TokenType::KEYWORD && current_token().value == "WHEN") {
                            advance(); // consume WHEN
                            // Parse simple condition: col op value
                            SelectExprItem::CaseWhen cw;
                            cw.condition.column = parse_column_name();
                            cw.condition.op = expect(TokenType::OPERATOR).value;
                            Token cv = current_token();
                            cw.condition.value = cv.value;
                            advance();
                            expect(TokenType::KEYWORD, "THEN");
                            Token rv = current_token();
                            cw.result = rv.value;
                            advance();
                            item.case_whens.push_back(cw);
                        }
                        if (current_token().type == TokenType::KEYWORD && current_token().value == "ELSE") {
                            advance();
                            item.case_else = current_token().value;
                            advance();
                        }
                        expect(TokenType::KEYWORD, "END");
                        item.display_name = "CASE";
                        // Check for alias
                        if (current_token().type == TokenType::KEYWORD && current_token().value == "AS") {
                            advance();
                            item.alias = expect(TokenType::IDENTIFIER).value;
                            item.display_name = item.alias;
                        }
                        stmt.columns.push_back(item.display_name);
                        stmt.select_exprs.push_back(item);
                    }
                    // Check for built-in function: UPPER, LOWER, LENGTH, etc.
                    else if (t.type == TokenType::KEYWORD && is_builtin_function(t.value)) {
                        SelectExprItem item;
                        item.kind = SelectExprItem::Kind::FUNCTION;
                        item.function = parse_function_call();
                        // Build display name
                        std::string display = item.function.func_name + "(";
                        for (size_t fi = 0; fi < item.function.args.size(); fi++) {
                            if (fi > 0) display += ", ";
                            display += item.function.args[fi];
                        }
                        display += ")";
                        item.display_name = display;
                        // Check for alias
                        if (current_token().type == TokenType::KEYWORD && current_token().value == "AS") {
                            advance();
                            item.alias = expect(TokenType::IDENTIFIER).value;
                            item.display_name = item.alias;
                        }
                        stmt.columns.push_back(item.display_name);
                        stmt.select_exprs.push_back(item);
                    }
                    // Check for aggregate function: COUNT, SUM, AVG, MIN, MAX
                    else if (t.type == TokenType::KEYWORD &&
                        (t.value == "COUNT" || t.value == "SUM" || t.value == "AVG" ||
                         t.value == "MIN" || t.value == "MAX")) {
                        std::string func = t.value;
                        advance(); // consume function name
                        expect(TokenType::PUNCTUATION, "(");

                        SelectExprItem item;
                        item.kind = SelectExprItem::Kind::AGGREGATE;
                        item.aggregate.func = func;

                        // Check for DISTINCT inside aggregate
                        if (current_token().type == TokenType::KEYWORD && current_token().value == "DISTINCT") {
                            item.aggregate.distinct = true;
                            advance();
                        }

                        std::string col;
                        if (current_token().type == TokenType::OPERATOR && current_token().value == "*") {
                            col = "*";
                            advance();
                        } else {
                            col = parse_column_name();
                        }
                        expect(TokenType::PUNCTUATION, ")");

                        item.aggregate.column = col;
                        std::string display = func + "(" + (item.aggregate.distinct ? "DISTINCT " : "") + col + ")";
                        item.display_name = display;

                        // Check for alias
                        if (current_token().type == TokenType::KEYWORD && current_token().value == "AS") {
                            advance();
                            item.alias = expect(TokenType::IDENTIFIER).value;
                            item.display_name = item.alias;
                        }

                        stmt.columns.push_back(item.display_name);
                        stmt.select_exprs.push_back(item);
                        stmt.has_aggregates = true;
                    } else {
                        // Plain column name (possibly dotted) — might be arithmetic
                        std::string col = parse_column_name();

                        // Check for arithmetic: col +|-|*|/ col_or_literal
                        if (current_token().type == TokenType::OPERATOR &&
                            (current_token().value == "+" || current_token().value == "-" ||
                             current_token().value == "*" || current_token().value == "/" ||
                             current_token().value == "%")) {
                            SelectExprItem item;
                            item.kind = SelectExprItem::Kind::ARITHMETIC;
                            item.arith_left = col;
                            item.arith_op = current_token().value;
                            advance();
                            // Right side: number or column
                            Token rt = current_token();
                            if (rt.type == TokenType::NUMBER_LIT) {
                                item.arith_right = rt.value;
                                advance();
                            } else {
                                item.arith_right = parse_column_name();
                            }
                            item.display_name = col + " " + item.arith_op + " " + item.arith_right;

                            // Check for alias
                            if (current_token().type == TokenType::KEYWORD && current_token().value == "AS") {
                                advance();
                                item.alias = expect(TokenType::IDENTIFIER).value;
                                item.display_name = item.alias;
                            }
                            stmt.columns.push_back(item.display_name);
                            stmt.select_exprs.push_back(item);
                        } else {
                            SelectExprItem item;
                            item.kind = SelectExprItem::Kind::COLUMN;
                            item.column = col;
                            item.display_name = col;

                            // Check for alias
                            if (current_token().type == TokenType::KEYWORD && current_token().value == "AS") {
                                advance();
                                item.alias = expect(TokenType::IDENTIFIER).value;
                                item.display_name = item.alias;
                            }
                            stmt.columns.push_back(item.display_name);
                            stmt.select_exprs.push_back(item);
                        }
                    }

                    if (current_token().type == TokenType::PUNCTUATION && current_token().value == ",") {
                        advance(); // skip comma
                    } else {
                        break;
                    }
                }
            }

            expect(TokenType::KEYWORD, "FROM");

            // FROM (SELECT ...) AS alias — subquery source
            if (current_token().type == TokenType::PUNCTUATION && current_token().value == "(") {
                advance(); // skip (
                if (current_token().type == TokenType::KEYWORD && current_token().value == "SELECT") {
                    stmt.has_subquery_source = true;
                    stmt.subquery_source = std::make_shared<SelectStatement>(parse_select());
                    expect(TokenType::PUNCTUATION, ")");
                    // Alias is required for subquery sources
                    if (current_token().type == TokenType::KEYWORD && current_token().value == "AS") {
                        advance();
                    }
                    stmt.subquery_alias = expect(TokenType::IDENTIFIER).value;
                    stmt.table_name = stmt.subquery_alias; // use alias as virtual table name
                } else {
                    throw std::runtime_error("Parse error: expected SELECT after FROM (");
                }
            } else {
                stmt.table_name = expect(TokenType::IDENTIFIER).value;

                // Dotted table name (e.g. INFORMATION_SCHEMA.TABLES)
                if (current_token().type == TokenType::PUNCTUATION && current_token().value == ".") {
                    advance(); // consume '.'
                    // Next token may be KEYWORD (e.g. TABLES) or IDENTIFIER (e.g. COLUMNS)
                    Token next = current_token();
                    if (next.type == TokenType::KEYWORD || next.type == TokenType::IDENTIFIER) {
                        stmt.table_name += "." + next.value;
                        advance();
                    } else {
                        throw std::runtime_error("Parse error: expected table name after '.'");
                    }
                }

                // Optional table alias
                if (current_token().type == TokenType::KEYWORD && current_token().value == "AS") {
                    advance();
                    stmt.table_alias = expect(TokenType::IDENTIFIER).value;
                } else if (current_token().type == TokenType::IDENTIFIER &&
                           // Don't consume keywords that look like identifiers
                           current_token().value != "WHERE" && current_token().value != "JOIN" &&
                           current_token().value != "INNER" && current_token().value != "LEFT" &&
                           current_token().value != "RIGHT" && current_token().value != "FULL" &&
                           current_token().value != "ORDER" &&
                           current_token().value != "GROUP" && current_token().value != "LIMIT" &&
                           current_token().value != "HAVING") {
                    // Implicit alias (no AS keyword) — only if it's actually an identifier
                    // Be careful: this could be ambiguous. Only do it if we see IDENTIFIER type.
                    // Actually this is fragile. Let's only support AS alias.
                }
            }

            // Optional JOIN clauses — supports multiple, and LEFT/RIGHT/FULL/INNER
            while (current_token().type == TokenType::KEYWORD &&
                   (current_token().value == "JOIN" || current_token().value == "INNER" ||
                    current_token().value == "LEFT" || current_token().value == "RIGHT" ||
                    current_token().value == "FULL")) {
                JoinClause jc;

                // Determine join type
                if (current_token().value == "LEFT") {
                    jc.type = JoinType::LEFT;
                    advance();
                    if (current_token().type == TokenType::KEYWORD && current_token().value == "OUTER") advance();
                } else if (current_token().value == "RIGHT") {
                    jc.type = JoinType::RIGHT;
                    advance();
                    if (current_token().type == TokenType::KEYWORD && current_token().value == "OUTER") advance();
                } else if (current_token().value == "FULL") {
                    jc.type = JoinType::FULL;
                    advance();
                    if (current_token().type == TokenType::KEYWORD && current_token().value == "OUTER") advance();
                } else if (current_token().value == "INNER") {
                    jc.type = JoinType::INNER;
                    advance();
                }

                expect(TokenType::KEYWORD, "JOIN");
                jc.join_table = expect(TokenType::IDENTIFIER).value;

                // Optional join table alias
                if (current_token().type == TokenType::KEYWORD && current_token().value == "AS") {
                    advance();
                    jc.join_table_alias = expect(TokenType::IDENTIFIER).value;
                }

                expect(TokenType::KEYWORD, "ON");

                // left_table.left_column = right_table.right_column
                jc.left_table = expect(TokenType::IDENTIFIER).value;
                expect(TokenType::PUNCTUATION, ".");
                jc.left_column = expect(TokenType::IDENTIFIER).value;
                expect(TokenType::OPERATOR, "=");
                jc.right_table = expect(TokenType::IDENTIFIER).value;
                expect(TokenType::PUNCTUATION, ".");
                jc.right_column = expect(TokenType::IDENTIFIER).value;

                stmt.joins.push_back(jc);
            }

            // Optional WHERE
            if (current_token().type == TokenType::KEYWORD && current_token().value == "WHERE") {
                advance(); // consume WHERE
                WhereExpr expr = parse_or_expr();
                // Extract SIMILAR vector from the tree if present
                extract_similar(expr, stmt);
                stmt.where_expr = std::move(expr);
            }

            // Optional GROUP BY
            if (current_token().type == TokenType::KEYWORD && current_token().value == "GROUP") {
                advance(); // consume GROUP
                expect(TokenType::KEYWORD, "BY");
                stmt.group_by_columns.push_back(parse_column_name());
                while (current_token().type == TokenType::PUNCTUATION && current_token().value == ",") {
                    advance(); // skip comma
                    stmt.group_by_columns.push_back(parse_column_name());
                }
            }

            // Optional HAVING
            if (current_token().type == TokenType::KEYWORD && current_token().value == "HAVING") {
                advance(); // consume HAVING
                stmt.having_expr = parse_or_expr();
            }

            // Optional ORDER BY column [ASC|DESC]
            if (current_token().type == TokenType::KEYWORD && current_token().value == "ORDER") {
                advance(); // consume ORDER
                expect(TokenType::KEYWORD, "BY");
                stmt.order_by_column = parse_column_name();
                // Default is ASC
                if (current_token().type == TokenType::KEYWORD && current_token().value == "DESC") {
                    stmt.order_by_desc = true;
                    advance();
                } else if (current_token().type == TokenType::KEYWORD && current_token().value == "ASC") {
                    advance();
                }
            }

            // Optional LIMIT
            if (current_token().type == TokenType::KEYWORD && current_token().value == "LIMIT") {
                advance();
                stmt.limit = std::stoi(expect(TokenType::NUMBER_LIT).value);
            }

            return stmt;
        }

        // Extract SIMILAR(...) conditions from the WhereExpr tree and set them on the SelectStatement
        void extract_similar(WhereExpr& expr, SelectStatement& stmt) {
            if (expr.type == WhereExpr::Type::CONDITION) {
                if (expr.condition.op == "SIMILAR") {
                    // Parse the comma-separated floats
                    std::stringstream ss(expr.condition.value);
                    std::string token;
                    while (std::getline(ss, token, ',')) {
                        stmt.similar_vector.push_back(std::stof(token));
                    }
                    stmt.has_similar = true;
                }
            } else {
                for (auto& child : expr.children) {
                    extract_similar(child, stmt);
                }
            }
        }

        // INSERT INTO table [(col1, col2)] VALUES (val1, val2, ...) [, (val3, val4, ...)];
        InsertStatement parse_insert() {
            InsertStatement stmt;
            expect(TokenType::KEYWORD, "INSERT");
            expect(TokenType::KEYWORD, "INTO");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;

            // Optional column list: (col1, col2, ...)
            if (current_token().type == TokenType::PUNCTUATION && current_token().value == "(") {
                advance(); // skip (
                while (!(current_token().type == TokenType::PUNCTUATION && current_token().value == ")")) {
                    if (current_token().type == TokenType::IDENTIFIER) {
                        stmt.columns.push_back(current_token().value);
                    }
                    advance(); // skip identifier or comma
                }
                expect(TokenType::PUNCTUATION, ")");
            }

            // INSERT ... SELECT or INSERT ... VALUES
            if (current_token().type == TokenType::KEYWORD && current_token().value == "SELECT") {
                stmt.from_select = true;
                stmt.select_source = std::make_shared<SelectStatement>(parse_select());
                return stmt;
            }

            expect(TokenType::KEYWORD, "VALUES");

            // Parse one or more value rows: (v1, v2, ...) [, (v3, v4, ...)]
            while (true) {
                expect(TokenType::PUNCTUATION, "(");
                std::vector<std::string> values;

                while (current_token().type != TokenType::PUNCTUATION || current_token().value != ")") {
                    Token val = current_token();

                    if (val.type == TokenType::PUNCTUATION && val.value == "[") {
                        // Vector literal: [0.1, 0.2, -0.3, ...]
                        advance(); // skip [
                        std::string vec_str = "[";
                        while (!(current_token().type == TokenType::PUNCTUATION && current_token().value == "]")) {
                            if (current_token().type == TokenType::PUNCTUATION && current_token().value == ",") {
                                vec_str += ",";
                            } else {
                                vec_str += current_token().value;
                            }
                            advance();
                        }
                        vec_str += "]";
                        advance(); // skip ]
                        values.push_back(vec_str);
                    } else if (val.type == TokenType::KEYWORD && val.value == "NULL") {
                        values.push_back("__NULL__");
                        advance();
                    } else if (val.type == TokenType::KEYWORD && (val.value == "TRUE" || val.value == "FALSE")) {
                        values.push_back(val.value);
                        advance();
                    } else if (val.type == TokenType::KEYWORD && val.value == "DEFAULT") {
                        values.push_back("__DEFAULT__");
                        advance();
                    } else if (val.type == TokenType::NUMBER_LIT || val.type == TokenType::STRING_LIT) {
                        values.push_back(val.value);
                        advance();
                    } else {
                        advance(); // skip commas
                    }
                }

                expect(TokenType::PUNCTUATION, ")");
                stmt.value_rows.push_back(std::move(values));

                // Check for more value rows
                if (current_token().type == TokenType::PUNCTUATION && current_token().value == ",") {
                    advance(); // skip comma between rows
                } else {
                    break;
                }
            }

            return stmt;
        }

        // CREATE TABLE name (col1 TYPE [constraints], col2 TYPE, ...);
        CreateTableStatement parse_create() {
            CreateTableStatement stmt;
            expect(TokenType::KEYWORD, "CREATE");
            expect(TokenType::KEYWORD, "TABLE");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;

            expect(TokenType::PUNCTUATION, "(");

            // Parse column definitions and table-level constraints
            while (true) {
                // Check for table-level constraints: PRIMARY KEY, FOREIGN KEY, UNIQUE, CHECK
                if (current_token().type == TokenType::KEYWORD && current_token().value == "PRIMARY") {
                    // PRIMARY KEY (col)
                    advance(); // consume PRIMARY
                    expect(TokenType::KEYWORD, "KEY");
                    expect(TokenType::PUNCTUATION, "(");
                    std::string pk_col = expect(TokenType::IDENTIFIER).value;
                    expect(TokenType::PUNCTUATION, ")");
                    // Find the column and mark it
                    for (auto& col : stmt.columns) {
                        if (col.name == pk_col) {
                            col.primary_key = true;
                            col.not_null = true;
                            break;
                        }
                    }
                } else if (current_token().type == TokenType::KEYWORD && current_token().value == "FOREIGN") {
                    // FOREIGN KEY (col) REFERENCES table(col)
                    advance(); // consume FOREIGN
                    expect(TokenType::KEYWORD, "KEY");
                    expect(TokenType::PUNCTUATION, "(");
                    std::string fk_col = expect(TokenType::IDENTIFIER).value;
                    expect(TokenType::PUNCTUATION, ")");
                    expect(TokenType::KEYWORD, "REFERENCES");
                    std::string ref_table = expect(TokenType::IDENTIFIER).value;
                    expect(TokenType::PUNCTUATION, "(");
                    std::string ref_col = expect(TokenType::IDENTIFIER).value;
                    expect(TokenType::PUNCTUATION, ")");
                    for (auto& col : stmt.columns) {
                        if (col.name == fk_col) {
                            col.is_foreign_key = true;
                            col.ref_table = ref_table;
                            col.ref_column = ref_col;
                            break;
                        }
                    }
                } else if (current_token().type == TokenType::KEYWORD && current_token().value == "UNIQUE") {
                    // UNIQUE (col)
                    advance();
                    expect(TokenType::PUNCTUATION, "(");
                    std::string u_col = expect(TokenType::IDENTIFIER).value;
                    expect(TokenType::PUNCTUATION, ")");
                    for (auto& col : stmt.columns) {
                        if (col.name == u_col) {
                            col.unique = true;
                            break;
                        }
                    }
                } else if (current_token().type == TokenType::KEYWORD && current_token().value == "CHECK") {
                    // CHECK (expr) — skip for now, table-level
                    advance();
                    expect(TokenType::PUNCTUATION, "(");
                    // Consume everything until matching )
                    int depth = 1;
                    while (depth > 0) {
                        if (current_token().value == "(") depth++;
                        else if (current_token().value == ")") depth--;
                        if (depth > 0) advance();
                    }
                    expect(TokenType::PUNCTUATION, ")");
                } else {
                    // Column definition
                    ColumnDef col;
                    col.name = expect(TokenType::IDENTIFIER).value;
                    col.type = expect(TokenType::KEYWORD).value;  // INT, TEXT, FLOAT, VECTOR, BOOLEAN

                    // VECTOR(128) — parse the dimensions
                    if (col.type == "VECTOR") {
                        expect(TokenType::PUNCTUATION, "(");
                        col.vector_dims = std::stoi(expect(TokenType::NUMBER_LIT).value);
                        expect(TokenType::PUNCTUATION, ")");
                    }

                    // VARCHAR(n) — parse the max length
                    if (col.type == "VARCHAR") {
                        expect(TokenType::PUNCTUATION, "(");
                        col.varchar_max_len = std::stoi(expect(TokenType::NUMBER_LIT).value);
                        expect(TokenType::PUNCTUATION, ")");
                    }

                    // Parse inline constraints
                    while (true) {
                        if (current_token().type == TokenType::KEYWORD && current_token().value == "PRIMARY") {
                            advance(); // consume PRIMARY
                            expect(TokenType::KEYWORD, "KEY");
                            col.primary_key = true;
                            col.not_null = true; // PK implies NOT NULL
                        } else if (current_token().type == TokenType::KEYWORD && current_token().value == "NOT") {
                            advance(); // consume NOT
                            expect(TokenType::KEYWORD, "NULL");
                            col.not_null = true;
                        } else if (current_token().type == TokenType::KEYWORD && current_token().value == "UNIQUE") {
                            advance();
                            col.unique = true;
                        } else if (current_token().type == TokenType::KEYWORD && current_token().value == "DEFAULT") {
                            advance();
                            col.has_default = true;
                            Token dv = current_token();
                            if (dv.type == TokenType::KEYWORD && dv.value == "NULL") {
                                col.default_value = "__NULL__";
                            } else {
                                col.default_value = dv.value;
                            }
                            advance();
                        } else if (current_token().type == TokenType::KEYWORD && current_token().value == "CHECK") {
                            advance();
                            expect(TokenType::PUNCTUATION, "(");
                            // Parse simple check: col op value
                            std::string check_str;
                            int depth = 1;
                            while (depth > 0) {
                                if (current_token().value == "(") depth++;
                                else if (current_token().value == ")") { depth--; if (depth == 0) break; }
                                check_str += current_token().value + " ";
                                advance();
                            }
                            expect(TokenType::PUNCTUATION, ")");
                            col.check_expr = check_str;
                        } else if (current_token().type == TokenType::KEYWORD && current_token().value == "AUTO_INCREMENT") {
                            advance();
                            col.auto_increment = true;
                        } else if (current_token().type == TokenType::KEYWORD && current_token().value == "REFERENCES") {
                            advance(); // consume REFERENCES
                            col.is_foreign_key = true;
                            col.ref_table = expect(TokenType::IDENTIFIER).value;
                            expect(TokenType::PUNCTUATION, "(");
                            col.ref_column = expect(TokenType::IDENTIFIER).value;
                            expect(TokenType::PUNCTUATION, ")");
                        } else {
                            break;
                        }
                    }

                    stmt.columns.push_back(col);
                }

                if (current_token().type == TokenType::PUNCTUATION && current_token().value == ",") {
                    advance(); // skip comma
                } else {
                    break;
                }
            }

            expect(TokenType::PUNCTUATION, ")");
            return stmt;
        }

        // DELETE FROM table WHERE ...;
        DeleteStatement parse_delete() {
            DeleteStatement stmt;
            expect(TokenType::KEYWORD, "DELETE");
            expect(TokenType::KEYWORD, "FROM");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;

            if (current_token().type == TokenType::KEYWORD && current_token().value == "WHERE") {
                stmt.where_expr = parse_where();
            }

            return stmt;
        }

        // DROP TABLE name;
        DropTableStatement parse_drop() {
            DropTableStatement stmt;
            expect(TokenType::KEYWORD, "DROP");
            expect(TokenType::KEYWORD, "TABLE");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;
            return stmt;
        }

        // SHOW TABLES;
        ShowTablesStatement parse_show() {
            expect(TokenType::KEYWORD, "SHOW");
            expect(TokenType::KEYWORD, "TABLES");
            return ShowTablesStatement{};
        }

        // DESCRIBE table;
        DescribeStatement parse_describe() {
            DescribeStatement stmt;
            expect(TokenType::KEYWORD, "DESCRIBE");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;
            return stmt;
        }

        // ALTER TABLE name ADD COLUMN col TYPE / DROP COLUMN col;
        AlterTableStatement parse_alter() {
            AlterTableStatement stmt;
            expect(TokenType::KEYWORD, "ALTER");
            expect(TokenType::KEYWORD, "TABLE");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;

            if (current_token().type == TokenType::KEYWORD && current_token().value == "ADD") {
                advance(); // consume ADD
                if (current_token().type == TokenType::KEYWORD && current_token().value == "COLUMN") {
                    advance(); // consume optional COLUMN
                }
                stmt.action = AlterTableStatement::Action::ADD_COLUMN;
                stmt.new_column.name = expect(TokenType::IDENTIFIER).value;
                stmt.new_column.type = expect(TokenType::KEYWORD).value;
                if (stmt.new_column.type == "VECTOR") {
                    expect(TokenType::PUNCTUATION, "(");
                    stmt.new_column.vector_dims = std::stoi(expect(TokenType::NUMBER_LIT).value);
                    expect(TokenType::PUNCTUATION, ")");
                } else if (stmt.new_column.type == "VARCHAR") {
                    expect(TokenType::PUNCTUATION, "(");
                    stmt.new_column.varchar_max_len = std::stoi(expect(TokenType::NUMBER_LIT).value);
                    expect(TokenType::PUNCTUATION, ")");
                }
                // Parse optional inline constraints
                while (true) {
                    if (current_token().type == TokenType::KEYWORD && current_token().value == "NOT") {
                        advance(); expect(TokenType::KEYWORD, "NULL");
                        stmt.new_column.not_null = true;
                    } else if (current_token().type == TokenType::KEYWORD && current_token().value == "DEFAULT") {
                        advance();
                        stmt.new_column.has_default = true;
                        Token dv = current_token();
                        if (dv.type == TokenType::KEYWORD && dv.value == "NULL") {
                            stmt.new_column.default_value = "__NULL__";
                        } else {
                            stmt.new_column.default_value = dv.value;
                        }
                        advance();
                    } else {
                        break;
                    }
                }
            } else if (current_token().type == TokenType::KEYWORD && current_token().value == "DROP") {
                advance(); // consume DROP
                if (current_token().type == TokenType::KEYWORD && current_token().value == "COLUMN") {
                    advance(); // consume optional COLUMN
                }
                stmt.action = AlterTableStatement::Action::DROP_COLUMN;
                stmt.drop_column = expect(TokenType::IDENTIFIER).value;
            } else {
                throw std::runtime_error("Parse error: expected ADD or DROP after ALTER TABLE");
            }

            return stmt;
        }

        // Check if a set operation keyword follows
        bool is_set_op() {
            Token t = current_token();
            return t.type == TokenType::KEYWORD &&
                   (t.value == "UNION" || t.value == "INTERSECT" || t.value == "EXCEPT");
        }

        // Parse a compound SELECT: SELECT ... UNION/INTERSECT/EXCEPT [ALL] SELECT ...
        CompoundSelectStatement parse_compound(SelectStatement left) {
            CompoundSelectStatement stmt;
            stmt.left = std::move(left);

            Token op = current_token();
            advance(); // consume UNION/INTERSECT/EXCEPT

            if (op.value == "UNION") {
                if (current_token().type == TokenType::KEYWORD && current_token().value == "ALL") {
                    advance();
                    stmt.op = SetOpType::UNION_ALL;
                } else {
                    stmt.op = SetOpType::UNION;
                }
            } else if (op.value == "INTERSECT") {
                stmt.op = SetOpType::INTERSECT;
            } else if (op.value == "EXCEPT") {
                stmt.op = SetOpType::EXCEPT;
            }

            stmt.right = parse_select();
            return stmt;
        }

        // TRUNCATE TABLE name;
        TruncateStatement parse_truncate() {
            TruncateStatement stmt;
            expect(TokenType::KEYWORD, "TRUNCATE");
            expect(TokenType::KEYWORD, "TABLE");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;
            return stmt;
        }

        // CREATE VIEW name AS SELECT ...;
        CreateViewStatement parse_create_view() {
            CreateViewStatement stmt;
            expect(TokenType::KEYWORD, "CREATE");
            expect(TokenType::KEYWORD, "VIEW");
            stmt.view_name = expect(TokenType::IDENTIFIER).value;
            expect(TokenType::KEYWORD, "AS");
            stmt.select_statement = parse_select();
            return stmt;
        }

        // DROP VIEW name;
        DropViewStatement parse_drop_view() {
            DropViewStatement stmt;
            expect(TokenType::KEYWORD, "DROP");
            expect(TokenType::KEYWORD, "VIEW");
            stmt.view_name = expect(TokenType::IDENTIFIER).value;
            return stmt;
        }

        // CREATE INDEX idx ON table(col);
        CreateIndexStatement parse_create_index() {
            CreateIndexStatement stmt;
            expect(TokenType::KEYWORD, "CREATE");
            expect(TokenType::KEYWORD, "INDEX");
            stmt.index_name = expect(TokenType::IDENTIFIER).value;
            expect(TokenType::KEYWORD, "ON");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;
            expect(TokenType::PUNCTUATION, "(");
            stmt.column_name = expect(TokenType::IDENTIFIER).value;
            expect(TokenType::PUNCTUATION, ")");
            return stmt;
        }

        // DROP INDEX idx ON table;
        DropIndexStatement parse_drop_index() {
            DropIndexStatement stmt;
            expect(TokenType::KEYWORD, "DROP");
            expect(TokenType::KEYWORD, "INDEX");
            stmt.index_name = expect(TokenType::IDENTIFIER).value;
            expect(TokenType::KEYWORD, "ON");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;
            return stmt;
        }

        // SHOW INDEXES ON table;
        ShowIndexesStatement parse_show_indexes() {
            ShowIndexesStatement stmt;
            expect(TokenType::KEYWORD, "SHOW");
            expect(TokenType::KEYWORD, "INDEXES");
            expect(TokenType::KEYWORD, "ON");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;
            return stmt;
        }

        BeginStatement parse_begin() {
            expect(TokenType::KEYWORD, "BEGIN");
            // Optional TRANSACTION keyword
            if (current_token().type == TokenType::KEYWORD && current_token().value == "TRANSACTION") {
                advance();
            }
            return {};
        }

        CommitStatement parse_commit() {
            expect(TokenType::KEYWORD, "COMMIT");
            return {};
        }

        RollbackStatement parse_rollback() {
            expect(TokenType::KEYWORD, "ROLLBACK");
            return {};
        }

        // Check if a keyword is a built-in function (not an aggregate)
        static bool is_builtin_function(const std::string& name) {
            static const std::unordered_set<std::string> funcs = {
                "UPPER", "LOWER", "LENGTH", "SUBSTRING", "TRIM",
                "CONCAT", "ABS", "ROUND", "CEIL", "FLOOR", "COALESCE"
            };
            return funcs.count(name) > 0;
        }

        // Parse a function call: FUNC(arg1, arg2, ...)
        FunctionCall parse_function_call() {
            FunctionCall fc;
            fc.func_name = current_token().value;
            advance(); // consume function name
            expect(TokenType::PUNCTUATION, "(");
            while (!(current_token().type == TokenType::PUNCTUATION && current_token().value == ")")) {
                Token arg = current_token();
                if (arg.type == TokenType::STRING_LIT || arg.type == TokenType::NUMBER_LIT) {
                    fc.args.push_back(arg.value);
                    fc.arg_is_literal.push_back(true);
                    advance();
                } else if (arg.type == TokenType::IDENTIFIER) {
                    // Could be a dotted column name
                    fc.args.push_back(parse_column_name());
                    fc.arg_is_literal.push_back(false);
                } else if (arg.type == TokenType::KEYWORD && arg.value == "NULL") {
                    fc.args.push_back("__NULL__");
                    fc.arg_is_literal.push_back(true);
                    advance();
                } else {
                    advance(); // skip commas
                }
            }
            expect(TokenType::PUNCTUATION, ")");
            return fc;
        }

        // Helper: parse a possibly dotted column name (table.column or just column)
        // Returns the full string "table.column" or just "column"
        std::string parse_column_name() {
            std::string name = expect(TokenType::IDENTIFIER).value;
            if (current_token().type == TokenType::PUNCTUATION && current_token().value == ".") {
                advance(); // skip dot
                name += "." + expect(TokenType::IDENTIFIER).value;
            }
            return name;
        }

        // UPDATE table SET col = val [, col = val] WHERE ...;
        UpdateStatement parse_update() {
            UpdateStatement stmt;
            expect(TokenType::KEYWORD, "UPDATE");
            stmt.table_name = expect(TokenType::IDENTIFIER).value;
            expect(TokenType::KEYWORD, "SET");

            // Parse SET clauses
            while (true) {
                SetClause clause;
                clause.column = expect(TokenType::IDENTIFIER).value;
                expect(TokenType::OPERATOR, "=");
                Token val = current_token();
                if (val.type == TokenType::KEYWORD && val.value == "NULL") {
                    clause.value = "__NULL__";
                } else {
                    clause.value = val.value;
                }
                advance();
                stmt.set_clauses.push_back(clause);

                if (current_token().type == TokenType::PUNCTUATION && current_token().value == ",") {
                    advance(); // skip comma
                } else {
                    break;
                }
            }

            if (current_token().type == TokenType::KEYWORD && current_token().value == "WHERE") {
                stmt.where_expr = parse_where();
            }

            return stmt;
        }

    public:
        Parser(const std::vector<Token>& tokens) : tokens(tokens), pos(0) {}

        // Main entry point — looks at the first keyword and dispatches
        // Returns the statement type as a string so the caller knows which parse result to use
        std::string get_statement_type() {
            Token t = current_token();
            if (t.type == TokenType::KEYWORD) return t.value;
            return "";
        }

        SelectStatement select() { return parse_select(); }
        InsertStatement insert() { return parse_insert(); }
        CreateTableStatement create() { return parse_create(); }
        DeleteStatement del() { return parse_delete(); }
        UpdateStatement update() { return parse_update(); }
        DropTableStatement drop() { return parse_drop(); }
        ShowTablesStatement show() { return parse_show(); }
        DescribeStatement describe() { return parse_describe(); }
        AlterTableStatement alter() { return parse_alter(); }
        TruncateStatement truncate() { return parse_truncate(); }
        CreateViewStatement create_view() { return parse_create_view(); }
        DropViewStatement drop_view() { return parse_drop_view(); }
        CreateIndexStatement create_index() { return parse_create_index(); }
        DropIndexStatement drop_index() { return parse_drop_index(); }
        ShowIndexesStatement show_indexes() { return parse_show_indexes(); }
        BeginStatement begin() { return parse_begin(); }
        CommitStatement commit() { return parse_commit(); }
        RollbackStatement rollback() { return parse_rollback(); }
        // Peek at the token after the current one (for CREATE VIEW vs CREATE TABLE dispatch)
        std::string peek_next_keyword() {
            if (pos + 1 < tokens.size() && tokens[pos + 1].type == TokenType::KEYWORD) {
                return tokens[pos + 1].value;
            }
            return "";
        }
        bool has_set_op() { return is_set_op(); }
        CompoundSelectStatement compound(SelectStatement left) { return parse_compound(std::move(left)); }
};

#endif
