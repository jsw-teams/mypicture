#define _POSIX_C_SOURCE 200809L
#include "mypicture.h"

#include <ctype.h>
#include <errno.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <unistd.h>

static volatile sig_atomic_t stop_requested = 0;

static void request_stop(int signal_number) {
  (void)signal_number;
  stop_requested = 1;
}

static int add_header(struct mg_connection *connection, const char *name, const char *value) {
  return mg_response_header_add(connection, name, value, -1);
}

static void add_security_headers(struct mg_connection *connection) {
  (void)add_header(connection, "Referrer-Policy", "strict-origin-when-cross-origin");
  (void)add_header(connection, "X-Content-Type-Options", "nosniff");
  (void)add_header(connection, "X-Frame-Options", "DENY");
  (void)add_header(connection, "Permissions-Policy", "camera=(), microphone=(), geolocation=()");
}

int mp_send_json(struct mg_connection *connection, int status, json_object *body) {
  if (body == NULL) body = json_object_new_object();
  const char *text = body == NULL ? "{}" : json_object_to_json_string_ext(body, JSON_C_TO_STRING_PLAIN);
  size_t length = strlen(text);
  char content_length[32];
  (void)snprintf(content_length, sizeof(content_length), "%zu", length);
  (void)mg_response_header_start(connection, status);
  add_security_headers(connection);
  (void)add_header(connection, "Content-Type", "application/json; charset=utf-8");
  (void)add_header(connection, "Cache-Control", "no-store");
  (void)add_header(connection, "Content-Length", content_length);
  (void)mg_response_header_send(connection);
  const struct mg_request_info *request = mg_get_request_info(connection);
  int result = 0;
  if (request == NULL || request->request_method == NULL || strcmp(request->request_method, "HEAD") != 0) {
    result = mg_write(connection, text, length);
  }
  if (body != NULL) json_object_put(body);
  return result < 0 ? -1 : status;
}

int mp_send_text(struct mg_connection *connection, int status, const char *body) {
  const char *text = body == NULL ? "" : body;
  size_t length = strlen(text);
  char content_length[32];
  (void)snprintf(content_length, sizeof(content_length), "%zu", length);
  (void)mg_response_header_start(connection, status);
  add_security_headers(connection);
  (void)add_header(connection, "Content-Type", "text/plain; charset=utf-8");
  (void)add_header(connection, "Content-Length", content_length);
  (void)mg_response_header_send(connection);
  const struct mg_request_info *request = mg_get_request_info(connection);
  int result = 0;
  if (request == NULL || request->request_method == NULL || strcmp(request->request_method, "HEAD") != 0) {
    result = mg_write(connection, text, length);
  }
  return result < 0 ? -1 : status;
}

static int send_error_json(struct mg_connection *connection, int status, const char *message) {
  json_object *body = json_object_new_object();
  if (body != NULL) {
    json_object_object_add(body, "ok", json_object_new_boolean(0));
    json_object_object_add(body, "error", json_object_new_string(message));
  }
  return mp_send_json(connection, status, body);
}

static int valid_image_id(const char *id) {
  if (id == NULL || strlen(id) != 16) return 0;
  for (size_t i = 0; i < 16; ++i) {
    if (!((id[i] >= '0' && id[i] <= '9') || (id[i] >= 'a' && id[i] <= 'f'))) return 0;
  }
  return 1;
}

void mp_get_client_ip(const struct mg_connection *connection, char *output, size_t size) {
  const char *value = mg_get_header(connection, "CF-Connecting-IP");
  if (value == NULL || value[0] == '\0') value = mg_get_header(connection, "X-Forwarded-For");
  if (value == NULL || value[0] == '\0') {
    const struct mg_request_info *request = mg_get_request_info(connection);
    value = request == NULL ? "unknown" : request->remote_addr;
  }
  size_t length = strcspn(value, ",");
  if (length >= size) length = size - 1;
  memcpy(output, value, length);
  output[length] = '\0';
  while (length > 0 && isspace((unsigned char)output[length - 1])) output[--length] = '\0';
  size_t start = 0;
  while (output[start] != '\0' && isspace((unsigned char)output[start])) ++start;
  if (start > 0) memmove(output, output + start, strlen(output + start) + 1);
}

int mp_rate_allow(MpApp *app, const char *ip) {
  if (app->config.upload_rate_limit_per_min <= 0) return 1;
  time_t now = time(NULL);
  unsigned hash = 2166136261u;
  for (const unsigned char *p = (const unsigned char *)ip; *p != '\0'; ++p) hash = (hash ^ *p) * 16777619u;
  size_t first = (size_t)(hash % MP_RATE_SLOTS);
  pthread_mutex_lock(&app->rate_mutex);
  MpRateSlot *slot = NULL;
  for (size_t step = 0; step < MP_RATE_SLOTS; ++step) {
    MpRateSlot *candidate = &app->rate_slots[(first + step) % MP_RATE_SLOTS];
    if (candidate->ip[0] == '\0' || strcmp(candidate->ip, ip) == 0 || now - candidate->last_seen > 120) {
      slot = candidate;
      break;
    }
  }
  if (slot == NULL) slot = &app->rate_slots[first];
  if (strcmp(slot->ip, ip) != 0 || now < slot->last_seen || now - slot->last_seen > 120) {
    memset(slot, 0, sizeof(*slot));
    (void)snprintf(slot->ip, sizeof(slot->ip), "%s", ip);
    slot->last_seen = now;
  } else {
    time_t elapsed = now - slot->last_seen;
    if (elapsed >= MP_RATE_WINDOW_SECONDS) {
      memset(slot->hit_buckets, 0, sizeof(slot->hit_buckets));
      slot->hits = 0;
    } else {
      for (time_t second = 1; second <= elapsed; ++second) {
        size_t expired = (size_t)((slot->last_seen + second) % MP_RATE_WINDOW_SECONDS);
        slot->hits -= slot->hit_buckets[expired];
        slot->hit_buckets[expired] = 0;
      }
    }
    slot->last_seen = now;
  }
  uint64_t limit = (uint64_t)app->config.upload_rate_limit_per_min;
  if (slot->hits >= limit) {
    pthread_mutex_unlock(&app->rate_mutex);
    return 0;
  }
  size_t bucket = (size_t)(now % MP_RATE_WINDOW_SECONDS);
  ++slot->hit_buckets[bucket];
  ++slot->hits;
  pthread_mutex_unlock(&app->rate_mutex);
  return 1;
}

static json_object *mime_types_json(const char *csv) {
  json_object *array = json_object_new_array();
  if (array == NULL) return NULL;
  char copy[sizeof(((MpConfig *)0)->allowed_mimes)];
  (void)snprintf(copy, sizeof(copy), "%s", csv);
  char *save = NULL;
  for (char *part = strtok_r(copy, ",", &save); part != NULL; part = strtok_r(NULL, ",", &save)) {
    while (isspace((unsigned char)*part)) ++part;
    size_t length = strlen(part);
    while (length > 0 && isspace((unsigned char)part[length - 1])) part[--length] = '\0';
    if (length > 0) json_object_array_add(array, json_object_new_string(part));
  }
  return array;
}

json_object *mp_image_result(const MpApp *app, const MpImage *image, const char *origin) {
  char base[1200];
  if (app->config.media_base_url[0] != '\0') {
    (void)snprintf(base, sizeof(base), "%s", app->config.media_base_url);
  } else {
    (void)snprintf(base, sizeof(base), "%s/file", origin == NULL ? "" : origin);
  }
  size_t length = strlen(base);
  while (length > 0 && base[length - 1] == '/') base[--length] = '\0';
  char url[1400];
  char download_url[1440];
  (void)snprintf(url, sizeof(url), "%s/%s", base, image->id);
  (void)snprintf(download_url, sizeof(download_url), "%s?download=1", url);

  json_object *body = json_object_new_object();
  if (body == NULL) return NULL;
  json_object_object_add(body, "ok", json_object_new_boolean(1));
  json_object_object_add(body, "id", json_object_new_string(image->id));
  json_object_object_add(body, "name", json_object_new_string(image->original_filename));
  json_object_object_add(body, "url", json_object_new_string(url));
  json_object_object_add(body, "download_url", json_object_new_string(download_url));
  json_object_object_add(body, "mime_type", json_object_new_string(image->mime_type));
  json_object_object_add(body, "size_bytes", json_object_new_int64(image->size_bytes));
  json_object_object_add(body, "width", json_object_new_int(image->width));
  json_object_object_add(body, "height", json_object_new_int(image->height));
  json_object_object_add(body, "created_at", json_object_new_string(image->created_at));
  return body;
}

static int send_image_file(struct mg_connection *connection, const MpImage *image, FILE *file, int64_t file_size, time_t modified_at) {
  if (file == NULL || file_size < 0) return send_error_json(connection, 502, "image cache unavailable");
  off_t size = (off_t)file_size;
  char etag[72];
  (void)snprintf(etag, sizeof(etag), "\"%s\"", image->sha256);
  const char *if_none_match = mg_get_header(connection, "If-None-Match");
  const char *range = mg_get_header(connection, "Range");
  const struct mg_request_info *request = mg_get_request_info(connection);
  int is_head = request != NULL && request->request_method != NULL && strcmp(request->request_method, "HEAD") == 0;
  int status = 200;
  off_t start = 0;
  off_t end = size > 0 ? size - 1 : 0;
  if (if_none_match != NULL && strcmp(if_none_match, etag) == 0) status = 304;
  if (status != 304 && range != NULL && strncmp(range, "bytes=", 6) == 0 && strchr(range + 6, ',') == NULL && size > 0) {
    const char *dash = strchr(range + 6, '-');
    if (dash != NULL) {
      if (dash == range + 6) {
        long long suffix = strtoll(dash + 1, NULL, 10);
        if (suffix > 0 && suffix <= size) { start = size - (off_t)suffix; status = 206; }
      } else {
        char number[32];
        size_t count = (size_t)(dash - (range + 6));
        if (count < sizeof(number)) {
          memcpy(number, range + 6, count); number[count] = '\0';
          long long parsed_start = strtoll(number, NULL, 10);
          long long parsed_end = dash[1] == '\0' ? (long long)size - 1 : strtoll(dash + 1, NULL, 10);
          if (parsed_start >= 0 && parsed_start < size && parsed_end >= parsed_start) {
            start = (off_t)parsed_start;
            end = (off_t)(parsed_end >= size ? size - 1 : parsed_end);
            status = 206;
          }
        }
      }
    }
  }
  off_t length = status == 304 ? 0 : end - start + 1;
  char content_length[40];
  (void)snprintf(content_length, sizeof(content_length), "%lld", (long long)length);
  char date[40] = "";
  struct tm modified;
  if (gmtime_r(&modified_at, &modified) != NULL) (void)strftime(date, sizeof(date), "%a, %d %b %Y %H:%M:%S GMT", &modified);

  (void)mg_response_header_start(connection, status);
  add_security_headers(connection);
  (void)add_header(connection, "Content-Type", image->mime_type);
  (void)add_header(connection, "Cache-Control", "public, max-age=86400, immutable");
  (void)add_header(connection, "Cloudflare-CDN-Cache-Control", "public, s-maxage=2592000, immutable, stale-if-error=2592000");
  (void)add_header(connection, "ETag", etag);
  char cache_tag[32];
  (void)snprintf(cache_tag, sizeof(cache_tag), "img:%s", image->id);
  (void)add_header(connection, "Cache-Tag", cache_tag);
  (void)add_header(connection, "Accept-Ranges", "bytes");
  (void)add_header(connection, "Content-Length", content_length);
  if (date[0] != '\0') (void)add_header(connection, "Last-Modified", date);
  if (status == 206) {
    char content_range[96];
    (void)snprintf(content_range, sizeof(content_range), "bytes %lld-%lld/%lld", (long long)start, (long long)end, (long long)size);
    (void)add_header(connection, "Content-Range", content_range);
  }
  const struct mg_request_info *ri = mg_get_request_info(connection);
  if (ri != NULL && ri->query_string != NULL && strstr(ri->query_string, "download=1") != NULL) {
    char encoded[1536];
    size_t used = 0;
    static const char hex[] = "0123456789ABCDEF";
    for (const unsigned char *p = (const unsigned char *)image->original_filename; *p != '\0' && used + 4 < sizeof(encoded); ++p) {
      if (isalnum(*p) || strchr("!#$&+-.^_`|~", *p) != NULL) encoded[used++] = (char)*p;
      else { encoded[used++] = '%'; encoded[used++] = hex[*p >> 4]; encoded[used++] = hex[*p & 15]; }
    }
    encoded[used] = '\0';
    char disposition[1600];
    (void)snprintf(disposition, sizeof(disposition), "attachment; filename*=UTF-8''%s", encoded);
    (void)add_header(connection, "Content-Disposition", disposition);
  }
  (void)mg_response_header_send(connection);
  if (status == 304 || is_head) return status;
  if (fseeko(file, start, SEEK_SET) != 0) return -1;
  char buffer[65536];
  off_t remaining = length;
  while (remaining > 0) {
    size_t wanted = remaining > (off_t)sizeof(buffer) ? sizeof(buffer) : (size_t)remaining;
    size_t read_count = fread(buffer, 1, wanted, file);
    if (read_count == 0 || mg_write(connection, buffer, read_count) < 0) break;
    remaining -= (off_t)read_count;
  }
  return remaining == 0 ? status : -1;
}

static int handle_health(struct mg_connection *connection, MpApp *app) {
  if (mp_database_ping(&app->database) != SQLITE_OK) return mp_send_text(connection, 503, "storage unavailable\n");
  json_object *body = json_object_new_object();
  json_object *cache = json_object_new_object();
  if (body != NULL) json_object_object_add(body, "ok", json_object_new_boolean(1));
  if (body != NULL && cache != NULL) {
    MpCacheStats stats;
    mp_cache_stats(app, &stats);
    uint64_t requests = stats.hits + stats.misses;
    json_object_object_add(cache, "l1_bytes", json_object_new_int64(stats.bytes));
    json_object_object_add(cache, "l1_entries", json_object_new_uint64(stats.entries));
    json_object_object_add(cache, "l1_hits", json_object_new_uint64(stats.hits));
    json_object_object_add(cache, "l1_misses", json_object_new_uint64(stats.misses));
    json_object_object_add(cache, "l1_hit_rate", json_object_new_double(requests == 0 ? 0.0 : (double)stats.hits / (double)requests));
    json_object_object_add(body, "cache", cache);
  } else if (cache != NULL) {
    json_object_put(cache);
  }
  return mp_send_json(connection, 200, body);
}

static int handle_bootstrap(struct mg_connection *connection, MpApp *app) {
  const struct mg_request_info *request = mg_get_request_info(connection);
  if (request == NULL || strcmp(request->request_method, "GET") != 0) return mp_send_text(connection, 405, "method not allowed\n");
  json_object *body = json_object_new_object();
  json_object *upload = json_object_new_object();
  if (body == NULL || upload == NULL) {
    if (body != NULL) json_object_put(body);
    if (upload != NULL) json_object_put(upload);
    return mp_send_text(connection, 500, "internal server error\n");
  }
  json_object_object_add(body, "ok", json_object_new_boolean(1));
  json_object_object_add(upload, "available", json_object_new_boolean(app->config.telegram_bot_token[0] != '\0' && app->config.telegram_chat_id[0] != '\0'));
  json_object_object_add(upload, "max_bytes", json_object_new_int64(app->config.upload_max_bytes));
  json_object_object_add(upload, "max_files", json_object_new_int(MP_MAX_UPLOAD_FILES));
  json_object_object_add(upload, "mime_types", mime_types_json(app->config.allowed_mimes));
  json_object_object_add(body, "upload", upload);
  json_object_object_add(body, "media_base_url", json_object_new_string(app->config.media_base_url));
  return mp_send_json(connection, 200, body);
}

static void request_origin(struct mg_connection *connection, char *origin, size_t size) {
  const char *host = mg_get_header(connection, "X-Forwarded-Host");
  if (host == NULL || host[0] == '\0') host = mg_get_header(connection, "Host");
  if (host == NULL || host[0] == '\0') host = "127.0.0.1";
  size_t host_length = strcspn(host, ",");
  char host_copy[256];
  if (host_length >= sizeof(host_copy)) host_length = sizeof(host_copy) - 1;
  memcpy(host_copy, host, host_length); host_copy[host_length] = '\0';
  const char *scheme = mg_get_header(connection, "X-Forwarded-Proto");
  if (scheme == NULL || (strcmp(scheme, "http") != 0 && strcmp(scheme, "https") != 0)) {
    const struct mg_request_info *request = mg_get_request_info(connection);
    scheme = request != NULL && request->is_ssl ? "https" : "http";
  }
  (void)snprintf(origin, size, "%s://%s", scheme, host_copy);
}

static int handle_batch(struct mg_connection *connection, MpApp *app, const char *batch_id) {
  const struct mg_request_info *request = mg_get_request_info(connection);
  if (request == NULL || strcmp(request->request_method, "GET") != 0) return mp_send_text(connection, 405, "method not allowed\n");
  if (batch_id[0] == '\0') return send_error_json(connection, 404, "batch not found");
  char origin[320];
  request_origin(connection, origin, sizeof(origin));
  json_object *body = mp_database_get_batch(&app->database, batch_id, app, origin);
  return body == NULL ? send_error_json(connection, 404, "batch not found") : mp_send_json(connection, 200, body);
}

static int handle_file_info(struct mg_connection *connection, MpApp *app, const char *id) {
  const struct mg_request_info *request = mg_get_request_info(connection);
  if (request == NULL || strcmp(request->request_method, "GET") != 0) return mp_send_text(connection, 405, "method not allowed\n");
  if (!valid_image_id(id)) return mp_send_text(connection, 404, "404 page not found\n");
  MpImage image;
  if (mp_database_get_image(&app->database, id, &image) != SQLITE_OK || image.deleted) return mp_send_text(connection, 404, "404 page not found\n");
  char origin[320];
  request_origin(connection, origin, sizeof(origin));
  return mp_send_json(connection, 200, mp_image_result(app, &image, origin));
}

static int handle_image(struct mg_connection *connection, MpApp *app, const char *id) {
  const struct mg_request_info *request = mg_get_request_info(connection);
  if (request == NULL || (strcmp(request->request_method, "GET") != 0 && strcmp(request->request_method, "HEAD") != 0)) {
    return mp_send_text(connection, 405, "method not allowed\n");
  }
  if (!valid_image_id(id)) return mp_send_text(connection, 404, "404 page not found\n");
  MpImage image;
  if (mp_database_get_image(&app->database, id, &image) != SQLITE_OK || image.deleted) return mp_send_text(connection, 404, "404 page not found\n");
  MpCacheLease lease;
  if (mp_cache_acquire(app, &image, &lease) != 0) {
    json_object *body = json_object_new_object();
    if (body != NULL) { json_object_object_add(body, "ok", json_object_new_boolean(0)); json_object_object_add(body, "error", json_object_new_string("image transfer temporarily unavailable")); }
    (void)mg_response_header_start(connection, 502);
    add_security_headers(connection);
    (void)add_header(connection, "Cache-Control", "no-store");
    (void)add_header(connection, "Content-Type", "application/json; charset=utf-8");
    const char *text = body == NULL ? "{}" : json_object_to_json_string_ext(body, JSON_C_TO_STRING_PLAIN);
    char length[32]; (void)snprintf(length, sizeof(length), "%zu", strlen(text));
    (void)add_header(connection, "Content-Length", length);
    (void)mg_response_header_send(connection);
    if (request->request_method == NULL || strcmp(request->request_method, "HEAD") != 0) (void)mg_write(connection, text, strlen(text));
    if (body != NULL) json_object_put(body);
    return 502;
  }
  int result = send_image_file(connection, &image, lease.stream, lease.size_bytes, lease.modified_at);
  mp_cache_release(app, &lease);
  return result;
}

static int begin_request(struct mg_connection *connection) {
  const struct mg_request_info *request = mg_get_request_info(connection);
  struct mg_context *context = mg_get_context(connection);
  MpApp *app = context == NULL ? NULL : (MpApp *)mg_get_user_data(context);
  if (request == NULL || app == NULL || request->local_uri == NULL || request->request_method == NULL) return mp_send_text(connection, 500, "internal server error\n");
  const char *path = request->local_uri;
  if (strcmp(path, "/healthz") == 0) return handle_health(connection, app);
  if (strcmp(path, "/api/bootstrap") == 0) return handle_bootstrap(connection, app);
  if (strncmp(path, "/api/uploads/", 13) == 0) return handle_batch(connection, app, path + 13);
  if (strncmp(path, "/api/file/", 10) == 0) {
    const char *id = path + 10;
    size_t length = strcspn(id, "/");
    if (length != 16 || strcmp(id + length, "/info") != 0) return mp_send_text(connection, 404, "404 page not found\n");
    char id_copy[17]; memcpy(id_copy, id, 16); id_copy[16] = '\0';
    return handle_file_info(connection, app, id_copy);
  }
  if (strcmp(path, "/upload") == 0) return mp_handle_upload(connection, app, request);
  if (strncmp(path, "/file/", 6) == 0) return handle_image(connection, app, path + 6);
  return mp_send_text(connection, 404, "404 page not found\n");
}

int mp_server_run(MpApp *app) {
  char threads[16];
  (void)snprintf(threads, sizeof(threads), "%d", app->config.worker_threads);
  const char *options[] = {
      "listening_ports", app->config.bind_addr,
      "num_threads", threads,
      "prespawn_threads", "4",
      "listen_backlog", "1024",
      "connection_queue", "512",
      "request_timeout_ms", "900000",
      "keep_alive_timeout_ms", "30",
      "max_request_size", "32768",
      "enable_keep_alive", "yes",
      "tcp_nodelay", "yes",
      "access_log_file", "",
      NULL};
  struct mg_callbacks callbacks;
  memset(&callbacks, 0, sizeof(callbacks));
  callbacks.begin_request = begin_request;
  struct mg_context *server = mg_start(&callbacks, app, options);
  if (server == NULL) return 1;
  (void)signal(SIGINT, request_stop);
  (void)signal(SIGTERM, request_stop);
  while (!stop_requested) sleep(1);
  mg_stop(server);
  return 0;
}
