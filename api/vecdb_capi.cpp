#include "vecdb_capi.h"
#include "executor.h"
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

void vecdb_free_string(char* s) {
    free(s);
}

void vecdb_free(vecdb_handle h) {
    delete static_cast<Executor*>(h);
}

}
