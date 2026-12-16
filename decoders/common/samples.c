// SPDX-License-Identifier: GPL-3.0-or-later
#include "adapter.h"
#include <signal.h>
#ifdef _WIN32
#include <fcntl.h>
#include <io.h>
#endif
int cw_copies = 2;
int rate = 12000, width = 3000, floating, ft4;
const char *start_utc;
static void quit(int sig) {
  (void)sig;
  _Exit(0);
}
void options(int argc, char **argv, const char *name, const char *engine,
             const char *modes) {
#ifdef _WIN32
  _setmode(_fileno(stdin), _O_BINARY);
#endif
  signal(SIGTERM, quit);
  signal(SIGINT, quit);
  for (int i = 1; i < argc; i++) {
    char *arg = argv[i];
    if (!strcmp(arg, "--version")) {
      printf("%s 0.1.0 %s\n", name, engine);
      exit(0);
    }
    if (!strcmp(arg, "--capabilities") || !strcmp(arg, "--metadata")) {
      printf("{\"name\":\"%s\",\"version\":\"0.1.0\",\"engine\":\"%s\","
             "\"modes\":%s,\"format\":\"%s\",\"rate\":\"%s\"}\n",
             name, engine, modes,
             !strcmp(name, "skimmaster-cw") ? "s16,f32" : "s16",
             !strcmp(name, "skimmaster-cw") ? "configured" : "12000");
      exit(0);
    }
    if (++i >= argc)
      goto bad;
    char *value = argv[i];
    if (!strcmp(arg, "--sample-rate"))
      rate = atoi(value);
    else if (!strcmp(arg, "--cw-copies") && !strcmp(name, "skimmaster-cw") &&
             strlen(value)==1 && value[0]>='1' && value[0]<='3')
      cw_copies = value[0]-'0';
    else if (!strcmp(arg, "--bandwidth"))
      width = atoi(value);
    else if (!strcmp(arg, "--start-utc"))
      start_utc = value;
    else if (!strcmp(arg, "--mode") &&
             (!strcmp(value, "ft4") || !strcmp(value, "ft8")))
      ft4 = !strcmp(value, "ft4");
    else if (!strcmp(arg, "--format") &&
             (!strcmp(value, "s16") || !strcmp(value, "f32")))
      floating = !strcmp(value, "f32");
    else
      goto bad;
  }
  if (rate > 0 && rate <= 100000000 && width > 0 && width <= rate)
    return;
bad:
  fprintf(stderr, "invalid adapter arguments\n");
  exit(2);
}
