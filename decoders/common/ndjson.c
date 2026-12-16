// SPDX-License-Identifier: GPL-3.0-or-later
#include "adapter.h"
#include <ctype.h>
#include <pthread.h>
static pthread_mutex_t lock = PTHREAD_MUTEX_INITIALIZER;
static void emit(const char *record) {
  pthread_mutex_lock(&lock);
  puts(record);
  fflush(stdout);
  pthread_mutex_unlock(&lock);
}
void status(const char *message) {
  char text[512], record[600];
  size_t j = 0;
  for (const unsigned char *p = (const unsigned char *)message;
       *p && j < sizeof(text) - 2; p++) {
    if (*p == '"' || *p == '\\')
      text[j++] = '\\';
    text[j++] = *p < 32 || *p >= 127 ? ' ' : *p;
  }
  text[j] = 0;
  snprintf(record, sizeof(record), "{\"type\":\"status\",\"message\":\"%s\"}",
           text);
  emit(record);
}
void noise(double power) {
  if (!isfinite(power))
    return;
  char b[128];
  snprintf(b, sizeof(b), "{\"type\":\"noise\",\"db\":%.2f}",
           10 * log10(fmax(power, 1e-15)));
  emit(b);
}
void spot(const char *call, double hz, double snr, double wpm) {
  size_t n = strlen(call);
  int digit = 0, alpha = 0;
  if (n < 3 || n > 16 || !isfinite(hz) || fabs(hz) > 1e8)
    return;
  for (size_t i = 0; i < n; i++) {
    unsigned char c = call[i];
    if (isdigit(c))
      digit = 1;
    else if (isupper(c))
      alpha++;
    else if (c != '/')
      return;
  }
  if (!digit || alpha < 2)
    return;
  char b[256], s[48] = "", w[48] = "";
  if (isfinite(snr) && fabs(snr) < 200)
    snprintf(s, sizeof s, ",\"snr_db\":%.1f", snr);
  if (wpm > 0 && wpm < 200)
    snprintf(w, sizeof w, ",\"wpm\":%.1f", wpm);
  snprintf(b, sizeof b,
           "{\"type\":\"spot\",\"callsign\":\"%s\",\"offset_hz\":%ld%s%s}",
           call, lround(hz), s, w);
  emit(b);
}
// A decode with no reliable transmitter belongs in Messages only.
void decoded(const char *call, double hz, double snr, double dt, double drift, const char *message) {
  if (!message || !*message || !isfinite(hz) || fabs(hz) > 1e8)
    return;
  char text[257], record[512], level[48] = "", identity[64] = "";
  size_t n = 0;
  for (const unsigned char *p = (const unsigned char *)message; *p; p++) {
    if (*p < 32 || *p > 126 || n >= sizeof(text) - 2)
      return;
    if (*p == '"' || *p == '\\')
      text[n++] = '\\';
    text[n++] = *p;
  }
  text[n] = 0;
  if (call && strlen(call) >= 3 && strlen(call) <= 16 &&
      strspn(call, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/") == strlen(call) &&
      strpbrk(call, "0123456789") &&
      strpbrk(call, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"))
    snprintf(identity, sizeof identity, ",\"callsign\":\"%s\"", call);
  if (isfinite(snr) && fabs(snr) < 200)
    snprintf(level, sizeof level, ",\"snr_db\":%.1f", snr);
  extern int64_t slot_ms;
  char timing[128] = "";
  if (isfinite(dt))
    snprintf(timing, sizeof timing, ",\"dt_s\":%.3f", dt);
  if (isfinite(drift))
    snprintf(timing + strlen(timing), sizeof timing - strlen(timing),
             ",\"drift_hz\":%.1f", drift);
  if (slot_ms)
    snprintf(timing + strlen(timing), sizeof timing - strlen(timing),
             ",\"slot_ms\":%lld", (long long)slot_ms);
  snprintf(record, sizeof record,
           "{\"type\":\"%s\"%s,\"offset_hz\":%ld%s%s,\"message\":\"%s\"}",
           *identity ? "spot" : "decode", identity, lround(hz), level, timing, text);
  emit(record);
}
