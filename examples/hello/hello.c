#include <stdio.h>
#include <string.h>
int greet(char *out, const char *name) { strcpy(out, "hi "); strcat(out, name); return (int)strlen(out); }
int main(int argc, char **argv) { char b[64]; if (argc > 1) printf("%d\n", greet(b, argv[1])); return 0; }
