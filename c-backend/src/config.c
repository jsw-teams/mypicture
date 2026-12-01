#define _POSIX_C_SOURCE 200809L
#include "mypicture.h"

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static void read_string(json_object *root, const char *key, char *target, size_t size, const char *fallback) {
  json_object *value = NULL;
  const char *text = fallback;
  if (json_object_object_get_ex(root, key, &value) && json_object_is_type(value, json_type_string)) {
    text = json_object_get_string(value);
  }
  if (size > 0) (void)snprintf(target, size, "%s", text == NULL ? "" : text);
}

static int64_t read_integer(json_object *root, const char *key, int64_t fallback) {
  json_object *value = NULL;
  if (json_object_object_get_ex(root, key, &value) && json_object_is_type(value, json_type_int)) {
    return json_object_get_int64(value);
  }
  return fallback;
}

static void override_from_env(char *target, size_t size, const char *name) {
  const char *value = getenv(name);
  if (value != NULL && value[0] != '\0' && size > 0) (void)snprintf(target, size, "%s", value);
}

int mp_config_load(MpConfig *config, const char *path) {
  memset(config, 0, sizeof(*config));
  json_object *root = json_object_from_file(path);
  if (root == NULL || !json_object_is_type(root, json_type_object)) {
    if (root != NULL) json_object_put(root);
    return EINVAL;
  }

  read_string(root, "bind_addr", config->bind_addr, sizeof(config->bind_addr), "127.0.0.1:8080");
  read_string(root, "database_dsn", config->database_path, sizeof(config->database_path), "");
  read_string(root, "temp_dir", config->temp_dir, sizeof(config->temp_dir), "/var/lib/mypicture/tmp");
  read_string(root, "cache_dir", config->cache_dir, sizeof(config->cache_dir), "/var/lib/mypicture/cache");
  read_string(root, "tgbots_base_url", config->tgbots_base_url, sizeof(config->tgbots_base_url), "https://gateway.js.gripe/api/v1/tgbots");
  read_string(root, "telegram_api_base_url", config->telegram_api_base_url, sizeof(config->telegram_api_base_url), "https://api.telegram.org");
  read_string(root, "media_base_url", config->media_base_url, sizeof(config->media_base_url), "https://api.js.gripe/media");
  read_string(root, "telegram_bot_token", config->telegram_bot_token, sizeof(config->telegram_bot_token), "");
  read_string(root, "telegram_chat_id", config->telegram_chat_id, sizeof(config->telegram_chat_id), "");
  read_string(root, "allowed_mimes", config->allowed_mimes, sizeof(config->allowed_mimes), "image/png,image/jpeg,image/gif,image/webp");
  config->cache_max_bytes = read_integer(root, "cache_max_bytes", MP_MAX_CACHE_BYTES);
  config->upload_max_bytes = read_integer(root, "upload_max_bytes", MP_MAX_UPLOAD_BYTES);
  config->upload_rate_limit_per_min = (int)read_integer(root, "upload_rate_limit_per_min", 20);
  config->worker_threads = (int)read_integer(root, "worker_threads", 16);
  json_object_put(root);

  if (config->database_path[0] == '\0') return EINVAL;
  if (strncmp(config->database_path, "file:", 5) == 0) {
    memmove(config->database_path, config->database_path + 5, strlen(config->database_path + 5) + 1);
  }
  char *query = strchr(config->database_path, '?');
  if (query != NULL) *query = '\0';
  if (config->cache_max_bytes <= 0 || config->cache_max_bytes > MP_MAX_CACHE_BYTES) config->cache_max_bytes = MP_MAX_CACHE_BYTES;
  if (config->upload_max_bytes <= 0 || config->upload_max_bytes > MP_MAX_UPLOAD_BYTES) config->upload_max_bytes = MP_MAX_UPLOAD_BYTES;
  if (config->upload_rate_limit_per_min <= 0) config->upload_rate_limit_per_min = 20;
  if (config->worker_threads < 4) config->worker_threads = 4;
  if (config->worker_threads > 64) config->worker_threads = 64;

  override_from_env(config->tgbots_base_url, sizeof(config->tgbots_base_url), "MYPIC_TGBOTS_BASE_URL");
  override_from_env(config->telegram_api_base_url, sizeof(config->telegram_api_base_url), "MYPIC_TELEGRAM_API_BASE_URL");
  override_from_env(config->media_base_url, sizeof(config->media_base_url), "MYPIC_MEDIA_BASE_URL");
  override_from_env(config->telegram_bot_token, sizeof(config->telegram_bot_token), "MYPIC_TELEGRAM_BOT_TOKEN");
  override_from_env(config->telegram_chat_id, sizeof(config->telegram_chat_id), "MYPIC_TELEGRAM_CHAT_ID");
  size_t base_length = strlen(config->tgbots_base_url);
  while (base_length > 0 && config->tgbots_base_url[base_length - 1] == '/') config->tgbots_base_url[--base_length] = '\0';
  base_length = strlen(config->telegram_api_base_url);
  while (base_length > 0 && config->telegram_api_base_url[base_length - 1] == '/') config->telegram_api_base_url[--base_length] = '\0';
  base_length = strlen(config->media_base_url);
  while (base_length > 0 && config->media_base_url[base_length - 1] == '/') config->media_base_url[--base_length] = '\0';
  return 0;
}
