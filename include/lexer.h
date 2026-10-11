#ifndef LEXER_H
#define LEXER_H
#include <vector>
#include <string>
#include <cctype>
#include <unordered_set>

  enum class TokenType {
      KEYWORD,      // SELECT, FROM, WHERE, etc.
      IDENTIFIER,   // table names, column names
      STRING_LIT,   // 'Jim Jones'
      NUMBER_LIT,   // 42, 3.14
      OPERATOR,     // =, <, >, <=, >=, !=, *
      PUNCTUATION,  // (, ), ',', ;
      END_OF_INPUT  // signals we're done
  };

struct Token {
      TokenType type;
      std::string value;
  };

class Lexer {
    private:
        std::string input;
        size_t pos;

        char current() {
            if (pos >= input.size()) return '\0';
            return input[pos];
        }

        void advance() {
            if (pos < input.size()) pos++;
        }

        char peek() {
            if (pos + 1 >= input.size()) return '\0';
            return input[pos + 1];
        }

        // All SQL keywords — static const so it's built once
        static const std::unordered_set<std::string>& keywords() {
            static const std::unordered_set<std::string> kw = {
                "SELECT", "INSERT", "INTO", "FROM", "WHERE",
                "CREATE", "TABLE", "DELETE", "UPDATE", "SET",
                "VALUES", "LIMIT", "ORDER", "BY", "AND", "OR",
                "INT", "TEXT", "FLOAT", "VECTOR", "SIMILAR",
                "DROP", "SHOW", "TABLES", "DESCRIBE",
                "ASC", "DESC",
                "GROUP", "COUNT", "SUM", "AVG", "MIN", "MAX",
                "JOIN", "ON", "INNER",
                // Phase 15 additions
                "NULL", "IS", "NOT",
                "BOOLEAN", "TRUE", "FALSE",
                "LIKE", "IN", "BETWEEN",
                "DISTINCT", "HAVING", "AS",
                "ALTER", "ADD", "COLUMN",
                "UNIQUE", "CHECK", "DEFAULT",
                "PRIMARY", "KEY", "FOREIGN", "REFERENCES",
                "CASE", "WHEN", "THEN", "ELSE", "END",
                // Phase 16 additions
                "DATE", "TIMESTAMP", "VARCHAR", "AUTO_INCREMENT",
                "UPPER", "LOWER", "LENGTH", "SUBSTRING", "TRIM",
                "CONCAT", "ABS", "ROUND", "CEIL", "FLOOR", "COALESCE",
                "LEFT", "RIGHT", "FULL", "OUTER",
                "TRUNCATE", "EXISTS",
                "UNION", "INTERSECT", "EXCEPT", "ALL",
                // Phase 17 additions
                "VIEW",
                // Phase 24 additions
                "INDEX", "INDEXES",
                // Phase 26 additions
                "BEGIN", "COMMIT", "ROLLBACK", "TRANSACTION"
            };
            return kw;
        }

    public:

        Lexer(std::string i) : input(i) {
            pos = 0;
        };

        std::vector<Token> tokenize() {
            std::vector<Token> tokens;
            while (true) {

                char c = current();

                if (std::isspace(c)) {
                    advance();
                    continue;
                    // skip whitespace
                } else if (std::isalpha(c) || c == '_') {
                    // Read the full word — keep going while we see letters, digits, or underscores
                    std::string word;
                    while (std::isalnum(current()) || current() == '_') {
                        word += current();
                        advance();
                    }

                    // Convert to uppercase for keyword comparison
                    // SQL is case-insensitive: "select" == "SELECT"
                    std::string upper = word;
                    for (char& ch : upper) ch = std::toupper(ch);

                    if (keywords().count(upper)) {
                        tokens.push_back({TokenType::KEYWORD, upper});
                    } else {
                        tokens.push_back({TokenType::IDENTIFIER, word});
                    }
                    continue;
                } else if (std::isdigit(c) || (c == '-' && std::isdigit(peek()))) {
                    // Read the full number — digits and at most one decimal point
                    std::string num;
                    if (c == '-') {
                        num += c;
                        advance();
                    }
                    bool has_dot = false;
                    while (std::isdigit(current()) || (current() == '.' && !has_dot)) {
                        if (current() == '.') has_dot = true;
                        num += current();
                        advance();
                    }
                    tokens.push_back({TokenType::NUMBER_LIT, num});
                    continue;

                } else if (c == '\'') {
                    // Read string literal — everything between single quotes
                    // Handle '' (SQL standard escape) and \' (backslash escape)
                    advance(); // skip opening quote
                    std::string str;
                    while (current() != '\0') {
                        if (current() == '\\' && peek() == '\'') {
                            // \' escape — add literal quote
                            str += '\'';
                            advance(); // skip backslash
                            advance(); // skip quote
                        } else if (current() == '\'' && peek() == '\'') {
                            // '' SQL standard escape — add literal quote
                            str += '\'';
                            advance(); // skip first quote
                            advance(); // skip second quote
                        } else if (current() == '\'') {
                            // End of string
                            break;
                        } else {
                            str += current();
                            advance();
                        }
                    }
                    // Skip the closing quote
                    advance();
                    tokens.push_back({TokenType::STRING_LIT, str});
                    continue;

                } else if (c == '"') {
                    // Quoted identifier — "column name" or "table name"
                    advance(); // skip opening double quote
                    std::string ident;
                    while (current() != '"' && current() != '\0') {
                        ident += current();
                        advance();
                    }
                    advance(); // skip closing double quote
                    tokens.push_back({TokenType::IDENTIFIER, ident});
                    continue;

                } else if (c == '=' || c == '<' || c == '>' || c == '!') {
                    // Could be single (=, <, >) or double (<=, >=, !=)
                    std::string op(1, c);  // start with the first character
                    if (peek() == '=') {
                        op += '=';
                        advance();  // consume first char
                        advance();  // consume '='
                    } else {
                        advance();  // just consume the single char
                    }
                    tokens.push_back({TokenType::OPERATOR, op});
                    continue;

                } else if (c == '(' || c == ')' || c == ',' || c == ';' || c == '[' || c == ']' || c == '.') {
                    // Single character punctuation — just grab it and move on
                    tokens.push_back({TokenType::PUNCTUATION, std::string(1, c)});
                    advance();
                    continue;

                } else if (c == '*') {
                    tokens.push_back({TokenType::OPERATOR, "*"});
                    advance();
                    continue;
                } else if (c == '+' || c == '/' || c == '%') {
                    // Arithmetic operators
                    tokens.push_back({TokenType::OPERATOR, std::string(1, c)});
                    advance();
                    continue;
                } else if (c == '\0') {
                    tokens.push_back({TokenType::END_OF_INPUT, ""});
                    break;
                    // end of input, break out of loop
                }
            }
            return tokens;
        };

};


#endif
