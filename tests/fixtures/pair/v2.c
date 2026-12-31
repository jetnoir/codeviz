#include "common.h"
__attribute__((noinline)) unsigned checksum(const unsigned char *p, size_t n) {
  unsigned s = 0; for (size_t i = 0; i < n; i++) s = s * 31 + p[i]; return s; }
__attribute__((noinline)) int parse_name(struct rec *r, const char *in, size_t len) {
  if (len >= sizeof r->name) return -1;
  memcpy(r->name, in, len);
  r->name[len] = 0;
  r->sum = checksum((const unsigned char *)in, len);
  return 0; }
__attribute__((noinline)) void show(const struct rec *r) { printf("%s %08x\n", r->name, r->sum); }
__attribute__((noinline)) void audit_log(const char *what, int rc) { fprintf(stderr, "audit: %s rc=%d\n", what, rc); }
int main(int argc, char **argv) {
  struct rec r; memset(&r, 0, sizeof r);
  if (argc < 2) return 1;
  int rc = parse_name(&r, argv[1], strlen(argv[1]));
  audit_log("parse", rc);
  if (rc) return 2;
  show(&r); return 0; }
