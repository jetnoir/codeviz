#!/bin/bash
# Build a pair of stripped programs with a KNOWN set of differences, for testing diff mode.
#   parse_name : patched  (v2 adds a length check before the copy)
#   checksum   : identical
#   show       : identical
#   legacy_dump: removed in v2
#   audit_log  : added in v2
#   main       : changed (calls audit_log instead of legacy_dump)
# Also writes truth_v1.txt / truth_v2.txt (address -> real name) from the unstripped builds.
set -e
D="$(cd "$(dirname "$0")" && pwd)"; W="$D/pair"; mkdir -p "$W"
cat > "$W/common.h" <<'EOF'
#include <stdio.h>
#include <string.h>
#include <stdlib.h>
struct rec { char name[32]; unsigned sum; };
EOF
cat > "$W/v1.c" <<'EOF'
#include "common.h"
__attribute__((noinline)) unsigned checksum(const unsigned char *p, size_t n) {
  unsigned s = 0; for (size_t i = 0; i < n; i++) s = s * 31 + p[i]; return s; }
__attribute__((noinline)) int parse_name(struct rec *r, const char *in, size_t len) {
  memcpy(r->name, in, len);
  r->name[len] = 0;
  r->sum = checksum((const unsigned char *)in, len);
  return 0; }
__attribute__((noinline)) void show(const struct rec *r) { printf("%s %08x\n", r->name, r->sum); }
__attribute__((noinline)) void legacy_dump(const struct rec *r) {
  for (size_t i = 0; i < sizeof r->name; i++) printf("%02x", (unsigned char)r->name[i]); puts(""); }
int main(int argc, char **argv) {
  struct rec r; memset(&r, 0, sizeof r);
  if (argc < 2) return 1;
  if (parse_name(&r, argv[1], strlen(argv[1]))) return 2;
  show(&r); legacy_dump(&r); return 0; }
EOF
cat > "$W/v2.c" <<'EOF'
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
EOF
for v in v1 v2; do
  gcc -O1 -fno-stack-protector -U_FORTIFY_SOURCE -D_FORTIFY_SOURCE=0 -o "$W/$v.sym" "$W/$v.c"
  nm "$W/$v.sym" | awk '$2 ~ /^[Tt]$/ {print $1, $3}' > "$W/truth_$v.txt"
  strip -o "$W/$v" "$W/$v.sym"
done
ls -la "$W"/v1 "$W"/v2
