#ifndef MYPICTURE_H
#define MYPICTURE_H

#include <civetweb.h>
#include <json-c/json.h>
#include <pthread.h>
#include <sqlite3.h>
#include <stdint.h>
#include <stdio.h>
#include <time.h>

#define MP_MAX_UPLOAD_FILES 10
#define MP_MAX_TELEGRAM_FILE_BYTES 20000000LL
#define MP_MAX_UPLOAD_BYTES MP_MAX_TELEGRAM_FILE_BYTES
#define MP_MAX_REQUEST_BYTES (MP_MAX_UPLOAD_BYTES + 1048576LL)
#define MP_MAX_CACHE_BYTES (5LL * 1024LL * 1024LL * 1024LL)
#define MP_DB_READERS 16
#define MP_RATE_SLOTS 4096
#define MP_RATE_WINDOW_SECONDS 60
#define MP_CACHE_FLIGHTS 16
#define MP_MAX_CONCURRENT_UPLOADS 4
#define MP_PATH_MAX 4096
#define MP_CACHE_NAME_MAX 64

typedef struct MpCacheIndex MpCacheIndex;

typedef struct {
  char bind_addr[128];
  char database_path[MP_PATH_MAX];
  char temp_dir[MP_PATH_MAX];
  char cache_dir[MP_PATH_MAX];
  char tgbots_base_url[1024];
  char telegram_api_base_url[1024];
  char media_base_url[1024];
  char telegram_bot_token[512];
  char telegram_chat_id[256];
  char allowed_mimes[512];
  int64_t cache_max_bytes;
  int64_t upload_max_bytes;
  int upload_rate_limit_per_min;
  int worker_threads;
} MpConfig;

typedef struct {
  char id[17];
  char batch_id[23];
  char original_filename[512];
  char mime_type[96];
  char sha256[65];
  char telegram_chat_id[256];
  char telegram_file_id[512];
  char telegram_unique_id[512];
  char created_at[32];
  char updated_at[32];
  int64_t size_bytes;
  int64_t telegram_message_id;
  int width;
  int height;
  int deleted;
} MpImage;

typedef struct {
  sqlite3 *readers[MP_DB_READERS];
  int reader_busy[MP_DB_READERS];
  sqlite3 *writer;
  pthread_mutex_t readers_mutex;
  pthread_cond_t readers_available;
  pthread_mutex_t writer_mutex;
} MpDatabase;

typedef struct {
  char id[17];
  int busy;
  int result;
  unsigned waiters;
  uint64_t generation;
  pthread_cond_t ready;
} MpCacheFlight;

typedef struct {
  FILE *stream;
  int64_t size_bytes;
  time_t modified_at;
} MpCacheLease;

typedef struct {
  int64_t bytes;
  uint64_t entries;
  uint64_t hits;
  uint64_t misses;
} MpCacheStats;

typedef struct {
  char ip[48];
  time_t last_seen;
  uint64_t hits;
  uint32_t hit_buckets[MP_RATE_WINDOW_SECONDS];
} MpRateSlot;

typedef enum {
  MP_TELEGRAM_UPLOAD_FAILURE_GENERIC = 0,
  MP_TELEGRAM_UPLOAD_FAILURE_CHAT_NOT_FOUND,
  MP_TELEGRAM_UPLOAD_FAILURE_PERMISSION
} MpTelegramUploadFailure;

typedef struct {
  MpConfig config;
  MpDatabase database;
  MpCacheIndex *cache_index;
  pthread_mutex_t cache_mutex;
  pthread_mutex_t cache_flight_mutex;
  pthread_cond_t cache_flight_available;
  MpCacheFlight cache_flights[MP_CACHE_FLIGHTS];
  pthread_mutex_t rate_mutex;
  pthread_mutex_t upload_mutex;
  unsigned uploads_active;
  MpRateSlot rate_slots[MP_RATE_SLOTS];
} MpApp;

typedef struct {
  char path[MP_PATH_MAX];
  char filename[512];
  int64_t size;
  int stored;
  FILE *stream;
} MpUploadFile;

typedef struct {
  MpApp *app;
  MpUploadFile files[MP_MAX_UPLOAD_FILES];
  size_t count;
  int current_file;
  int64_t request_bytes;
  int error_status;
} MpUploadState;

int mp_config_load(MpConfig *config, const char *path);
int mp_database_open(MpDatabase *database, const char *path);
void mp_database_close(MpDatabase *database);
int mp_database_ping(MpDatabase *database);
int mp_database_create_batch(MpDatabase *database, const char *id, const char *ip, const char *user_agent);
int mp_database_create_image(MpDatabase *database, const MpImage *image);
int mp_database_get_image(MpDatabase *database, const char *id, MpImage *image);
json_object *mp_database_get_batch(MpDatabase *database, const char *id, const MpApp *app, const char *origin);

int mp_curl_init(void);
void mp_curl_shutdown(void);
int mp_telegram_upload(MpApp *app, const MpUploadFile *file, MpImage *result, MpTelegramUploadFailure *failure);
int mp_telegram_fetch(MpApp *app, const MpImage *image, const char *output_path);
int mp_cache_init(MpApp *app);
void mp_cache_close(MpApp *app);
int mp_cache_seed(MpApp *app, const MpImage *image, const char *source_path);
int mp_cache_acquire(MpApp *app, const MpImage *image, MpCacheLease *lease);
void mp_cache_release(MpApp *app, MpCacheLease *lease);
void mp_cache_stats(MpApp *app, MpCacheStats *stats);
json_object *mp_image_result(const MpApp *app, const MpImage *image, const char *origin);
int mp_send_json(struct mg_connection *connection, int status, json_object *body);
int mp_send_text(struct mg_connection *connection, int status, const char *body);
int mp_rate_allow(MpApp *app, const char *ip);
void mp_get_client_ip(const struct mg_connection *connection, char *output, size_t size);
int mp_handle_upload(struct mg_connection *connection, MpApp *app, const struct mg_request_info *request);

int mp_server_run(MpApp *app);

#endif
