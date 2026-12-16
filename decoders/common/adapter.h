// SPDX-License-Identifier: GPL-3.0-or-later
#pragma once
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
extern int cw_copies;
extern int rate, width, floating, ft4;
extern const char *start_utc;
void options(int argc, char **argv, const char *name, const char *engine,
             const char *modes);
void status(const char *message);
void noise(double power);
void spot(const char *call, double hz, double snr, double wpm);
void slots(size_t count, void (*decode)(const int16_t *));
void decoded(const char *call, double hz, double snr, double dt, double drift, const char *message);
