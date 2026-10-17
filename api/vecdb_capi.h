#ifndef VECDB_CAPI_H
#define VECDB_CAPI_H

#ifdef __cplusplus
extern "C" {
#endif

typedef void* vecdb_handle;

vecdb_handle vecdb_new(void);
char* vecdb_execute(vecdb_handle h, const char* sql);
char* vecdb_extract_metadata(const char* sql);
void vecdb_free_string(char* s);
void vecdb_free(vecdb_handle h);

#ifdef __cplusplus
}
#endif

#endif
