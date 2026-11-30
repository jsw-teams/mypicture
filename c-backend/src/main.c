#define _POSIX_C_SOURCE 200809L
#include "mypicture.h"

#include <errno.h>
#include <ctype.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/types.h>

static int make_directory_tree(const char *path) {
  char copy[MP_PATH_MAX];
  if (path == NULL || strlen(path) >= sizeof(copy)) return -1;
  (void)snprintf(copy, sizeof(copy), "%s", path);
  char *start = copy + 1;
#ifdef _WIN32
  for (char *p = copy; *p != '\0'; ++p) if (*p == '\\') *p = '/';
  if (isalpha((unsigned char)copy[0]) && copy[1] == ':' && copy[2] == '/') start = copy + 3;
#endif
  for (char *p = start; *p != '\0'; ++p) {
    if (*p == '/') {
      *p = '\0';
      if (
#ifdef _WIN32
          mkdir(copy)
#else
          mkdir(copy, 0750)
#endif
          != 0 && errno != EEXIST) return -1;
      *p = '/';
    }
  }
  if (
#ifdef _WIN32
      mkdir(copy)
#else
      mkdir(copy, 0750)
#endif
      != 0 && errno != EEXIST) return -1;
  return 0;
}

static int make_parent_directory(const char *path) {
  char copy[MP_PATH_MAX];
  if (path == NULL || strlen(path) >= sizeof(copy)) return -1;
  (void)snprintf(copy, sizeof(copy), "%s", path);
  char *slash = strrchr(copy, '/');
#ifdef _WIN32
  char *backslash = strrchr(copy, '\\');
  if (slash == NULL || (backslash != NULL && backslash > slash)) slash = backslash;
#endif
  if (slash == NULL) return 0;
  if (slash == copy) return 0;
  *slash = '\0';
  return make_directory_tree(copy);
}

static const char *config_argument(int argc, char **argv) {
  for (int i = 1; i < argc; ++i) {
    if ((strcmp(argv[i], "--config") == 0 || strcmp(argv[i], "-config") == 0) && i + 1 < argc) return argv[i + 1];
  }
  return "configs/config.json";
}

int main(int argc, char **argv) {
#ifndef _WIN32
  (void)signal(SIGPIPE, SIG_IGN);
#endif
  MpApp *app = calloc(1, sizeof(*app));
  if (app == NULL) {
    fputs("service memory could not be allocated\n", stderr);
    return 2;
  }
  const char *path = config_argument(argc, argv);
  if (mp_config_load(&app->config, path) != 0) {
    fputs("configuration could not be loaded\n", stderr);
    free(app);
    return 2;
  }
  if (make_parent_directory(app->config.database_path) != 0 ||
      make_directory_tree(app->config.temp_dir) != 0 ||
      make_directory_tree(app->config.cache_dir) != 0) {
    fputs("storage directories could not be created\n", stderr);
    free(app);
    return 2;
  }
  if (pthread_mutex_init(&app->cache_mutex, NULL) != 0 ||
      pthread_mutex_init(&app->cache_flight_mutex, NULL) != 0 ||
      pthread_cond_init(&app->cache_flight_available, NULL) != 0 ||
      pthread_mutex_init(&app->rate_mutex, NULL) != 0 ||
      pthread_mutex_init(&app->upload_mutex, NULL) != 0) {
    fputs("service synchronization could not be initialized\n", stderr);
    free(app);
    return 2;
  }
  for (size_t i = 0; i < MP_CACHE_FLIGHTS; ++i) {
    if (pthread_cond_init(&app->cache_flights[i].ready, NULL) != 0) {
      fputs("cache coordination could not be initialized\n", stderr);
      free(app);
      return 2;
    }
  }
  if (mp_cache_init(app) != 0) {
    fputs("image cache index could not be initialized\n", stderr);
    free(app);
    return 2;
  }
  if (mp_database_open(&app->database, app->config.database_path) != SQLITE_OK) {
    fputs("SQLite could not be opened or migrated\n", stderr);
    mp_cache_close(app);
    free(app);
    return 2;
  }
  if (mp_curl_init() != 0) {
    fputs("HTTP client could not be initialized\n", stderr);
    mp_database_close(&app->database);
    mp_cache_close(app);
    free(app);
    return 2;
  }

  int result = mp_server_run(app);

  mp_curl_shutdown();
  mp_database_close(&app->database);
  mp_cache_close(app);
  for (size_t i = 0; i < MP_CACHE_FLIGHTS; ++i) pthread_cond_destroy(&app->cache_flights[i].ready);
  pthread_cond_destroy(&app->cache_flight_available);
  pthread_mutex_destroy(&app->upload_mutex);
  pthread_mutex_destroy(&app->rate_mutex);
  pthread_mutex_destroy(&app->cache_flight_mutex);
  pthread_mutex_destroy(&app->cache_mutex);
  free(app);
  return result;
}
