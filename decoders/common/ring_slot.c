// SPDX-License-Identifier: GPL-3.0-or-later
#include "adapter.h"
#include <pthread.h>

static pthread_mutex_t mu = PTHREAD_MUTEX_INITIALIZER;
static pthread_cond_t wake = PTHREAD_COND_INITIALIZER;
static int16_t *pending, *busy;
static void (*engine)(const int16_t *);
static void *consumer(void *unused) {
  (void)unused;
  for (;;) {
    pthread_mutex_lock(&mu);
    while (!pending)
      pthread_cond_wait(&wake, &mu);
    busy = pending;
    pending = NULL;
    pthread_mutex_unlock(&mu);
    engine(busy);
    status("slot complete");
    pthread_mutex_lock(&mu);
    busy = NULL;
    pthread_mutex_unlock(&mu);
  }
  return NULL;
}
// All supported durations divide one hour. Count samples exactly after
// alignment.
static size_t phase(size_t n, size_t received) {
  if (start_utc) {
    int m;
    double s;
    char z;
    if (sscanf(start_utc, "%*d-%*d-%*dT%*d:%d:%lf%c", &m, &s, &z) != 3 ||
        z != 'Z' || m < 0 || m > 59 || !isfinite(s) || s < 0 || s >= 60)
      exit(2);
    return (size_t)llround((60 * m + s) * rate) % n;
  }
  struct timespec t;
  timespec_get(&t, TIME_UTC);
  return ((uint64_t)t.tv_sec * rate + (uint64_t)t.tv_nsec * rate / 1000000000 +
          n - received) %
         n;
}
void slots(size_t n, void (*decode)(const int16_t *)) {
  if (rate != 12000 || floating) {
    fputs("expected s16 mono at 12000 Hz\n", stderr);
    exit(2);
  }
  int16_t *buffers[2] = {calloc(n, 2), calloc(n, 2)};
  if (!buffers[0] || !buffers[1])
    exit(2);
  engine = decode;
  pthread_t thread;
  if (!start_utc && pthread_create(&thread, NULL, consumer, NULL))
    exit(2);
  status(start_utc ? "offline UTC" : "live UTC estimated");
  int16_t chunk[600], *fill = buffers[0];
  size_t pos = 0, skip = 0, elapsed = 0, got;
  double sum = 0;
  int first = 1;
  while ((got = fread(chunk, 2, 600, stdin))) {
    // In live mode only, a large discrepancy invalidates this partial slot.
    if (!first && !start_utc) {
      size_t expected = skip ? n - skip : pos, actual = phase(n, got);
      size_t delta = (actual + n - expected) % n;
      if (delta > rate && n - delta > rate) {
        pos = 0;
        first = 1;
        status("slot dropped: timing gap");
      }
    }
    if (first) {
      skip = (n - phase(n, got)) % n;
      first = 0;
    }
    for (size_t i = 0; i < got; i++) {
      double x = chunk[i] / 32768.;
      sum += x * x;
      if (++elapsed == 12000) {
        noise(sum / elapsed);
        elapsed = 0;
        sum = 0;
      }
      if (skip) {
        skip--;
        continue;
      }
      fill[pos++] = chunk[i];
      if (pos < n)
        continue;
      pos = 0;
      if (start_utc) {
        decode(fill);
        status("slot complete");
        continue;
      }
      pthread_mutex_lock(&mu);
      if (busy || pending) {
        pthread_mutex_unlock(&mu);
        status("slot dropped: decoder busy");
      } else {
        pending = fill;
        fill = buffers[fill == buffers[0]];
        pthread_cond_signal(&wake);
        pthread_mutex_unlock(&mu);
      }
    }
  }
  if (!start_utc)
    _Exit(0);
  free(buffers[0]);
  free(buffers[1]);
}
