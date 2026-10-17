#include "vecdb_capi.h"
#include "executor.h"
#include "metadata.h"
#include <cstring>
#include <string>

extern "C" {

vecdb_handle vecdb_new(void) {
    return static_cast<vecdb_handle>(new Executor());
}

char* vecdb_execute(vecdb_handle h, const char* sql) {
    if (!h || !sql) {
        return strdup("Error: null handle or query");
    }
    try {
        Executor* exec = static_cast<Executor*>(h);
        std::string result = exec->execute(sql);
        return strdup(result.c_str());
    } catch (const std::exception& e) {
        std::string err = "Error: " + std::string(e.what());
        return strdup(err.c_str());
    } catch (...) {
        return strdup("Error: unknown exception");
    }
}

char* vecdb_extract_metadata(const char* sql) {
    if (!sql) {
        return strdup("{\"op\":\"READ\",\"tables\":[],\"bindings\":{},\"is_mutating\":false,\"error\":\"null SQL input\"}");
    }
    try {
        QueryMetadata meta = extract_metadata(sql);

        // Serialize to JSON manually — the struct is flat, no library needed
        std::string json = "{\"op\":\"";
        switch (meta.op) {
            case QueryMetadata::READ:    json += "READ"; break;
            case QueryMetadata::WRITE:   json += "WRITE"; break;
            case QueryMetadata::DDL:     json += "DDL"; break;
            case QueryMetadata::CONTROL: json += "CONTROL"; break;
        }
        json += "\",\"tables\":[";
        for (size_t i = 0; i < meta.tables.size(); i++) {
            if (i > 0) json += ",";
            json += "\"";
            // Escape any quotes in table names
            for (char c : meta.tables[i]) {
                if (c == '"') json += "\\\"";
                else if (c == '\\') json += "\\\\";
                else json += c;
            }
            json += "\"";
        }
        json += "],\"bindings\":{";
        bool first = true;
        for (const auto& [key, val] : meta.equality_bindings) {
            if (!first) json += ",";
            first = false;
            json += "\"";
            for (char c : key) {
                if (c == '"') json += "\\\"";
                else if (c == '\\') json += "\\\\";
                else json += c;
            }
            json += "\":\"";
            for (char c : val) {
                if (c == '"') json += "\\\"";
                else if (c == '\\') json += "\\\\";
                else json += c;
            }
            json += "\"";
        }
        json += "},\"is_mutating\":";
        json += meta.is_mutating ? "true" : "false";
        json += ",\"error\":\"";
        for (char c : meta.error) {
            if (c == '"') json += "\\\"";
            else if (c == '\\') json += "\\\\";
            else if (c == '\n') json += "\\n";
            else json += c;
        }
        json += "\"}";

        return strdup(json.c_str());
    } catch (const std::exception& e) {
        std::string err = "{\"op\":\"READ\",\"tables\":[],\"bindings\":{},\"is_mutating\":false,\"error\":\"";
        for (char c : std::string(e.what())) {
            if (c == '"') err += "\\\"";
            else if (c == '\\') err += "\\\\";
            else if (c == '\n') err += "\\n";
            else err += c;
        }
        err += "\"}";
        return strdup(err.c_str());
    } catch (...) {
        return strdup("{\"op\":\"READ\",\"tables\":[],\"bindings\":{},\"is_mutating\":false,\"error\":\"unknown exception\"}");
    }
}

void vecdb_free_string(char* s) {
    free(s);
}

void vecdb_free(vecdb_handle h) {
    delete static_cast<Executor*>(h);
}

}
