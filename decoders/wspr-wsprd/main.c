// SPDX-License-Identifier: GPL-3.0-or-later
#include "adapter.h"
extern void wspr_decode(const int16_t *);
int main(int argc, char **argv) {
  options(argc, argv, "skimmaster-wspr", "wsprd-967c85a", "[\"WSPR\"]");
  slots(1440000, wspr_decode);
  return 0;
}
