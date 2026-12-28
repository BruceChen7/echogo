#include "tinyasr.h"
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static int fail(const char *what, const char *err) {
    fprintf(stderr, "%s: %s\n", what, err);
    return 1;
}

static uint8_t *read_all_stdin(size_t *len) {
    size_t cap = 1 << 20;
    size_t n = 0;
    uint8_t *buf = malloc(cap);
    if (buf == NULL) return NULL;
    for (;;) {
        if (n == cap) {
            cap *= 2;
            uint8_t *next = realloc(buf, cap);
            if (next == NULL) {
                free(buf);
                return NULL;
            }
            buf = next;
        }
        size_t got = fread(buf + n, 1, cap - n, stdin);
        n += got;
        if (got == 0) break;
    }
    *len = n;
    return buf;
}

static int run_file(tinyasr_models *m, const char *lang, uint32_t beam, const char *context) {
    char err[512] = {0};
    size_t bytes_len = 0;
    uint8_t *bytes = read_all_stdin(&bytes_len);
    if (bytes == NULL) return fail("tinyasr-helper", "out of memory");
    size_t n = bytes_len / 2;
    float *pcm = malloc((n ? n : 1) * sizeof(float));
    if (pcm == NULL) {
        free(bytes);
        return fail("tinyasr-helper", "out of memory");
    }
    const int16_t *src = (const int16_t *)bytes;
    for (size_t i = 0; i < n; i++) pcm[i] = (float)src[i] / 32768.0f;
    free(bytes);

    tinyasr_file *f = tinyasr_file_new(m, lang, beam, err, sizeof err);
    if (f == NULL) {
        free(pcm);
        return fail("tinyasr-helper", err);
    }
    if (context != NULL && context[0] != '\0') {
        tinyasr_file_set_context(f, NULL, context, NULL, 0);
    }
    size_t off = 0;
    while (off < n) {
        size_t chunk = n - off > 16000 ? 16000 : n - off;
        tinyasr_file_push(f, pcm + off, chunk);
        off += chunk;
        const char *out;
        while ((out = tinyasr_file_next(f)) != NULL) {
            puts(out);
            fflush(stdout);
        }
    }
    tinyasr_file_finish(f);
    const char *out;
    while ((out = tinyasr_file_next(f)) != NULL) {
        puts(out);
        fflush(stdout);
    }
    tinyasr_file_free(f);
    free(pcm);
    return 0;
}

static int run_live(tinyasr_models *m, const char *lang, uint32_t beam, const char *context) {
    char err[512] = {0};
    tinyasr_session *s = tinyasr_session_new(m, lang, NULL, beam, 0, err, sizeof err);
    if (s == NULL) return fail("tinyasr-helper", err);
    if (context != NULL && context[0] != '\0') {
        tinyasr_session_set_context(s, NULL, context, NULL, 0);
    }
    int16_t raw[2048];
    float pcm[2048];
    for (;;) {
        size_t cnt = fread(raw, sizeof(int16_t), 2048, stdin);
        if (cnt == 0) break;
        for (size_t i = 0; i < cnt; i++) pcm[i] = (float)raw[i] / 32768.0f;
        const char *out = tinyasr_session_push(s, pcm, cnt);
        if (out != NULL) {
            puts(out);
            fflush(stdout);
        }
    }
    const char *out = tinyasr_session_finish(s);
    if (out != NULL) {
        puts(out);
        fflush(stdout);
    }
    tinyasr_session_free(s);
    return 0;
}

int main(int argc, char **argv) {
    const char *model = NULL;
    const char *vad = NULL;
    const char *lang = "zh";
    const char *context = NULL;
    uint32_t beam = 4;
    uint32_t threads = 4;
    int file_mode = 0;
    for (int i = 1; i < argc; i++) {
        if (strcmp(argv[i], "--model") == 0 && i + 1 < argc) model = argv[++i];
        else if (strcmp(argv[i], "--vad") == 0 && i + 1 < argc) vad = argv[++i];
        else if (strcmp(argv[i], "--lang") == 0 && i + 1 < argc) lang = argv[++i];
        else if (strcmp(argv[i], "--context") == 0 && i + 1 < argc) context = argv[++i];
        else if (strcmp(argv[i], "--beam") == 0 && i + 1 < argc) beam = (uint32_t)strtoul(argv[++i], NULL, 10);
        else if (strcmp(argv[i], "--threads") == 0 && i + 1 < argc) threads = (uint32_t)strtoul(argv[++i], NULL, 10);
        else if (strcmp(argv[i], "--file") == 0) file_mode = 1;
        else return fail("tinyasr-helper", "unknown argument");
    }
    if (model == NULL || vad == NULL) return fail("tinyasr-helper", "missing --model or --vad");
    char err[512] = {0};
    tinyasr_models *m = tinyasr_load_file(model, vad, err, sizeof err);
    if (m == NULL) return fail("tinyasr-helper", err);
    if (threads > 1) tinyasr_set_threads(m, threads);
    int rc = file_mode ? run_file(m, lang, beam, context) : run_live(m, lang, beam, context);
    tinyasr_free(m);
    return rc;
}
