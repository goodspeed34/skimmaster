// SPDX-License-Identifier: GPL-3.0-or-later
#include "calls.h"
#include <stdio.h>
int main(void) {
  const struct {
    const char *text, *want;
    int hits;
  } cases[] = {{"CQ VK/ZL ONLY K1ABC K1ABC ", "K1ABC", 2},
               {"CQ DX JA1 JA1 W1AW W1AW ", "W1AW", 2},
               {"CQ 20 METRES TEST K1ABC K1ABC ", "K1ABC", 2},
               {"CQ CQ7XYZ CQ7XYZ ", "CQ7XYZ", 2},
               {"CQ CQ K1ABC K1ABC K ", "K1ABC", 2},
               {"CQ DX DX DE W9XYZ W9XYZ ", "W9XYZ", 2},
               {"cq 20 20 de ja1abc ja1abc ", "JA1ABC", 2},
               {"CQ 20M EU EU DE DL1ABC DL1ABC K ", "DL1ABC", 2},
               {"CQ DX CQ DX K1ABC K CQ DX K1ABC ", "K1ABC", 2},
               {"CQ WW DX TEST N0CALL N0CALL N0CALL ", "N0CALL", 3},
               {"CQ POTA DE K1ABC/P K1ABC/P ", "K1ABC/P", 2},
               {"CQ DX EA8/K1ABC/P EA8/K1ABC/P ", "EA8/K1ABC/P", 2},
               {"CQCQDX DE 3D2AG 3D2AG ", "3D2AG", 2},
               {"CQ20M DEK1ABC K1ABC ", "K1ABC", 2},
               {"CQ DX 4U1UN 4U1UN ", "4U1UN", 2},
               {"CQ TEST W1AW W1AW ", "W1AW", 2},
               {"CQ SOTA CQ SOTA DE G4ABC/M G4ABC/M ", "G4ABC/M", 2},
               {"CQ 40M DX JA JA K1ABC K1ABC ", "K1ABC", 2},
               {"CQ DE W1AW W1A", "W1AW", 1},
               {"CQ K1ABC K1ABD ", "K1ABC", 1},
               {"W9XYZ DE K1ABC K1ABC ", "K1ABC", 2},
               {"CQ 20M 599 5NN R5NN ", "", 0},
               {"CQ DX K1AB", "", 0},
               {"CQ DX K1 K1 ", "", 0},
               {"CQ 20M K W1AW W1AW ", "", 0},
               {"CQ DX W1AW/K1ABC ", "", 0},
               {"CQ FN42AA FN42AA ", "", 0},
               {"CQ QRM Q5NN ", "", 0},
               {"K1ABC K1ABC 599 ", "", 0},
               {"CQ DX K1ABC? K1ABC? ", "", 0}};
  for (size_t i = 0; i < sizeof(cases) / sizeof(cases[0]); i++) {
    char call[17];
    int hits = cq_call(cases[i].text, call);
    if (hits != cases[i].hits || strcmp(call, cases[i].want)) {
      fprintf(stderr, "%s -> %s (%d)\n", cases[i].text, call, hits);
      return 1;
    }
  }
  return 0;
}
