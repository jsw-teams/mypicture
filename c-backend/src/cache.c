#define _POSIX_C_SOURCE 200809L
#include "mypicture.h"

#include <dirent.h>
#include <ctype.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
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

#define MP_CACHE_TOUCH_INTERVAL 60
#define MP_CACHE_INITIAL_BUCKETS 256

typedef struct CacheNode {
  char name[MP_CACHE_NAME_MAX];
  uint64_t hash;
  uint64_t generation;
  off_t size;
  time_t last_persisted;
  struct CacheNode *bucket_next;
  struct CacheNode *older;
  struct CacheNode *newer;
} CacheNode;

struct MpCacheIndex {
  CacheNode **buckets;
  size_t bucket_count;
  size_t count;
  int64_t bytes;
  uint64_t generation;
  uint64_t hits;
  uint64_t misses;
  CacheNode *oldest;
  CacheNode *newest;
};

typedef struct {
  char name[MP_CACHE_NAME_MAX];
  off_t size;
  struct timespec modified;
} CacheDiskEntry;

static int compare_lru(const void *left, const void *right) {
  const CacheDiskEntry *a = (const CacheDiskEntry *)left;
  const CacheDiskEntry *b = (const CacheDiskEntry *)right;
  if (a->modified.tv_sec != b->modified.tv_sec) return a->modified.tv_sec < b->modified.tv_sec ? -1 : 1;
  if (a->modified.tv_nsec != b->modified.tv_nsec) return a->modified.tv_nsec < b->modified.tv_nsec ? -1 : 1;
  return strcmp(a->name, b->name);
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

static int touch_file(const char *path) {
  struct timespec now[2];
#if defined(_WIN32)
  now[0].tv_sec = time(NULL);
  now[0].tv_nsec = 0;
#else
  if (clock_gettime(CLOCK_REALTIME, &now[0]) != 0) return -1;
#endif
  now[1] = now[0];
#ifdef _WIN32
  struct _utimbuf value;
  value.actime = now[0].tv_sec;
  value.modtime = now[0].tv_sec;
  return _utime(path, &value);
#else
  return utimensat(AT_FDCWD, path, now, 0);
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

static int cache_key(const MpImage *image, char *key, size_t size) {
  char extension[16];
  file_extension(image->original_filename, extension, sizeof(extension));
  int length = snprintf(key, size, "%s%s", image->id, extension);
  return length > 0 && (size_t)length < size;
}

static int cache_path(const MpApp *app, const char *key, char *path, size_t size) {
  int length = snprintf(path, size, "%s/%s", app->config.cache_dir, key);
  return length > 0 && (size_t)length < size;
}

static uint64_t hash_name(const char *name) {
  uint64_t hash = UINT64_C(14695981039346656037);
  for (const unsigned char *p = (const unsigned char *)name; *p != '\0'; ++p) {
    hash ^= *p;
    hash *= UINT64_C(1099511628211);
  }
  return hash;
}

static CacheNode *index_find(const MpCacheIndex *index, const char *name, uint64_t hash) {
  if (index == NULL || index->bucket_count == 0) return NULL;
  for (CacheNode *node = index->buckets[hash & (index->bucket_count - 1)]; node != NULL; node = node->bucket_next) {
    if (node->hash == hash && strcmp(node->name, name) == 0) return node;
  }
  return NULL;
}

static CacheNode *index_find_name(const MpCacheIndex *index, const char *name) {
  return index_find(index, name, hash_name(name));
}

static int index_rehash(MpCacheIndex *index, size_t bucket_count) {
  CacheNode **buckets = calloc(bucket_count, sizeof(*buckets));
  if (buckets == NULL) return -1;
  for (CacheNode *node = index->oldest; node != NULL; node = node->newer) {
    size_t bucket = (size_t)(node->hash & (bucket_count - 1));
    node->bucket_next = buckets[bucket];
    buckets[bucket] = node;
  }
  free(index->buckets);
  index->buckets = buckets;
  index->bucket_count = bucket_count;
  return 0;
}

static void lru_unlink(MpCacheIndex *index, CacheNode *node) {
  if (node->older != NULL) node->older->newer = node->newer;
  else index->oldest = node->newer;
  if (node->newer != NULL) node->newer->older = node->older;
  else index->newest = node->older;
  node->older = NULL;
  node->newer = NULL;
}

static void lru_append(MpCacheIndex *index, CacheNode *node) {
  node->older = index->newest;
  node->newer = NULL;
  if (index->newest != NULL) index->newest->newer = node;
  else index->oldest = node;
  index->newest = node;
}

static void lru_promote(MpCacheIndex *index, CacheNode *node) {
  if (index->newest == node) return;
  lru_unlink(index, node);
  lru_append(index, node);
}

static void index_remove(MpCacheIndex *index, CacheNode *node) {
  if (index == NULL || node == NULL) return;
  size_t bucket = (size_t)(node->hash & (index->bucket_count - 1));
  CacheNode **cursor = &index->buckets[bucket];
  while (*cursor != NULL && *cursor != node) cursor = &(*cursor)->bucket_next;
  if (*cursor == node) *cursor = node->bucket_next;
  lru_unlink(index, node);
  if (index->bytes >= node->size) index->bytes -= (int64_t)node->size;
  else index->bytes = 0;
  if (index->count > 0) --index->count;
  free(node);
}

static int index_insert(MpCacheIndex *index, const char *name, off_t size, time_t persisted_at) {
  size_t name_length = strlen(name);
  if (name_length == 0 || name_length >= MP_CACHE_NAME_MAX || size < 0 || index == NULL) return -1;
  if (index->bytes > INT64_MAX - (int64_t)size) return -1;
  uint64_t hash = hash_name(name);
  CacheNode *existing = index_find(index, name, hash);
  if (existing != NULL) {
    if (index->bytes - (int64_t)existing->size > INT64_MAX - (int64_t)size) return -1;
    index->bytes += (int64_t)size - (int64_t)existing->size;
    existing->size = size;
    existing->last_persisted = persisted_at;
    existing->generation = ++index->generation;
    lru_promote(index, existing);
    return 0;
  }
  if (index->count + 1 > index->bucket_count - index->bucket_count / 4) {
    if (index->bucket_count > SIZE_MAX / 2 || index_rehash(index, index->bucket_count * 2) != 0) return -1;
  }
  CacheNode *node = calloc(1, sizeof(*node));
  if (node == NULL) return -1;
  memcpy(node->name, name, name_length + 1);
  node->hash = hash;
  node->generation = ++index->generation;
  node->size = size;
  node->last_persisted = persisted_at;
  size_t bucket = (size_t)(hash & (index->bucket_count - 1));
  node->bucket_next = index->buckets[bucket];
  index->buckets[bucket] = node;
  lru_append(index, node);
  ++index->count;
  index->bytes += (int64_t)size;
  return 0;
}

static int trim_cache_locked(MpApp *app, const char *target, off_t incoming_size) {
  MpCacheIndex *index = app->cache_index;
  if (index == NULL || incoming_size < 0 || incoming_size > app->config.cache_max_bytes) return -1;
  CacheNode *replaced = target == NULL ? NULL : index_find_name(index, target);
  int64_t replaced_size = replaced == NULL ? 0 : (int64_t)replaced->size;
  int64_t projected = index->bytes - replaced_size + (int64_t)incoming_size;
  for (CacheNode *node = index->oldest; projected > app->config.cache_max_bytes && node != NULL;) {
    CacheNode *next = node->newer;
    if (node != replaced) {
      char path[MP_PATH_MAX];
      if (!cache_path(app, node->name, path, sizeof(path))) return -1;
      if (unlink(path) == 0 || errno == ENOENT) {
        projected -= (int64_t)node->size;
        index_remove(index, node);
      }
    }
    node = next;
  }
  return projected <= app->config.cache_max_bytes ? 0 : -1;
}

static int install_cache_file(MpApp *app, const char *temporary, const char *target, off_t size) {
  char name[MP_CACHE_NAME_MAX];
  const char *basename = strrchr(target, '/');
  basename = basename == NULL ? target : basename + 1;
  if (strlen(basename) >= sizeof(name)) return -1;
  (void)snprintf(name, sizeof(name), "%s", basename);

  pthread_mutex_lock(&app->cache_mutex);
  int result = trim_cache_locked(app, name, size);
  if (result == 0 && rename(temporary, target) != 0) result = -1;
  if (result == 0) {
    CacheNode *existing = index_find_name(app->cache_index, name);
    if (existing != NULL) index_remove(app->cache_index, existing);
    struct stat info;
    time_t modified = stat(target, &info) == 0 ? file_modified_time(&info).tv_sec : time(NULL);
    if (index_insert(app->cache_index, name, size, modified) != 0) {
      (void)unlink(target);
      result = -1;
    }
  }
  pthread_mutex_unlock(&app->cache_mutex);
  return result;
}

static int cache_disk_entry_append(CacheDiskEntry **entries, size_t *count, size_t *capacity, const char *name, off_t size, struct timespec modified) {
  if (*count == *capacity) {
    size_t next = *capacity == 0 ? 64 : *capacity * 2;
    if (next < *capacity || next > SIZE_MAX / sizeof(**entries)) return -1;
    CacheDiskEntry *resized = realloc(*entries, next * sizeof(**entries));
    if (resized == NULL) return -1;
    *entries = resized;
    *capacity = next;
  }
  (void)snprintf((*entries)[*count].name, sizeof((*entries)[*count].name), "%s", name);
  (*entries)[*count].size = size;
  (*entries)[*count].modified = modified;
  ++*count;
  return 0;
}

int mp_cache_init(MpApp *app) {
  MpCacheIndex *index = calloc(1, sizeof(*index));
  if (index == NULL) return -1;
  index->bucket_count = MP_CACHE_INITIAL_BUCKETS;
  index->buckets = calloc(index->bucket_count, sizeof(*index->buckets));
  if (index->buckets == NULL) { free(index); return -1; }
  app->cache_index = index;

  DIR *directory = opendir(app->config.cache_dir);
  if (directory == NULL) { mp_cache_close(app); return -1; }
  CacheDiskEntry *entries = NULL;
  size_t count = 0;
  size_t capacity = 0;
  int result = 0;
  struct dirent *entry;
  while ((entry = readdir(directory)) != NULL) {
    if (strcmp(entry->d_name, ".") == 0 || strcmp(entry->d_name, "..") == 0) continue;
    char path[MP_PATH_MAX];
    int length = snprintf(path, sizeof(path), "%s/%s", app->config.cache_dir, entry->d_name);
    if (length <= 0 || (size_t)length >= sizeof(path)) continue;
    struct stat info;
    if (stat(path, &info) != 0 || !S_ISREG(info.st_mode)) continue;
    if (entry->d_name[0] == '.' || strlen(entry->d_name) >= MP_CACHE_NAME_MAX) {
      if (unlink(path) != 0 && errno != ENOENT) { result = -1; break; }
      continue;
    }
    if (info.st_size < 0 || cache_disk_entry_append(&entries, &count, &capacity, entry->d_name, info.st_size, file_modified_time(&info)) != 0) {
      result = -1;
      break;
    }
  }
  closedir(directory);
  if (result == 0) {
    if (count > 1) qsort(entries, count, sizeof(*entries), compare_lru);
    for (size_t i = 0; i < count; ++i) {
      if (index_insert(index, entries[i].name, entries[i].size, entries[i].modified.tv_sec) != 0) { result = -1; break; }
    }
  }
  free(entries);
  if (result == 0) {
    pthread_mutex_lock(&app->cache_mutex);
    result = trim_cache_locked(app, NULL, 0);
    pthread_mutex_unlock(&app->cache_mutex);
  }
  if (result != 0) mp_cache_close(app);
  return result;
}

void mp_cache_close(MpApp *app) {
  if (app == NULL || app->cache_index == NULL) return;
  MpCacheIndex *index = app->cache_index;
  for (CacheNode *node = index->oldest; node != NULL;) {
    CacheNode *next = node->newer;
    free(node);
    node = next;
  }
  free(index->buckets);
  free(index);
  app->cache_index = NULL;
}

void mp_cache_stats(MpApp *app, MpCacheStats *stats) {
  if (stats == NULL) return;
  memset(stats, 0, sizeof(*stats));
  if (app == NULL) return;
  pthread_mutex_lock(&app->cache_mutex);
  if (app->cache_index != NULL) {
    stats->bytes = app->cache_index->bytes;
    stats->entries = (uint64_t)app->cache_index->count;
    stats->hits = app->cache_index->hits;
    stats->misses = app->cache_index->misses;
  }
  pthread_mutex_unlock(&app->cache_mutex);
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
  char key[MP_CACHE_NAME_MAX];
  char target[MP_PATH_MAX];
  if (!cache_key(image, key, sizeof(key)) || !cache_path(app, key, target, sizeof(target))) return -1;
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

static void cache_forget_generation(MpApp *app, const char *name, uint64_t generation, int remove_file) {
  pthread_mutex_lock(&app->cache_mutex);
  CacheNode *node = index_find_name(app->cache_index, name);
  if (node != NULL && node->generation == generation) {
    if (remove_file) {
      char path[MP_PATH_MAX];
      if (cache_path(app, node->name, path, sizeof(path))) (void)unlink(path);
    }
    index_remove(app->cache_index, node);
  }
  pthread_mutex_unlock(&app->cache_mutex);
}

static int cache_try_open(MpApp *app, const char *key, const char *path, MpCacheLease *lease) {
  uint64_t generation = 0;
  off_t expected_size = 0;
  int should_touch = 0;
  time_t now = time(NULL);
  pthread_mutex_lock(&app->cache_mutex);
  CacheNode *node = index_find_name(app->cache_index, key);
  if (node == NULL) {
    pthread_mutex_unlock(&app->cache_mutex);
    return 0;
  }
  generation = node->generation;
  expected_size = node->size;
  lru_promote(app->cache_index, node);
  if (now >= node->last_persisted && now - node->last_persisted >= MP_CACHE_TOUCH_INTERVAL) {
    node->last_persisted = now;
    should_touch = 1;
  }
  pthread_mutex_unlock(&app->cache_mutex);

  if (should_touch) (void)touch_file(path);
  FILE *stream = fopen(path, "rb");
  if (stream == NULL) {
    int open_error = errno;
    if (open_error == ENOENT || open_error == ENOTDIR) {
      cache_forget_generation(app, key, generation, 0);
      return 0;
    }
    return -1;
  }
  struct stat info;
  if (fstat(fileno(stream), &info) != 0) {
    fclose(stream);
    return -1;
  }
  if (!S_ISREG(info.st_mode) || info.st_size < 0 || info.st_size != expected_size) {
    fclose(stream);
    cache_forget_generation(app, key, generation, 1);
    return 0;
  }
  lease->stream = stream;
  lease->size_bytes = (int64_t)info.st_size;
  lease->modified_at = file_modified_time(&info).tv_sec;
  return 1;
}

static void cache_count(MpApp *app, int hit) {
  pthread_mutex_lock(&app->cache_mutex);
  if (app->cache_index != NULL) {
    if (hit) ++app->cache_index->hits;
    else ++app->cache_index->misses;
  }
  pthread_mutex_unlock(&app->cache_mutex);
}

int mp_cache_acquire(MpApp *app, const MpImage *image, MpCacheLease *lease) {
  if (lease == NULL) return -1;
  memset(lease, 0, sizeof(*lease));
  char key[MP_CACHE_NAME_MAX];
  char target[MP_PATH_MAX];
  if (!cache_key(image, key, sizeof(key)) || !cache_path(app, key, target, sizeof(target))) return -1;
  int miss_counted = 0;
  for (;;) {
    int cached = cache_try_open(app, key, target, lease);
    if (cached < 0) return -1;
    if (cached > 0) {
      if (!miss_counted) cache_count(app, 1);
      return 0;
    }

    pthread_mutex_lock(&app->cache_flight_mutex);
    cached = cache_try_open(app, key, target, lease);
    if (cached < 0) { pthread_mutex_unlock(&app->cache_flight_mutex); return -1; }
    if (cached > 0) {
      pthread_mutex_unlock(&app->cache_flight_mutex);
      if (!miss_counted) cache_count(app, 1);
      return 0;
    }
    if (!miss_counted) {
      cache_count(app, 0);
      miss_counted = 1;
    }

    MpCacheFlight *existing = find_flight(app, image->id);
    if (existing != NULL && existing->busy) {
      uint64_t generation = existing->generation;
      ++existing->waiters;
      while (existing->busy && existing->generation == generation) {
        pthread_cond_wait(&existing->ready, &app->cache_flight_mutex);
      }
      int flight_result = existing->generation == generation ? existing->result : -1;
      --existing->waiters;
      if (!existing->busy && existing->waiters == 0) {
        existing->id[0] = '\0';
        pthread_cond_signal(&app->cache_flight_available);
      }
      pthread_mutex_unlock(&app->cache_flight_mutex);
      if (flight_result != 0) return -1;
      continue;
    }
    if (existing != NULL && existing->result != 0) {
      pthread_mutex_unlock(&app->cache_flight_mutex);
      return -1;
    }
    if (existing != NULL && existing->waiters != 0) {
      pthread_cond_wait(&app->cache_flight_available, &app->cache_flight_mutex);
      pthread_mutex_unlock(&app->cache_flight_mutex);
      continue;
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
      pthread_cond_wait(&app->cache_flight_available, &app->cache_flight_mutex);
      pthread_mutex_unlock(&app->cache_flight_mutex);
      continue;
    }
    flight->busy = 1;
    flight->result = 0;
    ++flight->generation;
    (void)snprintf(flight->id, sizeof(flight->id), "%s", image->id);
    pthread_mutex_unlock(&app->cache_flight_mutex);

    char temporary[MP_PATH_MAX] = {0};
    int result = new_temp_path(app, "download", temporary, sizeof(temporary));
    if (result == 0 && !mp_telegram_fetch(app, image, temporary)) result = -1;
    struct stat info;
    if (result == 0 && (stat(temporary, &info) != 0 || info.st_size < 0 || info.st_size > app->config.cache_max_bytes)) result = -1;
    if (result == 0) result = install_cache_file(app, temporary, target, info.st_size);
    if (result != 0 && temporary[0] != '\0') unlink(temporary);

    pthread_mutex_lock(&app->cache_flight_mutex);
    flight->busy = 0;
    flight->result = result;
    if (flight->waiters == 0) flight->id[0] = '\0';
    pthread_cond_broadcast(&flight->ready);
    if (flight->waiters == 0) pthread_cond_signal(&app->cache_flight_available);
    pthread_mutex_unlock(&app->cache_flight_mutex);
    if (result != 0) return -1;
  }
}

void mp_cache_release(MpApp *app, MpCacheLease *lease) {
  (void)app;
  if (lease == NULL) return;
  if (lease->stream != NULL) fclose(lease->stream);
  memset(lease, 0, sizeof(*lease));
}
