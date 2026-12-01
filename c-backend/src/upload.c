#define _POSIX_C_SOURCE 200809L
#include "mypicture.h"

#include <ctype.h>
#include <errno.h>
#include <openssl/evp.h>
#include <openssl/rand.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <sys/stat.h>
#include <unistd.h>

static void clean_uploads(MpUploadState *state) {
  for (size_t i = 0; i < state->count; ++i) {
    if (state->files[i].stream != NULL) {
      (void)fclose(state->files[i].stream);
      state->files[i].stream = NULL;
    }
    if (state->files[i].path[0] != '\0') (void)unlink(state->files[i].path);
  }
}

static void safe_filename(const char *source, char *destination, size_t size) {
  const char *base = source == NULL ? "image" : source;
  for (const char *p = source; p != NULL && *p != '\0'; ++p) if (*p == '/' || *p == '\\') base = p + 1;
  size_t out = 0;
  for (const unsigned char *p = (const unsigned char *)base; *p != '\0' && out + 1 < size; ++p) {
    if (*p < 0x20 || *p == 0x7f) continue;
    destination[out++] = (char)*p;
  }
  if (out == 0) (void)snprintf(destination, size, "image");
  else destination[out] = '\0';
}

static int upload_field_found(const char *key, const char *filename, char *path, size_t path_size, void *user_data) {
  MpUploadState *state = (MpUploadState *)user_data;
  state->current_file = -1;
  if (path_size > 0) path[0] = '\0';
  // Browsers and intermediaries can use RFC 5987 filename* without the
  // legacy filename parameter. CivetWeb does not expose filename* here, so
  // accept the exact file field even when its optional filename is absent.
  // The payload is still size-limited and validated by its actual image bytes.
  if (key == NULL || strcmp(key, "files") != 0) return MG_FORM_FIELD_STORAGE_GET;
  if (state->count >= MP_MAX_UPLOAD_FILES) { state->error_status = 413; return MG_FORM_FIELD_STORAGE_ABORT; }
  char pattern[MP_PATH_MAX];
  int length = snprintf(pattern, sizeof(pattern), "%s/mypicture-XXXXXX", state->app->config.temp_dir);
  if (length <= 0 || (size_t)length >= sizeof(pattern)) {
    state->error_status = 500;
    return MG_FORM_FIELD_STORAGE_ABORT;
  }
  int fd = mkstemp(pattern);
  if (fd < 0) { state->error_status = 500; return MG_FORM_FIELD_STORAGE_ABORT; }
#ifdef _WIN32
  (void)chmod(pattern, S_IRUSR | S_IWUSR);
#else
  (void)fchmod(fd, S_IRUSR | S_IWUSR);
#endif
  FILE *stream = fdopen(fd, "wb");
  if (stream == NULL) {
    (void)close(fd);
    (void)unlink(pattern);
    state->error_status = 500;
    return MG_FORM_FIELD_STORAGE_ABORT;
  }
  MpUploadFile *file = &state->files[state->count];
  memset(file, 0, sizeof(*file));
  (void)snprintf(file->path, sizeof(file->path), "%s", pattern);
  safe_filename(filename, file->filename, sizeof(file->filename));
  file->stream = stream;
  state->current_file = (int)state->count;
  ++state->count;
  return MG_FORM_FIELD_STORAGE_GET;
}

static int upload_field_get(const char *key, const char *value, size_t value_size, void *user_data) {
  MpUploadState *state = (MpUploadState *)user_data;
  (void)key;
  if (state->request_bytes > MP_MAX_REQUEST_BYTES - 65536 ||
      (uint64_t)value_size > (uint64_t)(MP_MAX_REQUEST_BYTES - 65536 - state->request_bytes)) {
    state->error_status = 413;
    return MG_FORM_FIELD_HANDLE_ABORT;
  }
  state->request_bytes += (int64_t)value_size;
  if (state->current_file < 0) return MG_FORM_FIELD_HANDLE_GET;
  MpUploadFile *file = &state->files[(size_t)state->current_file];
  if (file->size > state->app->config.upload_max_bytes ||
      (uint64_t)value_size > (uint64_t)(state->app->config.upload_max_bytes - file->size)) {
    state->error_status = 413;
    return MG_FORM_FIELD_HANDLE_ABORT;
  }
  if (value_size > 0 && fwrite(value, 1, value_size, file->stream) != value_size) {
    state->error_status = 500;
    return MG_FORM_FIELD_HANDLE_ABORT;
  }
  file->size += (int64_t)value_size;
  return MG_FORM_FIELD_HANDLE_GET;
}

static int write_hex_random(char *output, size_t bytes) {
  unsigned char random[16];
  if (bytes > sizeof(random) || RAND_bytes(random, (int)bytes) != 1) return 0;
  static const char hex[] = "0123456789abcdef";
  for (size_t i = 0; i < bytes; ++i) {
    output[i * 2] = hex[random[i] >> 4];
    output[i * 2 + 1] = hex[random[i] & 15];
  }
  output[bytes * 2] = '\0';
  return 1;
}

static int image_hash(const char *path, char output[65], int64_t *size_out) {
  FILE *file = fopen(path, "rb");
  if (file == NULL) return 0;
  EVP_MD_CTX *context = EVP_MD_CTX_new();
  if (context == NULL || EVP_DigestInit_ex(context, EVP_sha256(), NULL) != 1) {
    if (context != NULL) EVP_MD_CTX_free(context);
    fclose(file);
    return 0;
  }
  unsigned char buffer[65536];
  int64_t total = 0;
  int ok = 1;
  for (;;) {
    size_t count = fread(buffer, 1, sizeof(buffer), file);
    if (count > 0) {
      total += (int64_t)count;
      if (EVP_DigestUpdate(context, buffer, count) != 1) { ok = 0; break; }
    }
    if (count < sizeof(buffer)) { if (ferror(file)) ok = 0; break; }
  }
  unsigned char digest[EVP_MAX_MD_SIZE];
  unsigned int digest_size = 0;
  if (fclose(file) != 0) ok = 0;
  if (ok && EVP_DigestFinal_ex(context, digest, &digest_size) == 1 && digest_size == 32) {
    static const char hex[] = "0123456789abcdef";
    for (unsigned int i = 0; i < digest_size; ++i) {
      output[i * 2] = hex[digest[i] >> 4]; output[i * 2 + 1] = hex[digest[i] & 15];
    }
    output[64] = '\0';
    *size_out = total;
  } else ok = 0;
  EVP_MD_CTX_free(context);
  return ok;
}

static uint32_t read_be32(const unsigned char *p) {
  return ((uint32_t)p[0] << 24) | ((uint32_t)p[1] << 16) | ((uint32_t)p[2] << 8) | p[3];
}

static int jpeg_dimensions(FILE *file, int *width, int *height) {
  if (fseeko(file, 2, SEEK_SET) != 0) return 0;
  for (unsigned attempt = 0; attempt < 4096; ++attempt) {
    int marker_start = fgetc(file);
    if (marker_start == EOF) return 0;
    if (marker_start != 0xff) continue;
    int marker;
    do { marker = fgetc(file); } while (marker == 0xff);
    if (marker == EOF || marker == 0xd9 || marker == 0xda) return 0;
    if (marker == 0xd8 || marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7)) continue;
    int high = fgetc(file), low = fgetc(file);
    if (high == EOF || low == EOF) return 0;
    unsigned length = ((unsigned)high << 8) | (unsigned)low;
    if (length < 2) return 0;
    if ((marker >= 0xc0 && marker <= 0xc3) || (marker >= 0xc5 && marker <= 0xc7) ||
        (marker >= 0xc9 && marker <= 0xcb) || (marker >= 0xcd && marker <= 0xcf)) {
      int precision = fgetc(file), h1 = fgetc(file), h2 = fgetc(file), w1 = fgetc(file), w2 = fgetc(file);
      (void)precision;
      if (h1 == EOF || h2 == EOF || w1 == EOF || w2 == EOF) return 0;
      *height = (h1 << 8) | h2;
      *width = (w1 << 8) | w2;
      return *height > 0 && *width > 0;
    }
    if (fseeko(file, (off_t)length - 2, SEEK_CUR) != 0) return 0;
  }
  return 0;
}

static int detect_image(const char *path, char *mime, size_t mime_size, int *width, int *height) {
  FILE *file = fopen(path, "rb");
  if (file == NULL) return 0;
  unsigned char head[32] = {0};
  size_t count = fread(head, 1, sizeof(head), file);
  *width = 0; *height = 0;
  if (count >= 24 && memcmp(head, "\x89PNG\r\n\x1a\n", 8) == 0) {
    (void)snprintf(mime, mime_size, "image/png");
    *width = (int)read_be32(head + 16); *height = (int)read_be32(head + 20);
  } else if (count >= 10 && (memcmp(head, "GIF87a", 6) == 0 || memcmp(head, "GIF89a", 6) == 0)) {
    (void)snprintf(mime, mime_size, "image/gif");
    *width = head[6] | ((int)head[7] << 8); *height = head[8] | ((int)head[9] << 8);
  } else if (count >= 12 && memcmp(head, "RIFF", 4) == 0 && memcmp(head + 8, "WEBP", 4) == 0) {
    (void)snprintf(mime, mime_size, "image/webp");
    if (count >= 30 && memcmp(head + 12, "VP8X", 4) == 0) {
      *width = 1 + head[24] + ((int)head[25] << 8) + ((int)head[26] << 16);
      *height = 1 + head[27] + ((int)head[28] << 8) + ((int)head[29] << 16);
    } else if (count >= 30 && memcmp(head + 12, "VP8L", 4) == 0 && head[20] == 0x2f) {
      *width = 1 + head[21] + ((int)(head[22] & 0x3f) << 8);
      *height = 1 + (head[22] >> 6) + ((int)head[23] << 2) + ((int)(head[24] & 0x0f) << 10);
    } else if (count >= 30 && memcmp(head + 12, "VP8 ", 4) == 0 && head[23] == 0x9d && head[24] == 0x01 && head[25] == 0x2a) {
      *width = (head[26] | ((int)head[27] << 8)) & 0x3fff;
      *height = (head[28] | ((int)head[29] << 8)) & 0x3fff;
    }
  } else if (count >= 3 && head[0] == 0xff && head[1] == 0xd8 && head[2] == 0xff) {
    (void)snprintf(mime, mime_size, "image/jpeg");
    (void)jpeg_dimensions(file, width, height);
  } else {
    fclose(file);
    return 0;
  }
  fclose(file);
  return 1;
}

static int mime_allowed(const char *mime, const char *csv) {
  char allowed[512];
  (void)snprintf(allowed, sizeof(allowed), "%s", csv);
  char *save = NULL;
  for (char *part = strtok_r(allowed, ",", &save); part != NULL; part = strtok_r(NULL, ",", &save)) {
    while (isspace((unsigned char)*part)) ++part;
    size_t length = strlen(part);
    while (length > 0 && isspace((unsigned char)part[length - 1])) part[--length] = '\0';
    if (strcmp(part, "*/*") == 0 || strcmp(part, "*") == 0 || strcasecmp(part, mime) == 0) return 1;
    size_t prefix_length = strlen(part);
    if (prefix_length >= 2 && part[prefix_length - 1] == '*' && part[prefix_length - 2] == '/') {
      if (strncasecmp(part, mime, prefix_length - 1) == 0) return 1;
    }
  }
  return 0;
}

static void request_origin(struct mg_connection *connection, char *origin, size_t size) {
  const char *host = mg_get_header(connection, "X-Forwarded-Host");
  if (host == NULL || host[0] == '\0') host = mg_get_header(connection, "Host");
  if (host == NULL) host = "127.0.0.1";
  size_t host_length = strcspn(host, ",");
  char clean_host[256];
  if (host_length >= sizeof(clean_host)) host_length = sizeof(clean_host) - 1;
  memcpy(clean_host, host, host_length); clean_host[host_length] = '\0';
  const char *scheme = mg_get_header(connection, "X-Forwarded-Proto");
  if (scheme == NULL || (strcmp(scheme, "http") != 0 && strcmp(scheme, "https") != 0)) {
    const struct mg_request_info *request = mg_get_request_info(connection);
    scheme = request != NULL && request->is_ssl ? "https" : "http";
  }
  (void)snprintf(origin, size, "%s://%s", scheme, clean_host);
}

static json_object *upload_error(const char *message, const char *batch_id, json_object *images) {
  json_object *body = json_object_new_object();
  if (body == NULL) { if (images != NULL) json_object_put(images); return NULL; }
  json_object_object_add(body, "ok", json_object_new_boolean(0));
  json_object_object_add(body, "error", json_object_new_string(message));
  if (batch_id != NULL) json_object_object_add(body, "batch_id", json_object_new_string(batch_id));
  if (images != NULL) json_object_object_add(body, "images", images);
  return body;
}

static int handle_upload(struct mg_connection *connection, MpApp *app, const struct mg_request_info *request) {
  if (strcmp(request->request_method, "POST") != 0) return mp_send_text(connection, 405, "method not allowed\n");
  char ip[48]; mp_get_client_ip(connection, ip, sizeof(ip));
  if (!mp_rate_allow(app, ip)) return mp_send_json(connection, 429, upload_error("上传过于频繁，请稍后再试", NULL, NULL));
  if (app->config.telegram_bot_token[0] == '\0' || app->config.telegram_chat_id[0] == '\0') return mp_send_json(connection, 503, upload_error("上传通道尚未配置", NULL, NULL));
  if (request->content_length > MP_MAX_REQUEST_BYTES) return mp_send_json(connection, 413, upload_error("无法解析上传表单", NULL, NULL));

  MpUploadState state;
  memset(&state, 0, sizeof(state)); state.app = app; state.current_file = -1;
  struct mg_form_data_handler handler;
  memset(&handler, 0, sizeof(handler));
  handler.field_found = upload_field_found;
  handler.field_get = upload_field_get;
  handler.user_data = &state;
  int parsed = mg_handle_form_request(connection, &handler);
  for (size_t i = 0; i < state.count; ++i) {
    MpUploadFile *file = &state.files[i];
    if (file->stream != NULL) {
      if (fclose(file->stream) != 0 && state.error_status == 0) state.error_status = 500;
      file->stream = NULL;
      file->stored = file->size > 0;
    }
  }
  if (parsed < 0 || state.error_status != 0) {
    int status = state.error_status == 0 ? 400 : state.error_status;
    clean_uploads(&state);
    return mp_send_json(connection, status, upload_error(status == 413 ? "一次最多上传 10 个文件或文件超出大小限制" : "无法解析上传表单", NULL, NULL));
  }
  if (state.count == 0) {
    clean_uploads(&state);
    return mp_send_json(connection, 400, upload_error("请选择至少一个图片文件", NULL, NULL));
  }
  for (size_t i = 0; i < state.count; ++i) {
    if (!state.files[i].stored || state.files[i].size <= 0 || state.files[i].size > app->config.upload_max_bytes) {
      clean_uploads(&state);
      return mp_send_json(connection, 413, upload_error("文件超出大小限制", NULL, NULL));
    }
  }

  char batch_id[23];
  if (!write_hex_random(batch_id, 11)) {
    clean_uploads(&state);
    return mp_send_json(connection, 500, upload_error("无法创建上传批次", NULL, NULL));
  }
  const char *user_agent = mg_get_header(connection, "User-Agent");
  if (user_agent == NULL) user_agent = "";
  if (mp_database_create_batch(&app->database, batch_id, ip, user_agent) != SQLITE_OK) {
    clean_uploads(&state);
    return mp_send_json(connection, 500, upload_error("无法创建上传批次", NULL, NULL));
  }

  json_object *images = json_object_new_array();
  if (images == NULL) {
    clean_uploads(&state);
    return mp_send_json(connection, 500, upload_error("无法创建上传批次", batch_id, NULL));
  }
  char origin[320]; request_origin(connection, origin, sizeof(origin));
  for (size_t i = 0; i < state.count; ++i) {
    MpUploadFile *file = &state.files[i];
    char mime[96]; int width = 0, height = 0;
    if (!detect_image(file->path, mime, sizeof(mime), &width, &height) || !mime_allowed(mime, app->config.allowed_mimes)) {
      clean_uploads(&state);
      return mp_send_json(connection, 415, upload_error("文件不是受支持的图片", batch_id, images));
    }
    char digest[65]; int64_t size = 0;
    if (!image_hash(file->path, digest, &size) || size <= 0 || size > app->config.upload_max_bytes || size != file->size) {
      clean_uploads(&state);
      return mp_send_json(connection, 500, upload_error("文件校验失败", batch_id, images));
    }
    MpImage image;
    memset(&image, 0, sizeof(image));
    if (!write_hex_random(image.id, 8)) {
      clean_uploads(&state);
      return mp_send_json(connection, 500, upload_error("无法创建图片标识", batch_id, images));
    }
    (void)snprintf(image.batch_id, sizeof(image.batch_id), "%s", batch_id);
    (void)snprintf(image.original_filename, sizeof(image.original_filename), "%s", file->filename);
    (void)snprintf(image.mime_type, sizeof(image.mime_type), "%s", mime);
    (void)snprintf(image.sha256, sizeof(image.sha256), "%s", digest);
    (void)snprintf(image.telegram_chat_id, sizeof(image.telegram_chat_id), "%s", app->config.telegram_chat_id);
    image.size_bytes = size; image.width = width; image.height = height;
    MpTelegramUploadFailure telegram_failure = MP_TELEGRAM_UPLOAD_FAILURE_GENERIC;
    if (!mp_telegram_upload(app, file, &image, &telegram_failure) || image.telegram_file_id[0] == '\0') {
      const char *message = "图片传输失败";
      if (telegram_failure == MP_TELEGRAM_UPLOAD_FAILURE_CHAT_NOT_FOUND) {
        message = "Telegram 目标聊天不可访问，请检查 chat ID 并确认机器人已加入目标聊天。";
      } else if (telegram_failure == MP_TELEGRAM_UPLOAD_FAILURE_PERMISSION) {
        message = "Telegram 机器人没有向目标聊天发送文件的权限。";
      }
      clean_uploads(&state);
      return mp_send_json(connection, 502, upload_error(message, batch_id, images));
    }
    if (image.telegram_unique_id[0] == '\0') (void)snprintf(image.telegram_unique_id, sizeof(image.telegram_unique_id), "%s", image.telegram_file_id);
    if (mp_database_create_image(&app->database, &image) != SQLITE_OK) {
      clean_uploads(&state);
      return mp_send_json(connection, 500, upload_error("无法保存图片信息", batch_id, images));
    }
    (void)mp_cache_seed(app, &image, file->path);
    json_object_array_add(images, mp_image_result(app, &image, origin));
  }
  json_object *body = json_object_new_object();
  if (body == NULL) {
    json_object_put(images); clean_uploads(&state);
    return mp_send_text(connection, 500, "internal server error\n");
  }
  json_object_object_add(body, "ok", json_object_new_boolean(1));
  json_object_object_add(body, "batch_id", json_object_new_string(batch_id));
  json_object_object_add(body, "count", json_object_new_int((int)state.count));
  json_object_object_add(body, "images", images);
  clean_uploads(&state);
  return mp_send_json(connection, 200, body);
}

int mp_handle_upload(struct mg_connection *connection, MpApp *app, const struct mg_request_info *request) {
  if (request == NULL || request->request_method == NULL || strcmp(request->request_method, "POST") != 0) {
    return mp_send_text(connection, 405, "method not allowed\n");
  }
  pthread_mutex_lock(&app->upload_mutex);
  if (app->uploads_active >= MP_MAX_CONCURRENT_UPLOADS) {
    pthread_mutex_unlock(&app->upload_mutex);
    json_object *body = json_object_new_object();
    if (body != NULL) {
      json_object_object_add(body, "ok", json_object_new_boolean(0));
      json_object_object_add(body, "error", json_object_new_string("当前上传繁忙，请稍后重试"));
    }
    return mp_send_json(connection, 503, body);
  }
  ++app->uploads_active;
  pthread_mutex_unlock(&app->upload_mutex);

  int result = handle_upload(connection, app, request);

  pthread_mutex_lock(&app->upload_mutex);
  --app->uploads_active;
  pthread_mutex_unlock(&app->upload_mutex);
  return result;
}
