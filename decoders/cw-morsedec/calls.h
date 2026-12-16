// SPDX-License-Identifier: GPL-3.0-or-later
#pragma once
#include <ctype.h>
#include <string.h>

// A CQ can target a country, region, contest, district or band.
// Match the shape of these words instead of maintaining a contest list.
// The caller limits the number of intervening words.
static int qualifier(const char *s) {
  size_t len = strlen(s);
  if (!len || len > 16)
    return 0;
  size_t digits = strspn(s, "0123456789");
  if (digits) {
    const char *unit = s + digits;
    return digits <= 4 && (!*unit || !strcmp(unit, "M") ||
                           !strcmp(unit, "MHZ") || !strcmp(unit, "MTR") ||
                           !strcmp(unit, "MTRS") || !strcmp(unit, "CM") ||
                           !strcmp(unit, "METERS") || !strcmp(unit, "METRES"));
  }
  size_t letters = strspn(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ");
  if (letters == len)
    return 1;
  if (letters && letters <= 2 && len == letters + 1 &&
      isdigit((unsigned char)s[letters]))
    return 1;
  return letters && (s[letters] == '/' || s[letters] == '-') && letters <= 4 &&
         strspn(s + letters + 1, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") ==
             len - letters - 1;
}

// Prefix (including 3D, 9A, 4U etc.), district digits, letter suffix.
// Allow a portable prefix and suffix but reject two full calls joined by '/'.
static int base_call(const char *s) {
  size_t n = strlen(s), end = n;
  while (end && isalpha((unsigned char)s[end - 1]))
    end--;
  if (!end || n == end || n - end > 4)
    return 0;
  size_t pre = end;
  while (pre && isdigit((unsigned char)s[pre - 1]))
    pre--;
  if (!pre || pre > 3 || pre == end || end - pre > 4)
    return 0;
  int letters = 0;
  for (size_t i = 0; i < pre; i++) {
    if (isalpha((unsigned char)s[i]))
      letters++;
    else if (!isdigit((unsigned char)s[i]))
      return 0;
  }
  // Reject signal reports, impossible prefix forms and grid locators.
  if (!letters || s[0] == 'Q' || !strcmp(s, "R5NN") ||
      (pre == 3 && letters == 3))
    return 0;
  if (pre == 2 && end == 4 && n == 6 && s[0] <= 'R' && s[1] <= 'R' &&
      isalpha((unsigned char)s[0]) && isalpha((unsigned char)s[1]) &&
      s[4] <= 'X' && s[5] <= 'X')
    return 0;
  return 1;
}

static int valid_call(const char *word) {
  char copy[17];
  if (strlen(word) > 16 || qualifier(word))
    return 0;
  strcpy(copy, word);
  int bases = 0, parts = 0;
  for (char *s = copy; s;) {
    char *next = strchr(s, '/');
    if (next)
      *next++ = 0;
    if (!*s || ++parts > 3 ||
        strspn(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != strlen(s))
      return 0;
    if (base_call(s))
      bases++;
    else if (strlen(s) > 4)
      return 0;
    s = next;
  }
  return bases == 1;
}

// Re-scan a bounded suffix of the rolling transcript. Count distinct words,
// never repeated polls. Only a decoder word boundary completes a call.
static int cq_call(const char *text, char out[17]) {
  size_t len = strlen(text);
  if (len > 256) {
    text += len - 256;
    text += strcspn(text, " \t\r\n");
  }
  int seek = 0, repeat = 0, hits = 0;
  *out = 0;
  while (*text) {
    text += strspn(text, " \r\n\t");
    size_t n = strcspn(text, " \r\n\t");
    if (!text[n])
      break;
    char buf[32];
    if (n >= sizeof buf) {
      text += n;
      seek = repeat = 0;
      continue;
    }
    for (size_t i = 0; i < n; i++)
      buf[i] = (char)toupper((unsigned char)text[i]);
    buf[n] = 0;
    text += n;
    char *s = buf;
    while (!strncmp(s, "CQ", 2) && (qualifier(s + 2) || !valid_call(s))) {
      seek = 9;
      repeat = 0;
      s += 2;
    }
    if (!*s)
      continue;
    if (!seek && !strncmp(s, "DE", 2) && valid_call(s + 2) && !valid_call(s)) {
      seek = 9;
      repeat = 0;
      s += 2;
    }
    if (!strcmp(s, "DE") || !strcmp(s, "QRZ") || !strcmp(s, "TEST")) {
      seek = 9;
      repeat = 0;
      continue;
    }
    if (!seek && !repeat)
      continue;
    if (!strcmp(s, "K") || !strcmp(s, "KN") || !strcmp(s, "73") ||
        !strcmp(s, "599") || !strcmp(s, "5NN") || !strcmp(s, "TU") ||
        !strcmp(s, "TNX") || !strcmp(s, "RST") || !strcmp(s, "QTH") ||
        !strcmp(s, "QSL") || !strcmp(s, "QSO") || !strcmp(s, "SK")) {
      seek = repeat = 0;
      continue;
    }
    if (seek && qualifier(s)) {
      seek--;
      continue;
    }
    // Senders sometimes omit a word gap after DE or DX.
    if (seek && (!strncmp(s, "DE", 2) || !strncmp(s, "DX", 2)) &&
        valid_call(s + 2) && !valid_call(s))
      s += 2;
    if ((seek || !strcmp(out, s)) && valid_call(s)) {
      hits = !strcmp(out, s) ? hits + 1 : 1;
      strcpy(out, s);
      repeat = 1;
    } else
      repeat = 0;
    seek = 0;
  }
  return hits;
}
