#include "wsprsim_utils.h"
#include <ft8/encode.h>
#include <ft8/message.h>
#include <stdio.h>
int printdata = 0;
int main() {
  unsigned char b[200];
  ftx_message_t msg;
  char *texts[] = {"CQ K1ABC FN42", "CQ W9XYZ EN50"};
  for (int j = 0; j < 2; j++) {
    if (ftx_message_encode(&msg, NULL, texts[j]))
      return 1;
    for (int i = 0; i < 2; i++) {
      if (i)
        ft4_encode(msg.payload, b);
      else
        ft8_encode(msg.payload, b);
      for (int k = 0; k < (i ? 105 : 79); k++)
        printf("%d", b[k]);
      puts("");
    }
  }
  char message[] = "K1ABC FN42 37";
  static char h[32768 * 13], l[32768 * 5];
  if (get_wspr_channel_symbols(message, h, l, b)) {
    for (int i = 0; i < 162; i++)
      printf("%d", b[i]);
    puts("");
  }
}
