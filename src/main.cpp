#include <iostream>
#include <vector>
#include <chrono>
#include <random>
#include "hnsw.h"
#include "hybridDB.h"
#include "euclidDistance.h"
#include "lexer.h"
#include "parser.h"
#include "executor.h"

int main() {
    const int NUM_VECTORS = 100000;
    const int DIMS = 128;
    const int TOP_K = 5;
    const int NUM_CLUSTERS = 50;
    const int NPROBE = 3;

    std::mt19937 rng(42);
    std::uniform_real_distribution<float> dist(-10.0f, 10.0f);

    // Generate all vectors upfront (we need them flat for training)
    std::vector<float> all_vectors(NUM_VECTORS * DIMS);
    for (int i = 0; i < NUM_VECTORS * DIMS; i++) {
        all_vectors[i] = dist(rng);
    }

    // --- HNSW-only baseline ---
    std::cout << "=== HNSW Only ===\n";
    HNSW<EuclidDistance> hnsw(DIMS, 16, 25, 50);

    auto hnsw_insert_start = std::chrono::high_resolution_clock::now();
    for (int i = 0; i < NUM_VECTORS; i++) {
        std::vector<float> v(all_vectors.begin() + i * DIMS,
                             all_vectors.begin() + (i + 1) * DIMS);
        hnsw.insert(i, v);
    }
    auto hnsw_insert_end = std::chrono::high_resolution_clock::now();
    auto hnsw_insert_ms = std::chrono::duration_cast<std::chrono::milliseconds>(
        hnsw_insert_end - hnsw_insert_start);
    std::cout << "Insert: " << hnsw_insert_ms.count() << " ms\n";

    // Query vector
    std::vector<float> query(DIMS);
    for (int j = 0; j < DIMS; j++) {
        query[j] = dist(rng);
    }

    auto hnsw_start = std::chrono::high_resolution_clock::now();
    std::vector<DistNode> hnsw_results = hnsw.query(query, TOP_K);
    auto hnsw_end = std::chrono::high_resolution_clock::now();
    auto hnsw_us = std::chrono::duration_cast<std::chrono::microseconds>(hnsw_end - hnsw_start);

    std::cout << "Query: " << hnsw_us.count() << " us\n";
    std::cout << "Results: ";
    for (const DistNode& dn : hnsw_results) std::cout << dn.id << " (d=" << dn.dist << ") ";
    std::cout << "\n\n";

    // --- Hybrid IVF-HNSW ---
    std::cout << "=== Hybrid IVF-HNSW (" << NUM_CLUSTERS << " clusters, nprobe=" << NPROBE << ") ===\n";
    HybridDB<EuclidDistance> hybrid(NUM_CLUSTERS, DIMS, NPROBE);

    // Train centroids
    auto train_start = std::chrono::high_resolution_clock::now();
    hybrid.train(all_vectors.data(), NUM_VECTORS);
    auto train_end = std::chrono::high_resolution_clock::now();
    auto train_ms = std::chrono::duration_cast<std::chrono::milliseconds>(train_end - train_start);
    std::cout << "Train: " << train_ms.count() << " ms\n";

    // Batch insert all vectors (parallel across clusters)
    auto hybrid_insert_start = std::chrono::high_resolution_clock::now();
    hybrid.batch_insert(all_vectors.data(), NUM_VECTORS);
    auto hybrid_insert_end = std::chrono::high_resolution_clock::now();
    auto hybrid_insert_ms = std::chrono::duration_cast<std::chrono::milliseconds>(
        hybrid_insert_end - hybrid_insert_start);
    std::cout << "Insert: " << hybrid_insert_ms.count() << " ms\n";

    // Unfiltered query
    auto hybrid_start = std::chrono::high_resolution_clock::now();
    std::vector<match> hybrid_results = hybrid.query(query, TOP_K);
    auto hybrid_end = std::chrono::high_resolution_clock::now();
    auto hybrid_us = std::chrono::duration_cast<std::chrono::microseconds>(hybrid_end - hybrid_start);

    std::cout << "Query: " << hybrid_us.count() << " us\n";
    std::cout << "Results: ";
    for (const match& m : hybrid_results) {
        std::cout << m.id << " (d=" << m.distance << ") ";
    }
    std::cout << "\n\n";

    // --- Bitmap filter test ---
    std::cout << "=== Filtered Query ===\n";

    // Assign random metadata: 5 categories, 4 colors
    BitmapFilter filter;
    filter.resize(NUM_VECTORS);
    std::uniform_int_distribution<int> cat_dist(0, 4);
    std::uniform_int_distribution<int> col_dist(0, 3);

    // Track how many vectors match our target filter for reference
    int match_count = 0;
    for (int i = 0; i < NUM_VECTORS; i++) {
        int cat = cat_dist(rng);
        int col = col_dist(rng);
        filter.set("category", std::to_string(cat), i);
        filter.set("color", std::to_string(col), i);
        if (cat == 2 && col == 1) match_count++;
    }
    std::cout << "Vectors matching category=2 AND color=1: " << match_count
              << " / " << NUM_VECTORS << "\n";

    // Build the combined filter: category=2 AND color=1
    auto cat_bitmap = filter.get_bitmap("category", "2");
    auto col_bitmap = filter.get_bitmap("color", "1");
    auto combined = BitmapFilter::bitmap_and(cat_bitmap, col_bitmap);

    // Filtered query
    auto filt_start = std::chrono::high_resolution_clock::now();
    std::vector<match> filtered_results = hybrid.query(query, TOP_K, combined);
    auto filt_end = std::chrono::high_resolution_clock::now();
    auto filt_us = std::chrono::duration_cast<std::chrono::microseconds>(filt_end - filt_start);

    std::cout << "Filtered query: " << filt_us.count() << " us\n";
    std::cout << "Results: ";
    for (const match& m : filtered_results) {
        std::cout << m.id << " (d=" << m.distance << ") ";
    }
    std::cout << "\n";

    // Verify all results pass the filter
    bool all_pass = true;
    for (const match& m : filtered_results) {
        if (!BitmapFilter::test(combined, m.id)) {
            std::cout << "FAIL: vector " << m.id << " does not match filter!\n";
            all_pass = false;
        }
    }
    if (all_pass && !filtered_results.empty()) {
        std::cout << "All results pass filter check.\n";
    }

    // --- Lexer test ---
    std::cout << "\n=== Lexer Test ===\n";
    std::vector<std::string> test_queries = {
        "SELECT * FROM customers WHERE age > 20 LIMIT 5;",
        "INSERT INTO customers VALUES (1, 'Jim Jones', 25);",
        "CREATE TABLE products (id INT, name TEXT, price FLOAT);",
        "DELETE FROM customers WHERE id = 1;",
        "UPDATE customers SET age = 26 WHERE name = 'Jim Jones';"
    };

    for (const std::string& sql : test_queries) {
        std::cout << "\nSQL: " << sql << "\n";
        Lexer lexer(sql);
        std::vector<Token> tokens = lexer.tokenize();
        for (const Token& t : tokens) {
            std::string type_str;
            switch (t.type) {
                case TokenType::KEYWORD:      type_str = "KEYWORD"; break;
                case TokenType::IDENTIFIER:   type_str = "IDENT"; break;
                case TokenType::STRING_LIT:   type_str = "STRING"; break;
                case TokenType::NUMBER_LIT:   type_str = "NUMBER"; break;
                case TokenType::OPERATOR:     type_str = "OP"; break;
                case TokenType::PUNCTUATION:  type_str = "PUNCT"; break;
                case TokenType::END_OF_INPUT: type_str = "END"; break;
            }
            std::cout << "  [" << type_str << ": " << t.value << "]\n";
        }
    }

    // --- Parser test ---
    std::cout << "\n=== Parser Test ===\n";

    // Test SELECT
    {
        std::string sql = "SELECT name, age FROM customers WHERE age > 20 LIMIT 5;";
        std::cout << "\nSQL: " << sql << "\n";
        Lexer lex(sql);
        Parser parser(lex.tokenize());
        SelectStatement stmt = parser.select();
        std::cout << "  Table: " << stmt.table_name << "\n";
        std::cout << "  Columns: ";
        for (const auto& col : stmt.columns) std::cout << col << " ";
        std::cout << "\n";
        if (stmt.where_expr.has_value()) {
            std::cout << "  Has WHERE: yes\n";
        }
        std::cout << "  Limit: " << stmt.limit << "\n";
    }

    // Test INSERT
    {
        std::string sql = "INSERT INTO customers VALUES (1, 'Jim Jones', 25);";
        std::cout << "\nSQL: " << sql << "\n";
        Lexer lex(sql);
        Parser parser(lex.tokenize());
        InsertStatement stmt = parser.insert();
        std::cout << "  Table: " << stmt.table_name << "\n";
        std::cout << "  Value rows: " << stmt.value_rows.size() << "\n";
        if (!stmt.value_rows.empty()) {
            std::cout << "  Values: ";
            for (const auto& v : stmt.value_rows[0]) std::cout << "'" << v << "' ";
            std::cout << "\n";
        }
    }

    // Test CREATE TABLE
    {
        std::string sql = "CREATE TABLE products (id INT, name TEXT, price FLOAT);";
        std::cout << "\nSQL: " << sql << "\n";
        Lexer lex(sql);
        Parser parser(lex.tokenize());
        CreateTableStatement stmt = parser.create();
        std::cout << "  Table: " << stmt.table_name << "\n";
        for (const auto& col : stmt.columns) {
            std::cout << "  Column: " << col.name << " " << col.type << "\n";
        }
    }

    // Test DELETE
    {
        std::string sql = "DELETE FROM customers WHERE id = 1;";
        std::cout << "\nSQL: " << sql << "\n";
        Lexer lex(sql);
        Parser parser(lex.tokenize());
        DeleteStatement stmt = parser.del();
        std::cout << "  Table: " << stmt.table_name << "\n";
        if (stmt.where_expr.has_value()) {
            std::cout << "  Has WHERE: yes\n";
        }
    }

    // Test UPDATE
    {
        std::string sql = "UPDATE customers SET age = 26 WHERE name = 'Jim Jones';";
        std::cout << "\nSQL: " << sql << "\n";
        Lexer lex(sql);
        Parser parser(lex.tokenize());
        UpdateStatement stmt = parser.update();
        std::cout << "  Table: " << stmt.table_name << "\n";
        for (const auto& sc : stmt.set_clauses) {
            std::cout << "  Set: " << sc.column << " = " << sc.value << "\n";
        }
        if (stmt.where_expr.has_value()) {
            std::cout << "  Has WHERE: yes\n";
        }
    }

    // --- Executor test ---
    std::cout << "\n=== Executor Test ===\n";
    Executor db;

    std::vector<std::string> sql_tests = {
        // Create a table with metadata columns
        "CREATE TABLE customers (id INT, name TEXT, age INT)",

        "INSERT INTO customers VALUES (1, 'Jim Jones', 25)",
        "INSERT INTO customers VALUES (2, 'Jane Smith', 30)",
        "INSERT INTO customers VALUES (3, 'Bob Wilson', 22)",
        "INSERT INTO customers VALUES (4, 'Alice Brown', 35)",

        // Select all
        "SELECT * FROM customers",

        // Select with WHERE
        "SELECT name, age FROM customers WHERE age > 24",

        // Update a row
        "UPDATE customers SET age = 26 WHERE name = 'Jim Jones'",

        // Verify update
        "SELECT * FROM customers WHERE name = 'Jim Jones'",

        // Delete a row
        "DELETE FROM customers WHERE id = 3",

        // Verify delete
        "SELECT * FROM customers",

        // Create a table with a VECTOR column
        "CREATE TABLE products (id INT, name TEXT, embedding VECTOR(3))",

        // Insert rows with vectors
        "INSERT INTO products VALUES (1, 'laptop', [0.1, 0.2, 0.3])",
        "INSERT INTO products VALUES (2, 'phone', [0.4, 0.5, 0.6])",
        "INSERT INTO products VALUES (3, 'tablet', [0.15, 0.25, 0.35])",

        // Select from vector table (metadata only)
        "SELECT name FROM products WHERE name = 'laptop'",

        // Error cases
        "SELECT * FROM nonexistent",
        "CREATE TABLE customers (id INT)",

        // Phase 15 tests
        // NULL
        "CREATE TABLE nulltest (id INT, name TEXT)",
        "INSERT INTO nulltest VALUES (1, NULL)",
        "INSERT INTO nulltest VALUES (2, 'hello')",
        "SELECT * FROM nulltest WHERE name IS NULL",
        "SELECT * FROM nulltest WHERE name IS NOT NULL",

        // OR
        "SELECT * FROM customers WHERE age > 30 OR name = 'Jim Jones'",

        // PRIMARY KEY + NOT NULL + DEFAULT
        "CREATE TABLE constrained (id INT PRIMARY KEY, name TEXT NOT NULL DEFAULT 'unnamed')",
        "INSERT INTO constrained (id) VALUES (1)",
        "SELECT * FROM constrained",

        // LIKE
        "SELECT * FROM customers WHERE name LIKE 'J%'",

        // DISTINCT
        "SELECT DISTINCT age FROM customers",

        // Multi-row INSERT
        "CREATE TABLE multi (id INT, val TEXT)",
        "INSERT INTO multi VALUES (1, 'a'), (2, 'b'), (3, 'c')",
        "SELECT * FROM multi",

        // ALTER TABLE
        "ALTER TABLE multi ADD COLUMN extra INT",
        "SELECT * FROM multi",

        // String escapes
        "CREATE TABLE esctest (id INT, name TEXT)",
        "INSERT INTO esctest VALUES (1, 'O''Brien')",
        "SELECT * FROM esctest",

        // Arithmetic expression
        "CREATE TABLE calc (id INT, price INT, qty INT)",
        "INSERT INTO calc VALUES (1, 10, 5)",
        "SELECT price * qty AS total FROM calc",
    };

    for (const std::string& sql : sql_tests) {
        std::cout << "\nSQL> " << sql << "\n";
        std::cout << db.execute(sql) << "\n";
    }

    return 0;
}
