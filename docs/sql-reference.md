# SQL Reference

Complete reference for all SQL syntax supported by Waldo.

## Data types

| Type | Description |
|------|-------------|
| `INT` | Integer |
| `FLOAT` | Floating-point number |
| `TEXT` | Variable-length string |
| `VARCHAR(n)` | String with maximum length `n` |
| `DATE` | Date (`YYYY-MM-DD`) |
| `TIMESTAMP` | Date and time (`YYYY-MM-DD HH:MM:SS`) |
| `TEXT EMBED` | Text with auto-generated vector embedding (see [Vector Search](vector-search.md)) |
| `AUTO_INCREMENT` | Auto-incrementing integer (use with `INT`) |

## DDL (Data Definition)

### CREATE TABLE

```sql
CREATE TABLE users (
    id INT PRIMARY KEY AUTO_INCREMENT,
    name TEXT NOT NULL,
    email VARCHAR(255) UNIQUE,
    age INT DEFAULT 0,
    created_at TIMESTAMP,
    FOREIGN KEY (dept_id) REFERENCES departments(id)
);
```

### DROP TABLE

```sql
DROP TABLE users;
```

### TRUNCATE TABLE

Removes all rows but keeps the table structure.

```sql
TRUNCATE TABLE users;
```

### ALTER TABLE

```sql
-- Add a column
ALTER TABLE users ADD COLUMN email TEXT;

-- Drop a column
ALTER TABLE users DROP COLUMN email;
```

### CREATE VIEW

```sql
CREATE VIEW active_users AS
SELECT * FROM users WHERE active = 1;
```

Views can be queried like tables:

```sql
SELECT * FROM active_users;
```

### DROP VIEW

```sql
DROP VIEW active_users;
```

### SHOW TABLES

```sql
SHOW TABLES;
```

### DESCRIBE

```sql
DESCRIBE users;
```

## Indexes

### CREATE INDEX

Create a B-tree index on a scalar column for faster lookups.

```sql
CREATE INDEX idx_users_age ON users(age);
```

### DROP INDEX

```sql
DROP INDEX idx_users_age ON users;
```

### SHOW INDEXES

```sql
SHOW INDEXES ON users;
```

The executor automatically uses indexes for `WHERE` and `ORDER BY` clauses when available.

## DML (Data Manipulation)

### INSERT

```sql
-- All columns
INSERT INTO users VALUES (1, 'Alice', 30);

-- Named columns
INSERT INTO users (name, age) VALUES ('Alice', 30);

-- Multiple rows
INSERT INTO users (name, age) VALUES ('Alice', 30), ('Bob', 25);
```

### INSERT...SELECT

```sql
INSERT INTO archive (name, age) SELECT name, age FROM users WHERE active = 0;
```

### SELECT

```sql
SELECT * FROM users;
SELECT name, age FROM users;
SELECT DISTINCT name FROM users;
```

### UPDATE

```sql
UPDATE users SET age = 31 WHERE name = 'Alice';
```

### DELETE

```sql
DELETE FROM users WHERE age < 18;
```

## Clauses

### WHERE

```sql
-- Comparison
SELECT * FROM users WHERE age > 25;
SELECT * FROM users WHERE name = 'Alice';
SELECT * FROM users WHERE age != 30;

-- Logical operators
SELECT * FROM users WHERE age > 20 AND name = 'Alice';
SELECT * FROM users WHERE age < 18 OR age > 65;
SELECT * FROM users WHERE NOT active = 0;

-- LIKE (pattern matching)
SELECT * FROM users WHERE name LIKE 'A%';

-- BETWEEN
SELECT * FROM users WHERE age BETWEEN 20 AND 30;

-- IN
SELECT * FROM users WHERE age IN (25, 30, 35);

-- NULL checks
SELECT * FROM users WHERE email IS NULL;
SELECT * FROM users WHERE email IS NOT NULL;
```

### ORDER BY

```sql
SELECT * FROM users ORDER BY age ASC;
SELECT * FROM users ORDER BY age DESC;
SELECT * FROM users ORDER BY name ASC, age DESC;
```

### GROUP BY

```sql
SELECT department, COUNT(*) FROM users GROUP BY department;
SELECT department, AVG(salary) FROM users GROUP BY department;
```

### LIMIT

```sql
SELECT * FROM users LIMIT 10;
```

## JOINs

### INNER JOIN

```sql
SELECT u.name, o.item
FROM users u
JOIN orders o ON u.id = o.user_id;
```

### LEFT JOIN

```sql
SELECT u.name, o.item
FROM users u
LEFT JOIN orders o ON u.id = o.user_id;
```

### RIGHT JOIN

```sql
SELECT u.name, o.item
FROM users u
RIGHT JOIN orders o ON u.id = o.user_id;
```

### FULL JOIN

```sql
SELECT u.name, o.item
FROM users u
FULL JOIN orders o ON u.id = o.user_id;
```

### Multi-table JOIN

```sql
SELECT u.name, o.item, p.amount
FROM users u
JOIN orders o ON u.id = o.user_id
JOIN payments p ON o.id = p.order_id;
```

## Aggregate functions

| Function | Description |
|----------|-------------|
| `COUNT(*)` | Count all rows |
| `COUNT(col)` | Count non-null values |
| `COUNT(DISTINCT col)` | Count distinct values |
| `SUM(col)` | Sum of values |
| `AVG(col)` | Average of values |
| `MIN(col)` | Minimum value |
| `MAX(col)` | Maximum value |

```sql
SELECT COUNT(*) FROM users;
SELECT department, SUM(salary), AVG(salary) FROM employees GROUP BY department;
SELECT COUNT(DISTINCT department) FROM employees;
```

## Built-in functions

### String functions

| Function | Description | Example |
|----------|-------------|---------|
| `UPPER(s)` | Uppercase | `SELECT UPPER(name) FROM users` |
| `LOWER(s)` | Lowercase | `SELECT LOWER(name) FROM users` |
| `LENGTH(s)` | String length | `SELECT LENGTH(name) FROM users` |
| `SUBSTRING(s, start, len)` | Extract substring | `SELECT SUBSTRING(name, 1, 3) FROM users` |
| `TRIM(s)` | Remove whitespace | `SELECT TRIM(name) FROM users` |
| `CONCAT(a, b, ...)` | Concatenate strings | `SELECT CONCAT(first, ' ', last) FROM users` |

### Math functions

| Function | Description | Example |
|----------|-------------|---------|
| `ABS(n)` | Absolute value | `SELECT ABS(balance) FROM accounts` |
| `ROUND(n)` | Round to nearest integer | `SELECT ROUND(price) FROM products` |
| `CEIL(n)` | Round up | `SELECT CEIL(rating) FROM reviews` |
| `FLOOR(n)` | Round down | `SELECT FLOOR(rating) FROM reviews` |

### Other functions

| Function | Description | Example |
|----------|-------------|---------|
| `COALESCE(a, b, ...)` | First non-null value | `SELECT COALESCE(nickname, name) FROM users` |

## Subqueries

### WHERE IN (subquery)

```sql
SELECT * FROM users
WHERE department_id IN (SELECT id FROM departments WHERE name = 'Engineering');
```

### EXISTS

```sql
SELECT * FROM users u
WHERE EXISTS (SELECT 1 FROM orders o WHERE o.user_id = u.id);
```

### FROM subquery

```sql
SELECT avg_age FROM (
    SELECT department, AVG(age) AS avg_age FROM users GROUP BY department
) AS dept_stats
WHERE avg_age > 30;
```

## Set operations

### UNION / UNION ALL

```sql
SELECT name FROM customers
UNION
SELECT name FROM employees;

SELECT name FROM customers
UNION ALL
SELECT name FROM employees;
```

### INTERSECT

```sql
SELECT name FROM customers
INTERSECT
SELECT name FROM employees;
```

### EXCEPT

```sql
SELECT name FROM customers
EXCEPT
SELECT name FROM employees;
```

## Transactions

Group multiple statements into an atomic unit.

```sql
BEGIN;
INSERT INTO accounts (name, balance) VALUES ('Alice', 1000);
UPDATE accounts SET balance = balance - 100 WHERE name = 'Bob';
COMMIT;
```

Roll back on error:

```sql
BEGIN;
DELETE FROM users WHERE id = 5;
-- Changed my mind
ROLLBACK;
```

If a transaction is committed, all statements take effect. If rolled back, none of them do. The WAL is only written on `COMMIT`.

## Constraints

| Constraint | Description |
|------------|-------------|
| `PRIMARY KEY` | Unique row identifier |
| `NOT NULL` | Column cannot be null |
| `UNIQUE` | No duplicate values |
| `DEFAULT value` | Default value when omitted |
| `CHECK (expr)` | Custom validation expression |
| `FOREIGN KEY ... REFERENCES` | Referential integrity |
| `AUTO_INCREMENT` | Auto-generate integer values |

```sql
CREATE TABLE employees (
    id INT PRIMARY KEY AUTO_INCREMENT,
    name TEXT NOT NULL,
    email VARCHAR(255) UNIQUE,
    salary FLOAT DEFAULT 0.0 CHECK (salary >= 0),
    dept_id INT,
    FOREIGN KEY (dept_id) REFERENCES departments(id)
);
```

Constraints are enforced on `INSERT` and `UPDATE`. Foreign key constraints also prevent deleting referenced rows.

## INFORMATION_SCHEMA

Query database metadata using standard virtual tables.

### INFORMATION_SCHEMA.TABLES

```sql
-- All tables and views
SELECT * FROM INFORMATION_SCHEMA.TABLES;

-- Only base tables
SELECT table_name FROM INFORMATION_SCHEMA.TABLES WHERE table_type = 'BASE TABLE';

-- Only views
SELECT table_name FROM INFORMATION_SCHEMA.TABLES WHERE table_type = 'VIEW';
```

### INFORMATION_SCHEMA.COLUMNS

```sql
-- Columns for a specific table
SELECT column_name, data_type, is_nullable
FROM INFORMATION_SCHEMA.COLUMNS
WHERE table_name = 'employees';

-- All columns across all tables
SELECT * FROM INFORMATION_SCHEMA.COLUMNS;
```

Both `INFORMATION_SCHEMA` and `information_schema` are accepted (case-insensitive).

## SIMILAR TO (vector search)

Semantic similarity search on `TEXT EMBED` columns. See [Vector Search](vector-search.md) for setup.

```sql
SELECT * FROM docs WHERE content SIMILAR TO 'machine learning concepts' LIMIT 10;
```

Returns rows ordered by semantic similarity to the search text.

## Data import

Import CSV or JSON files into tables.

```bash
# Auto-detect format and table name from filename
./waldo import data.csv

# Specify table and format
./waldo import data.json --table users --format json

# CSV without header row
./waldo import raw.csv --table measurements --no-header

# Custom batch size
./waldo import large.csv --table logs --batch 500
```

| Flag | Description | Default |
|------|-------------|---------|
| `--table` | Target table name | Filename without extension |
| `--format` | `csv` or `json` | Auto-detected from extension |
| `--no-header` | CSV has no header row | `false` |
| `--batch` | Rows per INSERT batch | `100` |

If the target table doesn't exist, it is created automatically with columns inferred from the file.
