#define _POSIX_C_SOURCE 200809L
#include "mypicture.h"

#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static const char *image_columns =
    "id,batch_id,original_filename,mime_type,size_bytes,sha256,width,height,"
    "telegram_chat_id,telegram_message_id,telegram_file_id,telegram_unique_id,"
    "created_at,updated_at,deleted_at";

static int configure_connection(sqlite3 *db) {
  sqlite3_busy_timeout(db, 5000);
  return sqlite3_exec(db,
                      "PRAGMA foreign_keys=ON;"
                      "PRAGMA synchronous=NORMAL;"
                      "PRAGMA temp_store=FILE;",
                      NULL,
                      NULL,
                      NULL);
}

static int open_connection(sqlite3 **db, const char *path) {
  int result = sqlite3_open_v2(path,
                               db,
                               SQLITE_OPEN_READWRITE | SQLITE_OPEN_CREATE | SQLITE_OPEN_NOMUTEX,
                               NULL);
  if (result != SQLITE_OK) {
    if (*db != NULL) sqlite3_close(*db);
    *db = NULL;
    return result;
  }
  return configure_connection(*db);
}

int mp_database_open(MpDatabase *database, const char *path) {
  memset(database, 0, sizeof(*database));
  if (pthread_mutex_init(&database->readers_mutex, NULL) != 0 ||
      pthread_cond_init(&database->readers_available, NULL) != 0 ||
      pthread_mutex_init(&database->writer_mutex, NULL) != 0) {
    return SQLITE_ERROR;
  }
  if (open_connection(&database->writer, path) != SQLITE_OK) return SQLITE_CANTOPEN;
  if (sqlite3_exec(database->writer, "PRAGMA journal_mode=WAL;", NULL, NULL, NULL) != SQLITE_OK) {
    return SQLITE_ERROR;
  }

  static const char *schema[] = {
      "CREATE TABLE IF NOT EXISTS upload_batches ("
      "id TEXT PRIMARY KEY,source_ip TEXT NOT NULL DEFAULT '',user_agent TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL);",
      "CREATE TABLE IF NOT EXISTS images ("
      "id TEXT PRIMARY KEY,batch_id TEXT NOT NULL DEFAULT '',original_filename TEXT NOT NULL,mime_type TEXT NOT NULL,"
      "size_bytes INTEGER NOT NULL,sha256 TEXT NOT NULL,width INTEGER NOT NULL DEFAULT 0,height INTEGER NOT NULL DEFAULT 0,"
      "telegram_chat_id TEXT NOT NULL,telegram_message_id INTEGER NOT NULL,telegram_file_id TEXT NOT NULL,"
      "telegram_unique_id TEXT NOT NULL,access_mode TEXT NOT NULL DEFAULT 'public',geo_policy_mode TEXT NOT NULL DEFAULT 'none',"
      "geo_countries TEXT NOT NULL DEFAULT '',hotlink_policy TEXT NOT NULL DEFAULT 'allow',require_confirm INTEGER NOT NULL DEFAULT 0,"
      "sensitive_mode TEXT NOT NULL DEFAULT 'normal',sensitive_reason TEXT NOT NULL DEFAULT '',sensitive_note TEXT NOT NULL DEFAULT '',"
      "deleted_at TEXT,delete_reason TEXT NOT NULL DEFAULT '',created_at TEXT NOT NULL,updated_at TEXT NOT NULL,"
      "FOREIGN KEY(batch_id) REFERENCES upload_batches(id));",
      "CREATE INDEX IF NOT EXISTS idx_images_batch_id ON images(batch_id);",
      "CREATE INDEX IF NOT EXISTS idx_images_sha256 ON images(sha256);",
      "CREATE INDEX IF NOT EXISTS idx_images_created_at ON images(created_at);",
      NULL};

  for (size_t i = 0; schema[i] != NULL; ++i) {
    if (sqlite3_exec(database->writer, schema[i], NULL, NULL, NULL) != SQLITE_OK) return SQLITE_ERROR;
  }

  for (size_t i = 0; i < MP_DB_READERS; ++i) {
    if (open_connection(&database->readers[i], path) != SQLITE_OK) return SQLITE_CANTOPEN;
    if (sqlite3_prepare_v2(database->readers[i], "SELECT 1", -1, &database->reader_ping_statements[i], NULL) != SQLITE_OK) {
      return SQLITE_ERROR;
    }
    char query[256];
    int length = snprintf(query, sizeof(query), "SELECT %s FROM images WHERE id=?1", image_columns);
    if (length <= 0 || (size_t)length >= sizeof(query) ||
        sqlite3_prepare_v2(database->readers[i], query, -1, &database->reader_image_statements[i], NULL) != SQLITE_OK) {
      return SQLITE_ERROR;
    }
  }
  return SQLITE_OK;
}

void mp_database_close(MpDatabase *database) {
  if (database->writer != NULL) sqlite3_close(database->writer);
  for (size_t i = 0; i < MP_DB_READERS; ++i) {
    if (database->reader_image_statements[i] != NULL) sqlite3_finalize(database->reader_image_statements[i]);
    if (database->reader_ping_statements[i] != NULL) sqlite3_finalize(database->reader_ping_statements[i]);
    if (database->readers[i] != NULL) sqlite3_close(database->readers[i]);
  }
  pthread_mutex_destroy(&database->writer_mutex);
  pthread_cond_destroy(&database->readers_available);
  pthread_mutex_destroy(&database->readers_mutex);
}

static sqlite3 *acquire_reader(MpDatabase *database, size_t *slot) {
  pthread_mutex_lock(&database->readers_mutex);
  for (;;) {
    for (size_t i = 0; i < MP_DB_READERS; ++i) {
      if (database->reader_busy[i] == 0) {
        database->reader_busy[i] = 1;
        *slot = i;
        pthread_mutex_unlock(&database->readers_mutex);
        return database->readers[i];
      }
    }
    pthread_cond_wait(&database->readers_available, &database->readers_mutex);
  }
}

static void release_reader(MpDatabase *database, size_t slot) {
  pthread_mutex_lock(&database->readers_mutex);
  database->reader_busy[slot] = 0;
  pthread_cond_signal(&database->readers_available);
  pthread_mutex_unlock(&database->readers_mutex);
}

int mp_database_ping(MpDatabase *database) {
  size_t slot = 0;
  (void)acquire_reader(database, &slot);
  sqlite3_stmt *statement = database->reader_ping_statements[slot];
  int result = statement == NULL ? SQLITE_MISUSE : sqlite3_step(statement);
  if (statement != NULL) (void)sqlite3_reset(statement);
  release_reader(database, slot);
  return result == SQLITE_ROW ? SQLITE_OK : result;
}

static void copy_column_text(sqlite3_stmt *statement, int column, char *target, size_t target_size) {
  const unsigned char *value = sqlite3_column_text(statement, column);
  if (target_size == 0) return;
  if (value == NULL) {
    target[0] = '\0';
    return;
  }
  (void)snprintf(target, target_size, "%s", (const char *)value);
}

static void read_image(sqlite3_stmt *statement, MpImage *image) {
  memset(image, 0, sizeof(*image));
  copy_column_text(statement, 0, image->id, sizeof(image->id));
  copy_column_text(statement, 1, image->batch_id, sizeof(image->batch_id));
  copy_column_text(statement, 2, image->original_filename, sizeof(image->original_filename));
  copy_column_text(statement, 3, image->mime_type, sizeof(image->mime_type));
  image->size_bytes = sqlite3_column_int64(statement, 4);
  copy_column_text(statement, 5, image->sha256, sizeof(image->sha256));
  image->width = sqlite3_column_int(statement, 6);
  image->height = sqlite3_column_int(statement, 7);
  copy_column_text(statement, 8, image->telegram_chat_id, sizeof(image->telegram_chat_id));
  image->telegram_message_id = sqlite3_column_int64(statement, 9);
  copy_column_text(statement, 10, image->telegram_file_id, sizeof(image->telegram_file_id));
  copy_column_text(statement, 11, image->telegram_unique_id, sizeof(image->telegram_unique_id));
  copy_column_text(statement, 12, image->created_at, sizeof(image->created_at));
  copy_column_text(statement, 13, image->updated_at, sizeof(image->updated_at));
  image->deleted = sqlite3_column_type(statement, 14) != SQLITE_NULL;
}

int mp_database_get_image(MpDatabase *database, const char *id, MpImage *image) {
  size_t slot = 0;
  (void)acquire_reader(database, &slot);
  sqlite3_stmt *statement = database->reader_image_statements[slot];
  int result = statement == NULL ? SQLITE_MISUSE : sqlite3_clear_bindings(statement);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 1, id, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_step(statement);
  if (result == SQLITE_ROW) read_image(statement, image);
  if (statement != NULL) {
    (void)sqlite3_reset(statement);
    (void)sqlite3_clear_bindings(statement);
  }
  release_reader(database, slot);
  return result == SQLITE_ROW ? SQLITE_OK : result;
}

static void utc_now(char *buffer, size_t buffer_size) {
  time_t now = time(NULL);
  struct tm value;
  if (gmtime_r(&now, &value) == NULL) {
    (void)snprintf(buffer, buffer_size, "1970-01-01T00:00:00Z");
    return;
  }
  (void)strftime(buffer, buffer_size, "%Y-%m-%dT%H:%M:%SZ", &value);
}

int mp_database_create_batch(MpDatabase *database, const char *id, const char *ip, const char *user_agent) {
  char created_at[32];
  utc_now(created_at, sizeof(created_at));
  pthread_mutex_lock(&database->writer_mutex);
  sqlite3_stmt *statement = NULL;
  int result = sqlite3_prepare_v2(database->writer,
                                  "INSERT INTO upload_batches(id,source_ip,user_agent,created_at) VALUES(?1,?2,?3,?4)",
                                  -1,
                                  &statement,
                                  NULL);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 1, id, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 2, ip, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 3, user_agent, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 4, created_at, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_step(statement);
  if (statement != NULL) sqlite3_finalize(statement);
  pthread_mutex_unlock(&database->writer_mutex);
  return result == SQLITE_DONE ? SQLITE_OK : result;
}

int mp_database_create_image(MpDatabase *database, const MpImage *image) {
  char now[32];
  utc_now(now, sizeof(now));
  pthread_mutex_lock(&database->writer_mutex);
  sqlite3_stmt *statement = NULL;
  const char *query =
      "INSERT INTO images(id,batch_id,original_filename,mime_type,size_bytes,sha256,width,height,"
      "telegram_chat_id,telegram_message_id,telegram_file_id,telegram_unique_id,access_mode,geo_policy_mode,"
      "hotlink_policy,sensitive_mode,created_at,updated_at) "
      "VALUES(?1,?2,?3,?4,?5,?6,?7,?8,?9,?10,?11,?12,'public','none','allow','normal',?13,?13)";
  int result = sqlite3_prepare_v2(database->writer, query, -1, &statement, NULL);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 1, image->id, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 2, image->batch_id, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 3, image->original_filename, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 4, image->mime_type, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_int64(statement, 5, image->size_bytes);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 6, image->sha256, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_int(statement, 7, image->width);
  if (result == SQLITE_OK) result = sqlite3_bind_int(statement, 8, image->height);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 9, image->telegram_chat_id, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_int64(statement, 10, image->telegram_message_id);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 11, image->telegram_file_id, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 12, image->telegram_unique_id, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 13, now, -1, SQLITE_TRANSIENT);
  if (result == SQLITE_OK) result = sqlite3_step(statement);
  if (statement != NULL) sqlite3_finalize(statement);
  pthread_mutex_unlock(&database->writer_mutex);
  return result == SQLITE_DONE ? SQLITE_OK : result;
}

json_object *mp_database_get_batch(MpDatabase *database, const char *id, const MpApp *app, const char *origin) {
  size_t slot = 0;
  sqlite3 *db = acquire_reader(database, &slot);
  char query[256];
  (void)snprintf(query, sizeof(query), "SELECT %s FROM images WHERE batch_id=?1 ORDER BY rowid", image_columns);
  sqlite3_stmt *statement = NULL;
  int result = sqlite3_prepare_v2(db, query, -1, &statement, NULL);
  if (result == SQLITE_OK) result = sqlite3_bind_text(statement, 1, id, -1, SQLITE_TRANSIENT);
  json_object *body = json_object_new_object();
  json_object *images = json_object_new_array();
  if (body == NULL || images == NULL) {
    if (body != NULL) json_object_put(body);
    if (images != NULL) json_object_put(images);
    if (statement != NULL) sqlite3_finalize(statement);
    release_reader(database, slot);
    return NULL;
  }
  int found = 0;
  while (result == SQLITE_OK && (result = sqlite3_step(statement)) == SQLITE_ROW) {
    MpImage image;
    read_image(statement, &image);
    ++found;
    if (!image.deleted) json_object_array_add(images, mp_image_result(app, &image, origin));
    result = SQLITE_OK;
  }
  if (statement != NULL) sqlite3_finalize(statement);
  release_reader(database, slot);
  if (result != SQLITE_DONE || found == 0) {
    json_object_put(body);
    json_object_put(images);
    return NULL;
  }
  json_object_object_add(body, "ok", json_object_new_boolean(1));
  json_object_object_add(body, "batch_id", json_object_new_string(id));
  json_object_object_add(body, "images", images);
  return body;
}
