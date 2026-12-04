/* Check Me (Centrum practice CTF, rev 200).
 * Built stripped by practice/build-attachments.sh; target.h comes from gen_target.py. */
#include <stdio.h>
#include <string.h>
#include "target.h"

static unsigned char mix(unsigned int i, unsigned char c) {
    c ^= (unsigned char)(0x37 + 13 * i);
    return (unsigned char)((c << 3) | (c >> 5));
}

static int check(const char *s) {
    size_t n = strlen(s);
    int ok = (n == FLAG_LEN);
    for (unsigned int i = 0; i < FLAG_LEN; i++) {
        unsigned char c = i < n ? (unsigned char)s[i] : 0;
        ok &= (mix(i, c) == target[i]);
    }
    return ok;
}

int main(int argc, char **argv) {
    char buf[256];
    const char *input;
    if (argc > 1) {
        input = argv[1];
    } else {
        printf("Enter the flag: ");
        fflush(stdout);
        if (!fgets(buf, sizeof buf, stdin)) return 2;
        buf[strcspn(buf, "\r\n")] = 0;
        input = buf;
    }
    if (check(input)) {
        puts("Correct! You found the flag.");
        return 0;
    }
    puts("Nope. That is not the flag.");
    return 1;
}
