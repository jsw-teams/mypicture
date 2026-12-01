#define _POSIX_C_SOURCE 200809L
#include "mypicture.h"

#include <curl/curl.h>
#include <strings.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define MP_GATEWAY_RESPONSE_LIMIT (4U * 1024U * 1024U)

typedef struct {
  char *data;
  size_t length;
  size_t capacity;
  int overflow;
} ResponseBuffer;

typedef struct {
  FILE *file;
  int64_t limit;
  int64_t written;
} DownloadSink;

static size_t collect_response(char *data, size_t size, size_t count, void *context) {
  ResponseBuffer *buffer = (ResponseBuffer *)context;
  if (size != 0 && count > SIZE_MAX / size) return 0;
  size_t amount = size * count;
  if (buffer->length > MP_GATEWAY_RESPONSE_LIMIT || amount > MP_GATEWAY_RESPONSE_LIMIT - buffer->length) {
    buffer->overflow = 1;
    return 0;
  }
  if (amount > SIZE_MAX - buffer->length - 1) return 0;
  size_t needed = buffer->length + amount + 1;
  if (needed > buffer->capacity) {
    size_t capacity = buffer->capacity == 0 ? 1024 : buffer->capacity;
    while (capacity < needed) {
      if (capacity > SIZE_MAX / 2) { capacity = needed; break; }
      capacity *= 2;
    }
    char *resized = realloc(buffer->data, capacity);
    if (resized == NULL) return 0;
    buffer->data = resized;
    buffer->capacity = capacity;
  }
  memcpy(buffer->data + buffer->length, data, amount);
  buffer->length += amount;
  buffer->data[buffer->length] = '\0';
  return amount;
}

static size_t write_limited_file(char *data, size_t size, size_t count, void *context) {
  DownloadSink *sink = (DownloadSink *)context;
  if (size != 0 && count > SIZE_MAX / size) return 0;
  size_t amount = size * count;
  if (sink->written < 0 || sink->written > sink->limit || (uint64_t)amount > (uint64_t)(sink->limit - sink->written)) return 0;
  size_t written = fwrite(data, 1, amount, sink->file);
  sink->written += (int64_t)written;
  return written;
}

static int download_limit(const MpApp *app, const MpImage *image, int64_t *limit) {
  if (image->size_bytes <= 0 || image->size_bytes > MP_MAX_TELEGRAM_FILE_BYTES ||
      image->size_bytes > app->config.cache_max_bytes) return 0;
  *limit = image->size_bytes;
  return 1;
}

static int content_type_is_json(const char *content_type) {
  if (content_type == NULL) return 0;
  char copy[256];
  (void)snprintf(copy, sizeof(copy), "%s", content_type);
  for (char *p = copy; *p != '\0'; ++p) {
    if (*p >= 'A' && *p <= 'Z') *p = (char)(*p - 'A' + 'a');
  }
  return strstr(copy, "application/json") != NULL || strstr(copy, "+json") != NULL;
}

int mp_curl_init(void) {
  return curl_global_init(CURL_GLOBAL_DEFAULT) == CURLE_OK ? 0 : 1;
}

void mp_curl_shutdown(void) {
  curl_global_cleanup();
}

static int set_common_options(CURL *curl, const char *url) {
  if (curl_easy_setopt(curl, CURLOPT_URL, url) != CURLE_OK ||
      curl_easy_setopt(curl, CURLOPT_CONNECTTIMEOUT, 10L) != CURLE_OK ||
      curl_easy_setopt(curl, CURLOPT_TIMEOUT, 90L) != CURLE_OK ||
      curl_easy_setopt(curl, CURLOPT_NOSIGNAL, 1L) != CURLE_OK ||
      curl_easy_setopt(curl, CURLOPT_FOLLOWLOCATION, 0L) != CURLE_OK ||
      curl_easy_setopt(curl, CURLOPT_USERAGENT, "mypicture-native") != CURLE_OK) return 0;
  return 1;
}

static int read_required_string(json_object *root, const char *key, char *target, size_t size) {
  json_object *value = NULL;
  if (!json_object_object_get_ex(root, key, &value) || !json_object_is_type(value, json_type_string)) return 0;
  const char *text = json_object_get_string(value);
  if (text == NULL || text[0] == '\0' || strlen(text) >= size) return 0;
  (void)snprintf(target, size, "%s", text);
  return 1;
}

static int make_bot_method_url(CURL *curl, const MpApp *app, const char *base_url, const char *method, char *url, size_t size) {
  char *token = curl_easy_escape(curl, app->config.telegram_bot_token, 0);
  if (token == NULL) return 0;
  int length = snprintf(url, size, "%s/bot%s/%s", base_url, token, method);
  curl_free(token);
  return length > 0 && (size_t)length < size;
}

static int parse_custom_upload(const char *text, MpImage *result, int *valid_json) {
  *valid_json = 0;
  json_object *body = json_tokener_parse(text);
  if (body == NULL || !json_object_is_type(body, json_type_object)) {
    if (body != NULL) json_object_put(body);
    return 0;
  }
  *valid_json = 1;
  json_object *ok = NULL;
  int valid = json_object_object_get_ex(body, "ok", &ok) && json_object_is_type(ok, json_type_boolean) &&
              json_object_get_boolean(ok) &&
              read_required_string(body, "file_id", result->telegram_file_id, sizeof(result->telegram_file_id));
  json_object *message = NULL;
  if (valid && json_object_object_get_ex(body, "message_id", &message) && json_object_is_type(message, json_type_int)) {
    result->telegram_message_id = json_object_get_int64(message);
  }
  json_object *unique = NULL;
  if (valid && json_object_object_get_ex(body, "file_unique_id", &unique) && json_object_is_type(unique, json_type_string)) {
    const char *text_value = json_object_get_string(unique);
    if (text_value != NULL) (void)snprintf(result->telegram_unique_id, sizeof(result->telegram_unique_id), "%s", text_value);
  }
  json_object_put(body);
  return valid;
}

static int parse_telegram_upload(const char *text, MpImage *result) {
  json_object *body = json_tokener_parse(text);
  if (body == NULL) return 0;
  json_object *ok = NULL, *message = NULL, *document = NULL;
  int valid = json_object_object_get_ex(body, "ok", &ok) && json_object_is_type(ok, json_type_boolean) && json_object_get_boolean(ok) &&
              json_object_object_get_ex(body, "result", &message) &&
              json_object_object_get_ex(message, "document", &document) &&
              read_required_string(document, "file_id", result->telegram_file_id, sizeof(result->telegram_file_id));
  if (valid) {
    json_object *id = NULL;
    if (json_object_object_get_ex(message, "message_id", &id)) result->telegram_message_id = json_object_get_int64(id);
    json_object *unique = NULL;
    if (json_object_object_get_ex(document, "file_unique_id", &unique) && json_object_is_type(unique, json_type_string)) {
      const char *value = json_object_get_string(unique);
      if (value != NULL) (void)snprintf(result->telegram_unique_id, sizeof(result->telegram_unique_id), "%s", value);
    }
  }
  json_object_put(body);
  return valid;
}

static int contains_case_insensitive(const char *text, const char *needle) {
  if (text == NULL || needle == NULL || needle[0] == '\0') return 0;
  size_t needle_length = strlen(needle);
  for (const char *cursor = text; *cursor != '\0'; ++cursor) {
    if (strncasecmp(cursor, needle, needle_length) == 0) return 1;
  }
  return 0;
}

static MpTelegramUploadFailure classify_telegram_upload_failure(const char *text) {
  json_object *body = json_tokener_parse(text);
  if (body == NULL || !json_object_is_type(body, json_type_object)) {
    if (body != NULL) json_object_put(body);
    return MP_TELEGRAM_UPLOAD_FAILURE_GENERIC;
  }
  json_object *description = NULL;
  const char *message = json_object_object_get_ex(body, "description", &description) &&
                        json_object_is_type(description, json_type_string)
    ? json_object_get_string(description)
    : NULL;
  MpTelegramUploadFailure failure = MP_TELEGRAM_UPLOAD_FAILURE_GENERIC;
  if (contains_case_insensitive(message, "chat not found")) {
    failure = MP_TELEGRAM_UPLOAD_FAILURE_CHAT_NOT_FOUND;
  } else if (contains_case_insensitive(message, "not enough rights") ||
             contains_case_insensitive(message, "not a member") ||
             contains_case_insensitive(message, "was kicked") ||
             contains_case_insensitive(message, "have no rights") ||
             contains_case_insensitive(message, "can't send messages")) {
    failure = MP_TELEGRAM_UPLOAD_FAILURE_PERMISSION;
  }
  json_object_put(body);
  return failure;
}

static int telegram_compatible_upload(MpApp *app, const MpUploadFile *file, MpImage *result, MpTelegramUploadFailure *failure) {
  CURL *curl = curl_easy_init();
  if (curl == NULL) return 0;
  char url[2048];
  ResponseBuffer response = {0};
  curl_mime *form = curl_mime_init(curl);
  int ready = form != NULL && make_bot_method_url(curl, app, app->config.telegram_api_base_url, "sendDocument", url, sizeof(url));
  curl_mimepart *chat = ready ? curl_mime_addpart(form) : NULL;
  curl_mimepart *document = ready ? curl_mime_addpart(form) : NULL;
  curl_mimepart *detection = ready ? curl_mime_addpart(form) : NULL;
  ready = ready && chat != NULL && document != NULL && detection != NULL &&
          curl_mime_name(chat, "chat_id") == CURLE_OK &&
          curl_mime_data(chat, app->config.telegram_chat_id, CURL_ZERO_TERMINATED) == CURLE_OK &&
          curl_mime_name(document, "document") == CURLE_OK &&
          curl_mime_filename(document, file->filename) == CURLE_OK &&
          curl_mime_filedata(document, file->path) == CURLE_OK &&
          curl_mime_name(detection, "disable_content_type_detection") == CURLE_OK &&
          curl_mime_data(detection, "false", CURL_ZERO_TERMINATED) == CURLE_OK &&
          set_common_options(curl, url);
  if (ready) {
    (void)curl_easy_setopt(curl, CURLOPT_MIMEPOST, form);
    (void)curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, collect_response);
    (void)curl_easy_setopt(curl, CURLOPT_WRITEDATA, &response);
  }
  CURLcode transfer = ready ? curl_easy_perform(curl) : CURLE_FAILED_INIT;
  long status = 0;
  (void)curl_easy_getinfo(curl, CURLINFO_RESPONSE_CODE, &status);
  int valid = transfer == CURLE_OK && status >= 200 && status < 300 && !response.overflow &&
              response.data != NULL && parse_telegram_upload(response.data, result);
  if (!valid && transfer == CURLE_OK && !response.overflow && response.data != NULL && failure != NULL) {
    *failure = classify_telegram_upload_failure(response.data);
  }
  free(response.data);
  if (form != NULL) curl_mime_free(form);
  curl_easy_cleanup(curl);
  return valid;
}

int mp_telegram_upload(MpApp *app, const MpUploadFile *file, MpImage *result, MpTelegramUploadFailure *failure) {
  if (failure != NULL) *failure = MP_TELEGRAM_UPLOAD_FAILURE_GENERIC;
  CURL *curl = curl_easy_init();
  if (curl == NULL) return 0;
  char url[1200];
  int url_size = snprintf(url, sizeof(url), "%s/upload", app->config.tgbots_base_url);
  ResponseBuffer response = {0};
  curl_mime *form = curl_mime_init(curl);
  int ready = url_size > 0 && (size_t)url_size < sizeof(url) && form != NULL;
  curl_mimepart *token = ready ? curl_mime_addpart(form) : NULL;
  curl_mimepart *chat = ready ? curl_mime_addpart(form) : NULL;
  curl_mimepart *upload = ready ? curl_mime_addpart(form) : NULL;
  ready = ready && token != NULL && chat != NULL && upload != NULL &&
          curl_mime_name(token, "bot_token") == CURLE_OK &&
          curl_mime_data(token, app->config.telegram_bot_token, CURL_ZERO_TERMINATED) == CURLE_OK &&
          curl_mime_name(chat, "chat_id") == CURLE_OK &&
          curl_mime_data(chat, app->config.telegram_chat_id, CURL_ZERO_TERMINATED) == CURLE_OK &&
          curl_mime_name(upload, "file") == CURLE_OK &&
          curl_mime_filename(upload, file->filename) == CURLE_OK &&
          curl_mime_filedata(upload, file->path) == CURLE_OK && set_common_options(curl, url);
  if (ready) {
    (void)curl_easy_setopt(curl, CURLOPT_MIMEPOST, form);
    (void)curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, collect_response);
    (void)curl_easy_setopt(curl, CURLOPT_WRITEDATA, &response);
  }
  CURLcode transfer = ready ? curl_easy_perform(curl) : CURLE_FAILED_INIT;
  long status = 0;
  (void)curl_easy_getinfo(curl, CURLINFO_RESPONSE_CODE, &status);
  int gateway_rejected_by_cloudflare = status == 403 && response.data != NULL && strstr(response.data, "error code: 1014") != NULL;
  int fallback = status == 404 || status == 405 || status == 501 || gateway_rejected_by_cloudflare;
  int valid_json = 0;
  int valid = transfer == CURLE_OK && status >= 200 && status < 300 && !response.overflow &&
              response.data != NULL && parse_custom_upload(response.data, result, &valid_json);
  if (transfer == CURLE_OK && status >= 200 && status < 300 && !valid_json) fallback = 1;
  free(response.data);
  if (form != NULL) curl_mime_free(form);
  curl_easy_cleanup(curl);
  if (valid) return 1;
  return fallback ? telegram_compatible_upload(app, file, result, failure) : 0;
}

static int parse_telegram_file_path(const char *text, char *output, size_t output_size) {
  json_object *body = json_tokener_parse(text);
  if (body == NULL) return 0;
  json_object *ok = NULL, *result = NULL;
  int valid = json_object_object_get_ex(body, "ok", &ok) && json_object_is_type(ok, json_type_boolean) && json_object_get_boolean(ok) &&
              json_object_object_get_ex(body, "result", &result) &&
              read_required_string(result, "file_path", output, output_size);
  json_object_put(body);
  if (!valid) return 0;
  for (char *p = output; *p != '\0'; ++p) if (*p == '\\') *p = '/';
  while (strncmp(output, "./", 2) == 0) memmove(output, output + 2, strlen(output + 2) + 1);
  while (output[0] == '/') memmove(output, output + 1, strlen(output + 1) + 1);
  if (output[0] == '\0' || strstr(output, "../") != NULL || strcmp(output, "..") == 0) return 0;
  return 1;
}

static int make_telegram_file_url(CURL *curl, const MpApp *app, const char *file_path, char *url, size_t url_size) {
  char *token = curl_easy_escape(curl, app->config.telegram_bot_token, 0);
  if (token == NULL) return 0;
  size_t used = (size_t)snprintf(url, url_size, "%s/file/bot%s/", app->config.telegram_api_base_url, token);
  curl_free(token);
  if (used >= url_size) return 0;
  const char *segment = file_path;
  while (*segment != '\0') {
    const char *slash = strchr(segment, '/');
    size_t segment_size = slash == NULL ? strlen(segment) : (size_t)(slash - segment);
    char raw[512];
    if (segment_size == 0 || segment_size >= sizeof(raw)) return 0;
    memcpy(raw, segment, segment_size); raw[segment_size] = '\0';
    char *escaped = curl_easy_escape(curl, raw, (int)segment_size);
    if (escaped == NULL) return 0;
    size_t needed = strlen(escaped) + (slash == NULL ? 0U : 1U);
    if (needed >= url_size - used) { curl_free(escaped); return 0; }
    memcpy(url + used, escaped, strlen(escaped)); used += strlen(escaped);
    curl_free(escaped);
    if (slash != NULL) { url[used++] = '/'; url[used] = '\0'; segment = slash + 1; }
    else break;
  }
  return 1;
}

static int telegram_compatible_fetch(MpApp *app, const MpImage *image, const char *output_path) {
  int64_t max_bytes = 0;
  if (!download_limit(app, image, &max_bytes)) return 0;
  CURL *curl = curl_easy_init();
  if (curl == NULL) return 0;
  char *file_id = curl_easy_escape(curl, image->telegram_file_id, 0);
  char get_file_url[2048];
  ResponseBuffer response = {0};
  int ready = file_id != NULL && make_bot_method_url(curl, app, app->config.telegram_api_base_url, "getFile", get_file_url, sizeof(get_file_url));
  char post_fields[1200];
  int post_size = ready ? snprintf(post_fields, sizeof(post_fields), "file_id=%s", file_id) : -1;
  if (file_id != NULL) curl_free(file_id);
  ready = ready && post_size > 0 && (size_t)post_size < sizeof(post_fields) && set_common_options(curl, get_file_url);
  if (ready) {
    (void)curl_easy_setopt(curl, CURLOPT_POST, 1L);
    (void)curl_easy_setopt(curl, CURLOPT_POSTFIELDS, post_fields);
    (void)curl_easy_setopt(curl, CURLOPT_POSTFIELDSIZE, (long)post_size);
    (void)curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, collect_response);
    (void)curl_easy_setopt(curl, CURLOPT_WRITEDATA, &response);
    struct curl_slist *headers = curl_slist_append(NULL, "Content-Type: application/x-www-form-urlencoded");
    if (headers != NULL) (void)curl_easy_setopt(curl, CURLOPT_HTTPHEADER, headers);
    CURLcode transfer = curl_easy_perform(curl);
    (void)curl_easy_setopt(curl, CURLOPT_HTTPHEADER, NULL);
    curl_slist_free_all(headers);
    long status = 0;
    (void)curl_easy_getinfo(curl, CURLINFO_RESPONSE_CODE, &status);
    char file_path[1024];
    int got_path = transfer == CURLE_OK && status >= 200 && status < 300 && !response.overflow && response.data != NULL &&
                   parse_telegram_file_path(response.data, file_path, sizeof(file_path));
    free(response.data);
    response.data = NULL; response.length = 0; response.capacity = 0; response.overflow = 0;
    if (!got_path) { curl_easy_cleanup(curl); return 0; }
    curl_easy_cleanup(curl);
    CURL *download_curl = curl_easy_init();
    if (download_curl == NULL) return 0;
    char file_url[4096];
    FILE *file = NULL;
    if (!make_telegram_file_url(download_curl, app, file_path, file_url, sizeof(file_url)) || (file = fopen(output_path, "wb")) == NULL ||
        !set_common_options(download_curl, file_url)) {
      if (file != NULL) fclose(file);
      curl_easy_cleanup(download_curl);
      return 0;
    }
    (void)curl_easy_setopt(download_curl, CURLOPT_HTTPGET, 1L);
    DownloadSink sink = {file, max_bytes, 0};
    (void)curl_easy_setopt(download_curl, CURLOPT_WRITEFUNCTION, write_limited_file);
    (void)curl_easy_setopt(download_curl, CURLOPT_WRITEDATA, &sink);
    CURLcode download = curl_easy_perform(download_curl);
    long download_status = 0;
    char *content_type = NULL;
    (void)curl_easy_getinfo(download_curl, CURLINFO_RESPONSE_CODE, &download_status);
    (void)curl_easy_getinfo(download_curl, CURLINFO_CONTENT_TYPE, &content_type);
    int ok = download == CURLE_OK && download_status >= 200 && download_status < 300 &&
             !content_type_is_json(content_type) && sink.written == image->size_bytes && fflush(file) == 0;
    if (fclose(file) != 0) ok = 0;
    if (!ok) (void)remove(output_path);
    curl_easy_cleanup(download_curl);
    return ok;
  }
  curl_easy_cleanup(curl);
  free(response.data);
  return 0;
}

int mp_telegram_fetch(MpApp *app, const MpImage *image, const char *output_path) {
  int64_t max_bytes = 0;
  if (!download_limit(app, image, &max_bytes)) return 0;
  CURL *curl = curl_easy_init();
  if (curl == NULL) return 0;
  char *token = curl_easy_escape(curl, app->config.telegram_bot_token, 0);
  char *chat = curl_easy_escape(curl, image->telegram_chat_id, 0);
  char *file_id = curl_easy_escape(curl, image->telegram_file_id, 0);
  if (token == NULL || chat == NULL || file_id == NULL) {
    if (token != NULL) curl_free(token);
    if (chat != NULL) curl_free(chat);
    if (file_id != NULL) curl_free(file_id);
    curl_easy_cleanup(curl);
    return 0;
  }
  char url[4096];
  int url_size = snprintf(url, sizeof(url), "%s/fetch?bot_token=%s&chat_id=%s&file_id=%s",
                          app->config.tgbots_base_url, token, chat, file_id);
  curl_free(token); curl_free(chat); curl_free(file_id);
  FILE *file = NULL;
  DownloadSink sink = {NULL, max_bytes, 0};
  int ready = url_size > 0 && (size_t)url_size < sizeof(url) && (file = fopen(output_path, "wb")) != NULL && set_common_options(curl, url);
  if (ready) {
    sink.file = file;
    (void)curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, write_limited_file);
    (void)curl_easy_setopt(curl, CURLOPT_WRITEDATA, &sink);
  }
  CURLcode transfer = ready ? curl_easy_perform(curl) : CURLE_FAILED_INIT;
  long status = 0;
  char *content_type = NULL;
  (void)curl_easy_getinfo(curl, CURLINFO_RESPONSE_CODE, &status);
  (void)curl_easy_getinfo(curl, CURLINFO_CONTENT_TYPE, &content_type);
  int ok = transfer == CURLE_OK && status >= 200 && status < 300 &&
           !content_type_is_json(content_type) && sink.written == image->size_bytes && fflush(file) == 0;
  if (file != NULL && fclose(file) != 0) ok = 0;
  curl_easy_cleanup(curl);
  if (ok) return 1;
  (void)remove(output_path);
  return telegram_compatible_fetch(app, image, output_path);
}
