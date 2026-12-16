// SPDX-License-Identifier: GPL-3.0-or-later
#include "adapter.h"
#include <common/monitor.h>
#include <ft8/message.h>
static monitor_t mon;
#include <ft8/encode.h>
static size_t length;

// Reconstruct the decoded tone track. Compare mean on-track power to
// nearby noise (median exponential power / ln 2), normalized to 2500 Hz.
static double estimate(const ftx_candidate_t *c, const ftx_message_t *msg) {
  uint8_t tones[105];
  if (ft4) ft4_encode(msg->payload, tones);
  else ft8_encode(msg->payload, tones);
  const ftx_waterfall_t *w = &mon.wf;
  int hist[256] = {0}, samples = 0, count = 0;
  double power = 0;
  for (int i = ft4; i < (ft4 ? 104 : 79); ++i) {
    int t = c->time_offset + i;
    int bin = c->freq_offset + tones[i];
    if (t < 0 || t >= w->num_blocks || bin < 0 || bin >= w->num_bins) continue;
    const uint8_t *p = w->mag + ((t*w->time_osr + c->time_sub)*w->freq_osr +
                                 c->freq_sub)*w->num_bins;
    power += pow(10., p[bin]/20.);
    count++;
    for (int k = -16; k <= 23; k++) {
      int j = c->freq_offset + k;
      if ((k < -2 || k > 9) && j >= 0 && j < w->num_bins) {
        hist[p[j]]++;
        samples++;
      }
    }
  }
  if (!count || !samples) return NAN;
  int mid = 0, rank = samples/2;
  while (rank >= hist[mid]) rank -= hist[mid++];
  double floor_power = pow(10., mid/20.) / log(2.);
  double ratio = power/count/floor_power - 1.;
  // Hann equivalent noise bandwidth = 1.5 FFT bins.
  return ratio > 0 ? 10*log10(ratio*1.5*rate/mon.nfft/2500.) : NAN;
}
static void decode(const int16_t *pcm) {
  monitor_reset(&mon);
  memset(mon.last_frame, 0, mon.nfft * sizeof(*mon.last_frame));
  float block[2048];
  for (size_t j = 0; j + mon.block_size <= length; j += mon.block_size) {
    for (int k = 0; k < mon.block_size; k++)
      block[k] = pcm[j + k] / 32768.f;
    monitor_process(&mon, block);
  }
  ftx_candidate_t cand[140];
  ftx_message_t seen[140];
  double frequencies[140];
  int used = 0;
  int n = ftx_find_candidates(&mon.wf, 140, cand, 10);
  for (int i = 0; i < n; i++) {
    ftx_message_t msg;
    ftx_decode_status_t st;
    if (!ftx_decode_candidate(&mon.wf, &cand[i], 25, &msg, &st))
      continue;
    char text[128], call[17] = "";
    ftx_message_offsets_t fields;
    if (ftx_message_decode(&msg, NULL, text, &fields) != FTX_MESSAGE_RC_OK)
      continue;
    if (fields.types[1] == FTX_FIELD_CALL && fields.offsets[1] >= 0) {
      const char *de = text + fields.offsets[1];
      size_t n = strcspn(de, " ");
      if (n < sizeof call)
        memcpy(call, de, n);
    }
    double hz = (mon.min_bin + cand[i].freq_offset +
                 (double)cand[i].freq_sub / mon.wf.freq_osr) /
                mon.symbol_period;
    // Multiple candidates around one tone can decode the same payload.
    int duplicate = 0;
    for (int k = 0; k < used; k++)
      if (fabs(frequencies[k] - hz) < 1.0 / mon.symbol_period &&
          !memcmp(seen[k].payload, msg.payload, sizeof msg.payload))
        duplicate = 1;
    if (duplicate)
      continue;
    seen[used] = msg;
    frequencies[used++] = hz;
    // The two-symbol FFT ends after the current half-symbol hop.
    double start = (cand[i].time_offset + (cand[i].time_sub + 1.) /
                    mon.wf.time_osr - 1.5) * mon.symbol_period;
    decoded(call, hz, estimate(&cand[i], &msg), start - .5, NAN, text);
  }
}
int main(int argc, char **argv) {
  options(argc, argv, "skimmaster-ft8", "ft8_lib-9fec6ca", "[\"FT8\",\"FT4\"]");
  if (rate != 12000 || width > 5500)
    return 2;
  monitor_config_t cfg = {
      200, 300 + width, rate, 2, 2, ft4 ? FTX_PROTOCOL_FT4 : FTX_PROTOCOL_FT8};
  monitor_init(&mon, &cfg);
  length = ft4 ? 90000 : 180000;
  slots(length, decode);
  monitor_free(&mon);
  return 0;
}
