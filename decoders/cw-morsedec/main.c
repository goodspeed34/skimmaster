// SPDX-License-Identifier: GPL-3.0-or-later
#include "adapter.h"
#include <ctype.h>
#include <morsedec.h>
typedef struct {
  uint64_t id, since;
  char call[17];
  int sent;
} Track;
static Track tracks[32];
static void poll_tracks(morsedec_decoder_t *d, uint64_t now) {
  for (size_t j = 0; j < md_get_channel_count(d); j++) {
    struct morsedec_channel c;
    if (!md_get_channel(d, j, &c))
      continue;
    char buf[4096];
    size_t size;
    if (!md_get_text(d, c.id, buf, sizeof buf, &size))
      continue;
    char last[17] = "";
    int prefix = 0;
    for (char *tok = strtok(buf, " \r\n"); tok; tok = strtok(NULL, " \r\n")) {
      if (!strcmp(tok, "CQ") || !strcmp(tok, "DE")) {
        prefix = 1;
        continue;
      }
      if (prefix && !strcmp(tok, "DX"))
        continue;
      // Do not report an incomplete prefix such as OK1.
      const char *digit = strpbrk(tok, "0123456789");
      if (prefix && strlen(tok) <= 16 && digit &&
          strpbrk(digit, "ABCDEFGHIJKLMNOPQRSTUVWXYZ"))
        strcpy(last, tok);
      prefix = 0;
    }
    Track *t = &tracks[c.id % 32];
    if (t->id != c.id || strcmp(last, t->call)) {
      *t = (Track){.id = c.id, .since = now};
      strcpy(t->call, last);
    }
    if (*last && !t->sent && now - t->since >= (uint64_t)rate * 5 / 2) {
      spot(last, c.frequency, c.snr, c.wpm);
      t->sent = 1;
    }
  }
}
int main(int argc, char **argv) {
  options(argc, argv, "skimmaster-cw", "libmorsedec-e2152c8", "[\"CW\"]");
  struct morsedec_config cfg;
  md_config_init(&cfg);
  cfg.sample_rate = rate;
  cfg.min_frequency = -width * .5f;
  cfg.max_frequency = width * .5f;
  morsedec_decoder_t *d = md_new_iq_with_threads(&cfg, 1);
  if (!d) {
    fputs("invalid CW geometry\n", stderr);
    return 2;
  }
  status("CW ready");
  uint64_t now = 0, next = 0;
  size_t n;
  float x[4096];
  int16_t b[4096];
  double sum = 0;
  int count = 0;
  while ((n = fread(floating ? (void *)x : (void *)b, floating ? 8 : 4, 2048,
                    stdin))) {
    for (size_t i = 0; i < 2 * n; i++) {
      if (!floating)
        x[i] = b[i] / 32768.f;
      sum += x[i] * x[i];
    }
    if (!md_process_iq(d, x, n))
      return 3;
    now += n;
    count += n;
    if (now >= next) {
      poll_tracks(d, now);
      next = now + rate / 5;
    }
    if (count >= rate) {
      noise(sum / count);
      count = 0;
      sum = 0;
    }
  }
  md_delete(d);
  return 0;
}
