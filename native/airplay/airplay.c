#include <android/log.h>
#include <errno.h>
#include <pthread.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>

#include "airplay/aac.h"
#include "airplay/protocol.h"
#include "dnssd.h"
#include "raop.h"
#include "raop_ntp.h"
#include "stream.h"

#define logi(...) __android_log_print(ANDROID_LOG_INFO, COUNTERTOP_PREFIX "-airplay", __VA_ARGS__)
#define logw(...) __android_log_print(ANDROID_LOG_WARN, COUNTERTOP_PREFIX "-airplay", __VA_ARGS__)
static pthread_mutex_t out = PTHREAD_MUTEX_INITIALIZER;
static raop_t *raop;

extern void ps_self(void **sret) __asm__("_ZN7android12ProcessState4selfEv");
extern void ps_start_pool(void *self) __asm__("_ZN7android12ProcessState15startThreadPoolEv");

static int write_all(const void *buf, size_t len) {
    const uint8_t *p = buf;
    while (len > 0) {
        ssize_t n = write(AIRPLAY_FD, p, len);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) return -1;
        p += n;
        len -= (size_t)n;
    }
    return 0;
}

static void send_msg(uint32_t kind, const void *head, uint32_t head_len, const void *body, uint32_t body_len) {
    struct airplay_header h = {kind, head_len + body_len};
    pthread_mutex_lock(&out);
    int bad = write_all(&h, sizeof(h)) || (head_len && write_all(head, head_len)) ||
              (body_len && write_all(body, body_len));
    pthread_mutex_unlock(&out);
    if (bad) {
        logw("daemon went away");
        _exit(0);
    }
}

static uint64_t mono_us(void) {
    struct timespec ts;
    clock_gettime(CLOCK_MONOTONIC, &ts);
    return (uint64_t)ts.tv_sec * 1000000u + (uint64_t)ts.tv_nsec / 1000u;
}

static struct airplay_mirror mirror;

static void video_process(void *cls, raop_ntp_t *ntp, video_decode_struct *d) {
    (void)cls;
    (void)ntp;
    if (d->data_len <= 0) return;
    struct airplay_frame f = {mono_us(), mirror.width, mirror.height};
    send_msg(MSG_FRAME, &f, sizeof(f), d->data, (uint32_t)d->data_len);
}

#define CT_ALAC 2
#define RTP_RATE 44100

static int32_t frame_due_us;

static void send_pcm(uint32_t rate, uint32_t channels, const int16_t *pcm, uint32_t samples) {
    struct airplay_audio a = {rate, channels, frame_due_us};
    send_msg(MSG_AUDIO, &a, sizeof(a), pcm, samples * 2);
}

static void audio_process(void *cls, raop_ntp_t *ntp, audio_decode_struct *d) {
    (void)cls;
    (void)ntp;
    frame_due_us = 0;
    if (d->ct == CT_ALAC && d->ntp_time_local) {
        int64_t due = ((int64_t)d->ntp_time_local - (int64_t)raop_ntp_get_local_time()) / 1000;
        if (due > 0 && due < INT32_MAX) frame_due_us = (int32_t)due;
    }
    aac_decode(d->data, d->data_len, d->rtp_time);
}

static int video_set_codec_and_size(void *cls, video_codec_t codec, unsigned short ws, unsigned short hs,
                                    unsigned short x, unsigned short y, unsigned short w, unsigned short h) {
    (void)cls;
    (void)ws;
    (void)hs;
    (void)x;
    (void)y;
    uint32_t was = mirror.codec;
    switch (codec) {
    case VIDEO_CODEC_H264:
        mirror.codec = CODEC_H264;
        break;
    case VIDEO_CODEC_H265:
        mirror.codec = CODEC_H265;
        break;
    default:
        logw("refusing codec %d", codec);
        return -1;
    }
    mirror.width = w;
    mirror.height = h;
    if (was != mirror.codec) send_msg(MSG_MIRROR, &mirror, sizeof(mirror), NULL, 0);
    return 0;
}

static void report_client_request(void *cls, char *id, char *model, char *name, bool *admit) {
    (void)cls;
    (void)id;
    logi("client %s (%s)", name ? name : "?", model ? model : "?");
    const char *n = name ? name : "";
    send_msg(MSG_CLIENT, NULL, 0, n, (uint32_t)strlen(n));
    *admit = true;
}

static void mirror_video_running(void *cls, bool on) {
    (void)cls;
    mirror.codec = 0;
    if (!on) send_msg(MSG_ENDED, NULL, 0, NULL, 0);
}

static void conn_destroy(void *cls) {
    (void)cls;
    send_msg(MSG_ENDED, NULL, 0, NULL, 0);
}

static void conn_init(void *cls) { (void)cls; }
static void conn_reset(void *cls, int reason) { (void)cls; logi("connection reset %d", reason); }
static void conn_feedback(void *cls) { (void)cls; }

static pthread_mutex_t shown_mu = PTHREAD_MUTEX_INITIALIZER;
static struct airplay_position shown = {0, 0, STATE_LOADING};

static void showing(int64_t state) {
    pthread_mutex_lock(&shown_mu);
    shown.at_us = 0;
    shown.length_us = 0;
    shown.state = state;
    pthread_mutex_unlock(&shown_mu);
}

static void video_reset(void *cls, reset_type_t t) {
    (void)cls;
    switch (t) {
    case RESET_TYPE_HLS_SHUTDOWN:
        raop_destroy_airplay_video(raop, -1);
        raop_remove_hls_connections(raop);
        showing(STATE_LOADING);
        send_msg(MSG_STOP, NULL, 0, NULL, 0);
        break;
    case RESET_TYPE_NOHOLD:
        raop_destroy_airplay_video(raop, -1);
        break;
    default:
        break;
    }
}
static void video_pause(void *cls) { (void)cls; }
static void video_resume(void *cls) { (void)cls; }
static void audio_flush(void *cls) {
    (void)cls;
    aac_flush();
    send_msg(MSG_FLUSH, NULL, 0, NULL, 0);
}
static void video_flush(void *cls) { (void)cls; }
static pthread_mutex_t level_mu = PTHREAD_MUTEX_INITIALIZER;
static float level_db = -144.0f;

static double audio_set_client_volume(void *cls) {
    (void)cls;
    pthread_mutex_lock(&level_mu);
    float db = level_db;
    pthread_mutex_unlock(&level_mu);
    return db;
}

static void audio_set_volume(void *cls, float v) {
    (void)cls;
    struct airplay_volume m = {v};
    send_msg(MSG_VOLUME, &m, sizeof(m), NULL, 0);
}

static void on_video_mute(void *cls, bool muted) {
    (void)cls;
    struct airplay_mute m = {muted};
    send_msg(MSG_MUTE, &m, sizeof(m), NULL, 0);
}
static void audio_get_format(void *cls, unsigned char *ct, unsigned short *spf, bool *screen, bool *media, uint64_t *fmt) {
    (void)cls;
    logi("audio format ct=%d spf=%d screen=%d media=%d format=%llx", *ct, *spf, *screen, *media, (unsigned long long)*fmt);
    aac_open(*ct, send_pcm);
    if (!*screen) send_msg(MSG_SOUND, NULL, 0, NULL, 0);
}
#define DMAP_TEXT 256

struct dmap_track {
    char title[DMAP_TEXT];
    char artist[DMAP_TEXT];
    char album[DMAP_TEXT];
};

static void dmap_copy(char *dst, const uint8_t *v, uint32_t len) {
    size_t n = len < DMAP_TEXT - 1 ? len : DMAP_TEXT - 1;
    memcpy(dst, v, n);
    dst[n] = '\0';
}

static void dmap_read(const uint8_t *p, size_t n, struct dmap_track *t) {
    while (n >= 8) {
        uint32_t len = (uint32_t)p[4] << 24 | (uint32_t)p[5] << 16 | (uint32_t)p[6] << 8 | p[7];
        if (len > n - 8) return;
        const uint8_t *v = p + 8;
        if (!memcmp(p, "mlit", 4)) {
            dmap_read(v, len, t);
        } else if (!memcmp(p, "minm", 4)) {
            dmap_copy(t->title, v, len);
        } else if (!memcmp(p, "asar", 4)) {
            dmap_copy(t->artist, v, len);
        } else if (!memcmp(p, "asal", 4)) {
            dmap_copy(t->album, v, len);
        }
        p += 8 + len;
        n -= 8 + len;
    }
}

static void audio_set_metadata(void *cls, const void *b, int n) {
    (void)cls;
    if (!b || n <= 0) return;
    struct dmap_track t = {{0}, {0}, {0}};
    dmap_read(b, (size_t)n, &t);
    char out[sizeof(t)];
    size_t at = 0;
    const char *parts[] = {t.title, t.artist, t.album};
    for (size_t i = 0; i < 3; i++) {
        size_t len = strlen(parts[i]);
        memcpy(out + at, parts[i], len);
        at += len;
        if (i < 2) out[at++] = '\0';
    }
    send_msg(MSG_METADATA, NULL, 0, out, (uint32_t)at);
}

static void audio_set_coverart(void *cls, const void *b, int n) {
    (void)cls;
    if (!b || n <= 0 || n > AIRPLAY_MAX_PAYLOAD) return;
    send_msg(MSG_COVERART, NULL, 0, b, (uint32_t)n);
}

static void audio_stop_coverart_rendering(void *cls) {
    (void)cls;
    send_msg(MSG_COVERART, NULL, 0, NULL, 0);
}

static void audio_set_progress(void *cls, uint32_t *s, uint32_t *c, uint32_t *e) {
    (void)cls;
    if (!s || !c || !e) return;
    struct airplay_progress p = {*s, *c, *e, RTP_RATE};
    send_msg(MSG_PROGRESS, &p, sizeof(p), NULL, 0);
}
static void display_pin(void *cls, char *pin) {
    (void)cls;
    if (pin) send_msg(MSG_PIN, NULL, 0, pin, (uint32_t)strlen(pin));
}

static void register_client(void *cls, const char *id, const char *pk, const char *name) {
    (void)cls;
    (void)id;
    (void)pk;
    if (name) send_msg(MSG_PAIRED, NULL, 0, name, (uint32_t)strlen(name));
}

static const char *passwd(void *cls, int *len) { (void)cls; *len = 0; return NULL; }
static void export_dacp(void *cls, const char *active_remote, const char *dacp_id) {
    (void)cls;
    if (!active_remote || !dacp_id || !*active_remote || !*dacp_id) return;
    size_t id_len = strlen(dacp_id), remote_len = strlen(active_remote);
    char out[256];
    if (id_len + 1 + remote_len > sizeof(out)) return;
    memcpy(out, dacp_id, id_len);
    out[id_len] = '\0';
    memcpy(out + id_len + 1, active_remote, remote_len);
    send_msg(MSG_REMOTE, NULL, 0, out, (uint32_t)(id_len + 1 + remote_len));
}

static void on_video_play(void *cls, const char *loc, const float start) {
    (void)cls;
    if (!loc) return;
    logi("video play %s from %.1fs", loc, start);
    showing(STATE_LOADING);
    struct airplay_play p = {(int64_t)((double)start * 1e6)};
    send_msg(MSG_PLAY, &p, sizeof(p), loc, (uint32_t)strlen(loc));
}

static void on_video_scrub(void *cls, const float at) {
    (void)cls;
    struct airplay_scrub s = {(int64_t)((double)at * 1e6)};
    send_msg(MSG_SCRUB, &s, sizeof(s), NULL, 0);
}

static void on_video_rate(void *cls, const float rate) {
    (void)cls;
    struct airplay_rate r = {rate > 0.0f};
    send_msg(MSG_RATE, &r, sizeof(r), NULL, 0);
}

static void on_video_stop(void *cls) {
    (void)cls;
    showing(STATE_LOADING);
    send_msg(MSG_STOP, NULL, 0, NULL, 0);
}

static void on_video_acquire_playback_info(void *cls, playback_info_t *p) {
    (void)cls;
    pthread_mutex_lock(&shown_mu);
    struct airplay_position now = shown;
    pthread_mutex_unlock(&shown_mu);
    p->ready_to_play = now.state == STATE_PLAYING || now.state == STATE_PAUSED || now.state == STATE_ENDED;
    p->playback_likely_to_keep_up = p->ready_to_play;
    p->playback_buffer_empty = !p->ready_to_play;
    p->playback_buffer_full = p->ready_to_play;
    p->rate = now.state == STATE_PLAYING ? 1.0f : 0.0f;
    p->duration = (double)now.length_us / 1e6;
    p->position = (double)now.at_us / 1e6;
    p->seek_start = 0;
    p->seek_duration = p->duration;
    if (now.state == STATE_LOADING) p->position = -1.0;
    if (now.state == STATE_ENDED) p->position = p->duration;
    if (now.state == STATE_OVER) {
        p->position = -1.0;
        p->duration = -1.0;
    }
}

static float on_video_playlist_remove(void *cls) {
    (void)cls;
    pthread_mutex_lock(&shown_mu);
    float at = (float)((double)shown.at_us / 1e6);
    pthread_mutex_unlock(&shown_mu);
    struct airplay_rate r = {0};
    send_msg(MSG_RATE, &r, sizeof(r), NULL, 0);
    return at;
}
static void get_custom_profile(void *cls, const char **p) { (void)cls; *p = NULL; }

static void log_line(void *cls, int level, const char *msg) {
    (void)cls;
    if (level <= 4) logw("%s", msg);
    else if (level <= 6) logi("%s", msg);
}

static int parse_mac(const char *s, char out[6]) {
    unsigned v[6];
    if (sscanf(s, "%x:%x:%x:%x:%x:%x", &v[0], &v[1], &v[2], &v[3], &v[4], &v[5]) != 6) return -1;
    for (int i = 0; i < 6; i++) out[i] = (char)v[i];
    return 0;
}

static int read_all(void *buf, size_t len) {
    uint8_t *p = buf;
    while (len > 0) {
        ssize_t n = read(AIRPLAY_FD, p, len);
        if (n < 0 && errno == EINTR) continue;
        if (n <= 0) return -1;
        p += n;
        len -= (size_t)n;
    }
    return 0;
}

static void listen_daemon(void) {
    for (;;) {
        struct airplay_header h;
        if (read_all(&h, sizeof(h))) return;
        if (h.length > AIRPLAY_MAX_PAYLOAD) return;
        if (h.kind == MSG_LEVEL && h.length == sizeof(struct airplay_volume)) {
            struct airplay_volume l;
            if (read_all(&l, sizeof(l))) return;
            pthread_mutex_lock(&level_mu);
            level_db = l.db;
            pthread_mutex_unlock(&level_mu);
            continue;
        }
        if (h.kind == MSG_POSITION && h.length == sizeof(struct airplay_position)) {
            struct airplay_position p;
            if (read_all(&p, sizeof(p))) return;
            pthread_mutex_lock(&shown_mu);
            shown = p;
            pthread_mutex_unlock(&shown_mu);
            continue;
        }
        char skip[256];
        uint32_t left = h.length;
        while (left > 0) {
            uint32_t n = left < sizeof(skip) ? left : (uint32_t)sizeof(skip);
            if (read_all(skip, n)) return;
            left -= n;
        }
        if (h.kind == MSG_DISCONNECT) raop_remove_known_connections(raop);
    }
}

int main(int argc, char **argv) {
    if (argc < 7) {
        fprintf(stderr, "usage: %s NAME MAC KEYFILE WIDTH HEIGHT LANGUAGE\n", argv[0]);
        return 2;
    }
    int screen = atoi(argv[4]) > 0 && atoi(argv[5]) > 0;
    const char *name = argv[1];
    char hw[6];
    if (parse_mac(argv[2], hw)) {
        fprintf(stderr, "bad mac %s\n", argv[2]);
        return 2;
    }
    signal(SIGPIPE, SIG_IGN);
    void *ps = NULL;
    ps_self(&ps);
    ps_start_pool(ps);

    raop_callbacks_t cb;
    memset(&cb, 0, sizeof(cb));
    cb.conn_init = conn_init;
    cb.conn_destroy = conn_destroy;
    cb.conn_reset = conn_reset;
    cb.conn_feedback = conn_feedback;
    cb.audio_process = audio_process;
    cb.video_process = video_process;
    cb.audio_flush = audio_flush;
    cb.video_flush = video_flush;
    cb.video_pause = video_pause;
    cb.video_resume = video_resume;
    cb.audio_set_client_volume = audio_set_client_volume;
    cb.audio_set_volume = audio_set_volume;
    cb.audio_get_format = audio_get_format;
    cb.audio_set_metadata = audio_set_metadata;
    cb.audio_set_coverart = audio_set_coverart;
    cb.audio_stop_coverart_rendering = audio_stop_coverart_rendering;
    cb.audio_set_progress = audio_set_progress;
    cb.report_client_request = report_client_request;
    cb.display_pin = display_pin;
    cb.register_client = register_client;
    cb.passwd = passwd;
    cb.export_dacp = export_dacp;
    cb.video_reset = video_reset;
    cb.video_set_codec_and_size = video_set_codec_and_size;
    cb.mirror_video_running = mirror_video_running;
    cb.on_video_play = on_video_play;
    cb.on_video_scrub = on_video_scrub;
    cb.on_video_rate = on_video_rate;
    cb.on_video_stop = on_video_stop;
    cb.on_video_playlist_remove = on_video_playlist_remove;
    cb.on_video_acquire_playback_info = on_video_acquire_playback_info;
    cb.on_video_mute = on_video_mute;
    cb.get_custom_profile = get_custom_profile;

    raop = raop_init(&cb);
    if (!raop) return 1;
    raop_set_log_callback(raop, log_line, NULL);
    raop_set_log_level(raop, 6);
    if (raop_init2(raop, 1, argv[2], argv[3])) return 1;
    raop_set_plist(raop, "width", atoi(argv[4]));
    raop_set_plist(raop, "height", atoi(argv[5]));
    raop_set_plist(raop, "refreshRate", 60);
    raop_set_plist(raop, "maxFPS", 30);
    if (screen) {
        raop_set_plist(raop, "hls", 1);
        raop_set_plist(raop, "pin", 0);
        raop_set_lang(raop, NULL, NULL, argv[6]);
    }

    unsigned short tcp[2] = {AIRPLAY_MIRROR_PORT, AIRPLAY_PORT};
    unsigned short udp[3] = {AIRPLAY_TIMING_PORT, AIRPLAY_CONTROL_PORT, AIRPLAY_DATA_PORT};
    raop_set_tcp_ports(raop, tcp);
    raop_set_udp_ports(raop, udp);
    unsigned short port = raop_get_port(raop);
    if (raop_start_httpd(raop, &port) < 0) {
        logw("httpd failed");
        return 1;
    }
    raop_set_port(raop, port);

    int err = 0;
    dnssd_t *dnssd = dnssd_init(name, (int)strlen(name), hw, sizeof(hw), 0, &err);
    if (err || !dnssd) {
        logw("dnssd_init %d", err);
        return 1;
    }
    raop_set_dnssd(raop, dnssd);
    if (!screen) {
        dnssd_set_airplay_features(dnssd, 7, 0);
    } else {
        dnssd_set_airplay_features(dnssd, 42, 1);
        dnssd_set_airplay_features(dnssd, 0, 1);
        dnssd_set_airplay_features(dnssd, 4, 1);
    }
    if (dnssd_build_records(dnssd)) {
        logw("building the announcement records failed");
        return 1;
    }
    const char *raop_name = dnssd_get_raop_name(dnssd);
    const char *airplay_name = dnssd_get_airplay_name(dnssd);
    int raop_txt_len = 0, airplay_txt_len = 0;
    const char *raop_txt = dnssd_get_raop_txt(dnssd, &raop_txt_len);
    const char *airplay_txt = dnssd_get_airplay_txt(dnssd, &airplay_txt_len);
    logi("listening as \"%s\" on port %d", name, port);

    struct airplay_ready r = {
        AIRPLAY_VERSION, port, (uint32_t)strlen(raop_name), (uint32_t)strlen(airplay_name),
        (uint32_t)raop_txt_len, (uint32_t)airplay_txt_len,
    };
    uint32_t body_len = r.raop_name + r.airplay_name + r.raop_txt + r.airplay_txt;
    char *body = malloc(body_len);
    if (!body) return 1;
    char *at = body;
    memcpy(at, raop_name, r.raop_name);
    at += r.raop_name;
    memcpy(at, airplay_name, r.airplay_name);
    at += r.airplay_name;
    memcpy(at, raop_txt, r.raop_txt);
    at += r.raop_txt;
    memcpy(at, airplay_txt, r.airplay_txt);
    send_msg(MSG_READY, &r, sizeof(r), body, body_len);
    free(body);
    listen_daemon();
    return 0;
}
