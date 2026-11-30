#define _POSIX_C_SOURCE 200809L
#include "mypicture.h"

#include <dirent.h>
#include <ctype.h>
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/types.h>
#include <time.h>
#include <unistd.h>
#ifdef _WIN32
#include <sys/utime.h>
#endif

typedef struct {
  char name[256];
  off_t size;
  struct timespec modified;
} CacheEntry;

static int compare_lru(const void *left, const void *right) {
  const CacheEntry *a = (const CacheEntry *)left;
  const CacheEntry *b = (const CacheEntry *)right;
  if (a->modified.tv_sec != b->modified.tv_sec) return a->modified.tv_sec < b->modified.tv_sec ? -1 : 1;
  return a->modified.tv_nsec < b->modified.tv_nsec ? -1 : a->modified.tv_nsec > b->modified.tv_nsec ? 1 : 0;
}

static struct timespec file_modified_time(const struct stat *info) {
  struct timespec value;
#if defined(__APPLE__)
  value = info->st_mtimespec;
#elif defined(_WIN32)
  value.tv_sec = info->st_mtime;
  value.tv_nsec = 0;
#else
  value = info->st_mtim;
#endif
  return value;
}

static void touch_file(const char *path) {
  struct timespec now[2];
  if (timespec_get(&now[0], TIME_UTC) == 0) now[0].tv_sec = time(NULL), now[0].tv_nsec = 0;
  now[1] = now[0];
#ifdef _WIN32
  struct _utimbuf value;
  value.actime = now[0].tv_sec;
  value.modtime = now[0].tv_sec;
  (void)_utime(path, &value);
#else
  (void)utimensat(AT_FDCWD, path, now, 0);
#endif
}

static void file_extension(const char *filename, char *extension, size_t size) {
  const char *dot = strrchr(filename, '.');
  if (dot == NULL || dot[1] == '\0' || strlen(dot) > 12) { (void)snprintf(extension, size, ".bin"); return; }
  size_t out = 0;
  extension[out++] = '.';
  for (const unsigned char *p = (const unsigned char *)dot + 1; *p != '\0' && out + 1 < size; ++p) {
    if ((*p >= 'a' && *p <= 'z') || (*p >= 'A' && *p <= 'Z') || (*p >= '0' && *p <= '9')) extension[out++] = (char)tolower(*p);
  }
  if (out == 1) { (void)snprintf(extension, size, ".bin"); return; }
  extension[out] = '\0';
}

static int cache_path(const MpApp *app, const MpImage *image, char *path, size_t size) {
  char extension[16];
  file_extension(image->original_filename, extension, sizeof(extension));
  int length = snprintf(path, size, "%s/%s%s", app->config.cache_dir, image->id, extension);
  return length > 0 && (size_t)length < size;
}

static int cache_contains_locked(const char *path) {
  struct stat info;
  return stat(path, &info) == 0 && S_ISREG(info.st_mode);
}

static int trim_cache_locked(MpApp *app, const char *target, off_t incoming_size) {
  if (incoming_size < 0 || incoming_size > app->config.cache_max_bytes) return -1;
  DIR *directory = opendir(app->config.cache_dir);
  if (directory == NULL) return -1;
  CacheEntry *entries = NULL;
  size_t count = 0;
  size_t capacity = 0;
  int64_t total = 0;
  off_t replaced = 0;
  struct dirent *entry;
  while ((entry = readdir(directory)) != NULL) {
    if (entry->d_name[0] == '.') continue;
    char path[MP_PATH_MAX];
    int length = snprintf(path, sizeof(path), "%s/%s", app->config.cache_dir, entry->d_name);
    if (length <= 0 || (size_t)length >= sizeof(path)) continue;
    struct stat info;
    if (stat(path, &info) != 0 || !S_ISREG(info.st_mode) || info.st_size < 0) continue;
    if (strcmp(path, target) == 0) { replaced = info.st_size; continue; }
    size_t name_size = strlen(entry->d_name);
    if (name_size >= sizeof(((CacheEntry *)0)->name)) continue;
    if (count == capacity) {
      size_t next = capacity == 0 ? 64 : capacity * 2;
      CacheEntry *resized = realloc(entries, next * sizeof(*entries));
      if (resized == NULL) { free(entries); closedir(directory); return -1; }
      entries = resized; capacity = next;
    }
    memcpy(entries[count].name, entry->d_name, name_size + 1);
    entries[count].size = info.st_size;
    entries[count].modified = file_modified_time(&info);
    total += info.st_size;
    ++count;
  }
  closedir(directory);
  int64_t projected = total - replaced + incoming_size;
  if (projected > app->config.cache_max_bytes) {
    qsort(entries, count, sizeof(*entries), compare_lru);
    for (size_t i = 0; i < count && projected > app->config.cache_max_bytes; ++i) {
      char path[MP_PATH_MAX];
      int length = snprintf(path, sizeof(path), "%s/%s", app->config.cache_dir, entries[i].name);
      if (length > 0 && (size_t)length < sizeof(path) && (unlink(path) == 0 || errno == ENOENT)) {
        projected -= entries[i].size;
      }
    }
  }
  free(entries);
  return projected <= app->config.cache_max_bytes ? 0 : -1;
}

static int install_cache_file(MpApp *app, const char *temporary, const char *target, off_t size) {
  pthread_mutex_lock(&app->cache_mutex);
  int result = trim_cache_locked(app, target, size);
  if (result == 0 && rename(temporary, target) != 0) result = -1;
  if (result == 0) touch_file(target);
  pthread_mutex_unlock(&app->cache_mutex);
  return result;
}

static int new_temp_path(const MpApp *app, const char *prefix, char *path, size_t size) {
  int length = snprintf(path, size, "%s/.%s-XXXXXX", app->config.cache_dir, prefix);
  if (length <= 0 || (size_t)length >= size) return -1;
  int fd = mkstemp(path);
  if (fd < 0) return -1;
#ifdef _WIN32
  (void)chmod(path, S_IRUSR | S_IWUSR);
#else
  (void)fchmod(fd, S_IRUSR | S_IWUSR);
#endif
  close(fd);
  return 0;
}

int mp_cache_seed(MpApp *app, const MpImage *image, const char *source_path) {
  char target[MP_PATH_MAX];
  if (!cache_path(app, image, target, sizeof(target))) return -1;
  FILE *source = fopen(source_path, "rb");
  if (source == NULL) return -1;
  char temporary[MP_PATH_MAX];
  if (new_temp_path(app, "seed", temporary, sizeof(temporary)) != 0) { fclose(source); return -1; }
  FILE *destination = fopen(temporary, "wb");
  if (destination == NULL) { fclose(source); unlink(temporary); return -1; }
  unsigned char buffer[65536];
  int64_t total = 0;
  int result = 0;
  for (;;) {
    size_t count = fread(buffer, 1, sizeof(buffer), source);
    if (count > 0) {
      total += (int64_t)count;
      if (total > app->config.cache_max_bytes || fwrite(buffer, 1, count, destination) != count) { result = -1; break; }
    }
    if (count < sizeof(buffer)) {
      if (ferror(source)) result = -1;
      break;
    }
  }
  if (fclose(source) != 0) result = -1;
  if (fclose(destination) != 0) result = -1;
  if (result == 0) result = install_cache_file(app, temporary, target, (off_t)total);
  if (result != 0) unlink(temporary);
  return result;
}

static MpCacheFlight *find_flight(MpApp *app, const char *id) {
  for (size_t i = 0; i < MP_CACHE_FLIGHTS; ++i) {
    if (app->cache_flights[i].id[0] != '\0' && strcmp(app->cache_flights[i].id, id) == 0) return &app->cache_flights[i];
  }
  return NULL;
}

int mp_cache_ensure(MpApp *app, const MpImage *image, char *output, size_t output_size) {
  char target[MP_PATH_MAX];
  if (!cache_path(app, image, target, sizeof(target)) || output_size <= strlen(target)) return -1;
  for (;;) {
    pthread_mutex_lock(&app->cache_mutex);
    if (cache_contains_locked(target)) {
      touch_file(target);
      pthread_mutex_unlock(&app->cache_mutex);
      (void)snprintf(output, output_size, "%s", target);
      return 0;
    }
    MpCacheFlight *existing = find_flight(app, image->id);
    if (existing != NULL) {
      if (existing->busy) {
        uint64_t generation = existing->generation;
        ++existing->waiters;
        while (existing->busy && existing->generation == generation) {
          pthread_cond_wait(&existing->ready, &app->cache_mutex);
        }
        int flight_result = existing->generation == generation ? existing->result : -1;
        --existing->waiters;
        if (!existing->busy && existing->waiters == 0) {
          existing->id[0] = '\0';
          pthread_cond_signal(&app->cache_flight_available);
        }
        pthread_mutex_unlock(&app->cache_mutex);
        if (flight_result != 0) return -1;
        continue;
      }
      if (existing->result != 0) {
        pthread_mutex_unlock(&app->cache_mutex);
        return -1;
      }
      if (existing->waiters != 0) {
        pthread_cond_wait(&app->cache_flight_available, &app->cache_mutex);
        pthread_mutex_unlock(&app->cache_mutex);
        continue;
      }
    }
    MpCacheFlight *flight = existing;
    if (flight == NULL) {
      for (size_t i = 0; i < MP_CACHE_FLIGHTS; ++i) {
        if (!app->cache_flights[i].busy && app->cache_flights[i].waiters == 0 && app->cache_flights[i].id[0] == '\0') {
          flight = &app->cache_flights[i];
          break;
        }
      }
    }
    if (flight == NULL) {
      pthread_cond_wait(&app->cache_flight_available, &app->cache_mutex);
      pthread_mutex_unlock(&app->cache_mutex);
      continue;
    }
    flight->busy = 1;
    flight->result = 0;
    ++flight->generation;
    (void)snprintf(flight->id, sizeof(flight->id), "%s", image->id);
    pthread_mutex_unlock(&app->cache_mutex);

    char temporary[MP_PATH_MAX] = {0};
    int result = new_temp_path(app, "download", temporary, sizeof(temporary));
    if (result == 0 && !mp_telegram_fetch(app, image, temporary)) result = -1;
    struct stat info;
    if (result == 0 && (stat(temporary, &info) != 0 || info.st_size < 0 || info.st_size > app->config.cache_max_bytes)) result = -1;
    if (result == 0) result = install_cache_file(app, temporary, target, info.st_size);
    if (result != 0 && temporary[0] != '\0') unlink(temporary);

    pthread_mutex_lock(&app->cache_mutex);
    flight->busy = 0;
    flight->result = result;
    if (flight->waiters == 0) flight->id[0] = '\0';
    pthread_cond_broadcast(&flight->ready);
    if (flight->waiters == 0) pthread_cond_signal(&app->cache_flight_available);
    pthread_mutex_unlock(&app->cache_mutex);
    if (result != 0) return -1;
    (void)snprintf(output, output_size, "%s", target);
    return 0;
  }
}
