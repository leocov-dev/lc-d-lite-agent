// Spikes 2 + 3: display path (fbdev vs DRM/KMS) and PNG decode/render cost.
//
//   disp info                          DRM connectors, modes, planes; fb0 info
//   disp fb [reps]                     timed full-frame writes to /dev/fb0
//   disp kms FMT [secs]                modeset + double-buffered page flips
//   disp decode MODE [reps] FILE...    PNG decode cost (one MODE per process
//                                      so peak RSS is per mode)
//   disp show FMT [secs] FILE...       end to end: read, sha256, decode
//                                      straight into the back buffer, flip
//
// FMT: xrgb8888 | rgb565. MODE: whole | stream | rgb565 | sha.
// Read-only on the system. Needs DRM master (nothing else may own the
// display); the console comes back on exit.
#include <png.h>
#include <openssl/evp.h>
#include <xf86drm.h>
#include <xf86drmMode.h>
#include <drm_fourcc.h>
#include <linux/fb.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/resource.h>
#include <fcntl.h>
#include <poll.h>
#include <unistd.h>

#include <algorithm>
#include <chrono>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <string>
#include <vector>

using clk = std::chrono::steady_clock;
static double ms(clk::time_point a, clk::time_point b) {
  return std::chrono::duration<double, std::milli>(b - a).count();
}

struct Stats {
  std::vector<double> v;
  void add(double x) { v.push_back(x); }
  std::string str() {
    if (v.empty()) return "-";
    std::sort(v.begin(), v.end());
    char b[96];
    snprintf(b, sizeof b, "min %.1f med %.1f max %.1f ms", v.front(), v[v.size() / 2], v.back());
    return b;
  }
};

static long maxrss_kb() {
  rusage r{};
  getrusage(RUSAGE_SELF, &r);
  return r.ru_maxrss;
}

static std::vector<unsigned char> read_file(const char *path) {
  FILE *f = fopen(path, "rb");
  if (!f) { perror(path); exit(1); }
  std::vector<unsigned char> v;
  unsigned char buf[1 << 16];
  size_t n;
  while ((n = fread(buf, 1, sizeof buf, f)) > 0) v.insert(v.end(), buf, buf + n);
  fclose(f);
  return v;
}

static void sha256(const std::vector<unsigned char> &d, unsigned char out[32]) {
  unsigned int n = 32;
  EVP_Digest(d.data(), d.size(), out, &n, EVP_sha256(), nullptr);
}

// ---------- PNG ----------

struct Reader { const std::vector<unsigned char> *v; size_t off; };
static void read_cb(png_structp p, png_bytep d, png_size_t n) {
  auto *r = static_cast<Reader *>(png_get_io_ptr(p));
  if (r->off + n > r->v->size()) png_error(p, "short read");
  memcpy(d, r->v->data() + r->off, n);
  r->off += n;
}

enum class Out { XRGB, RGB };

struct Png {
  png_structp p = nullptr;
  png_infop i = nullptr;
  Reader r;
  unsigned w = 0, h = 0;
  int passes = 1;
  int color = 0, depth = 0;
  Png(const std::vector<unsigned char> &d, Out out) : r{&d, 0} {
    p = png_create_read_struct(PNG_LIBPNG_VER_STRING, nullptr, nullptr, nullptr);
    i = png_create_info_struct(p);
    if (setjmp(png_jmpbuf(p))) { fprintf(stderr, "png error\n"); exit(1); }
    png_set_read_fn(p, &r, read_cb);
    png_read_info(p, i);
    w = png_get_image_width(p, i);
    h = png_get_image_height(p, i);
    color = png_get_color_type(p, i);
    depth = png_get_bit_depth(p, i);
    png_set_strip_16(p);
    png_set_packing(p);
    if (color == PNG_COLOR_TYPE_PALETTE) png_set_palette_to_rgb(p);
    if (color == PNG_COLOR_TYPE_GRAY || color == PNG_COLOR_TYPE_GRAY_ALPHA) png_set_gray_to_rgb(p);
    // Screenshots are opaque; drop alpha rather than composite.
    if (color & PNG_COLOR_MASK_ALPHA) png_set_strip_alpha(p);
    png_set_strip_alpha(p);
    if (out == Out::XRGB) {
      png_set_bgr(p);                              // B,G,R,X bytes = XRGB8888 LE
      png_set_filler(p, 0xff, PNG_FILLER_AFTER);
    }
    passes = png_set_interlace_handling(p);
    png_read_update_info(p, i);
  }
  ~Png() { png_destroy_read_struct(&p, &i, nullptr); }
  size_t rowbytes() { return png_get_rowbytes(p, i); }
};

static inline uint16_t to565(const unsigned char *rgb) {
  return uint16_t(((rgb[0] & 0xf8) << 8) | ((rgb[1] & 0xfc) << 3) | (rgb[2] >> 3));
}

// Decode the whole image into one buffer (libpng converts to XRGB8888).
static std::vector<unsigned char> decode_whole(const std::vector<unsigned char> &d, unsigned &w, unsigned &h) {
  Png g(d, Out::XRGB);
  w = g.w; h = g.h;
  std::vector<unsigned char> img(g.rowbytes() * g.h);
  std::vector<png_bytep> rows(g.h);
  for (unsigned y = 0; y < g.h; y++) rows[y] = img.data() + y * g.rowbytes();
  if (setjmp(png_jmpbuf(g.p))) { fprintf(stderr, "png error\n"); exit(1); }
  png_read_image(g.p, rows.data());
  return img;
}

// Decode row by row straight into dst (e.g. a mapped dumb buffer).
// fmt: 32 = XRGB8888, 16 = RGB565. Non-interlaced images only stream; for
// interlaced ones libpng needs all rows, so fall back to whole + copy.
static void decode_into(const std::vector<unsigned char> &d, unsigned char *dst, unsigned pitch,
                        unsigned maxw, unsigned maxh, int fmt) {
  Png g(d, fmt == 32 ? Out::XRGB : Out::RGB);
  if (setjmp(png_jmpbuf(g.p))) { fprintf(stderr, "png error\n"); exit(1); }
  unsigned cw = std::min(g.w, maxw), ch = std::min(g.h, maxh);
  std::vector<unsigned char> row(g.rowbytes());
  if (g.passes > 1) { fprintf(stderr, "interlaced PNG: streaming not supported\n"); exit(1); }
  for (unsigned y = 0; y < g.h; y++) {
    png_read_row(g.p, row.data(), nullptr);
    if (y >= ch) continue;
    unsigned char *o = dst + size_t(y) * pitch;
    if (fmt == 32) {
      memcpy(o, row.data(), size_t(cw) * 4);
    } else {
      auto *o16 = reinterpret_cast<uint16_t *>(o);
      for (unsigned x = 0; x < cw; x++) o16[x] = to565(&row[x * 3]);
    }
  }
}

static int cmd_decode(int argc, char **argv) {
  if (argc < 1) { fprintf(stderr, "decode MODE [reps] FILE...\n"); return 2; }
  std::string mode = argv[0];
  int reps = 5, a = 1;
  if (argc > 1 && atoi(argv[1]) > 0) { reps = atoi(argv[1]); a = 2; }
  for (; a < argc; a++) {
    auto t0 = clk::now();
    auto data = read_file(argv[a]);
    double tread = ms(t0, clk::now());
    Stats st;
    unsigned w = 0, h = 0;
    for (int r = 0; r < reps; r++) {
      auto s = clk::now();
      if (mode == "whole") {
        auto img = decode_whole(data, w, h);
      } else if (mode == "stream" || mode == "rgb565") {
        int fmt = mode == "stream" ? 32 : 16;
        Png probe(data, Out::RGB);
        w = probe.w; h = probe.h;
        std::vector<unsigned char> dst(size_t(w) * h * (fmt / 8));
        decode_into(data, dst.data(), w * (fmt / 8), w, h, fmt);
      } else if (mode == "sha") {
        unsigned char out[32];
        sha256(data, out);
      } else { fprintf(stderr, "bad mode\n"); return 2; }
      st.add(ms(s, clk::now()));
    }
    const char *slash = strrchr(argv[a], '/');
    printf("%-22s %8zu B %ux%u  read %.1f ms  %-6s %s\n", slash ? slash + 1 : argv[a], data.size(), w, h,
           tread, mode.c_str(), st.str().c_str());
  }
  printf("peak RSS %ld KB (mode %s)\n", maxrss_kb(), mode.c_str());
  return 0;
}

// ---------- DRM/KMS ----------

struct Buf {
  uint32_t handle = 0, pitch = 0, fb = 0;
  uint64_t size = 0;
  unsigned char *map = nullptr;
};

struct Kms {
  int fd = -1;
  uint32_t conn = 0, crtc = 0;
  drmModeModeInfo mode{};
  drmModeCrtc *saved = nullptr;
  int bpp = 32;
  uint32_t fourcc = DRM_FORMAT_XRGB8888;
  Buf b[2];
  int front = 0;

  bool open_card() {
    fd = open("/dev/dri/card0", O_RDWR | O_CLOEXEC);
    if (fd < 0) { perror("/dev/dri/card0"); return false; }
    if (drmSetMaster(fd) != 0) {
      if (!drmIsMaster(fd)) { perror("drmSetMaster (someone else owns the display?)"); return false; }
    }
    drmModeRes *res = drmModeGetResources(fd);
    if (!res) { perror("drmModeGetResources"); return false; }
    for (int c = 0; c < res->count_connectors && !conn; c++) {
      drmModeConnector *k = drmModeGetConnector(fd, res->connectors[c]);
      if (k && k->connection == DRM_MODE_CONNECTED && k->count_modes > 0) {
        int pick = -1;
        for (int m = 0; m < k->count_modes; m++) {
          auto &mi = k->modes[m];
          if (mi.hdisplay == 1920 && mi.vdisplay == 1080 && !(mi.flags & DRM_MODE_FLAG_INTERLACE) &&
              (pick < 0 || mi.vrefresh == 60))
            pick = m;
        }
        if (pick < 0) pick = 0;
        mode = k->modes[pick];
        conn = k->connector_id;
        drmModeEncoder *e = k->encoder_id ? drmModeGetEncoder(fd, k->encoder_id) : nullptr;
        if (e && e->crtc_id) crtc = e->crtc_id;
        if (!crtc)
          for (int ei = 0; ei < k->count_encoders && !crtc; ei++) {
            drmModeEncoder *e2 = drmModeGetEncoder(fd, k->encoders[ei]);
            for (int ci = 0; e2 && ci < res->count_crtcs; ci++)
              if (e2->possible_crtcs & (1u << ci)) { crtc = res->crtcs[ci]; break; }
            drmModeFreeEncoder(e2);
          }
        drmModeFreeEncoder(e);
      }
      drmModeFreeConnector(k);
    }
    drmModeFreeResources(res);
    if (!conn || !crtc) { fprintf(stderr, "no connected display\n"); return false; }
    saved = drmModeGetCrtc(fd, crtc);
    return true;
  }

  bool make(Buf &x) {
    drm_mode_create_dumb c{};
    c.width = mode.hdisplay; c.height = mode.vdisplay; c.bpp = bpp;
    if (drmIoctl(fd, DRM_IOCTL_MODE_CREATE_DUMB, &c)) { perror("create dumb"); return false; }
    x.handle = c.handle; x.pitch = c.pitch; x.size = c.size;
    uint32_t h[4] = {x.handle}, p[4] = {x.pitch}, o[4] = {0};
    if (drmModeAddFB2(fd, mode.hdisplay, mode.vdisplay, fourcc, h, p, o, &x.fb, 0)) { perror("addfb2"); return false; }
    drm_mode_map_dumb m{};
    m.handle = x.handle;
    if (drmIoctl(fd, DRM_IOCTL_MODE_MAP_DUMB, &m)) { perror("map dumb"); return false; }
    x.map = static_cast<unsigned char *>(mmap(nullptr, x.size, PROT_READ | PROT_WRITE, MAP_SHARED, fd, m.offset));
    if (x.map == MAP_FAILED) { perror("mmap"); return false; }
    return true;
  }

  bool setup(const std::string &fmt) {
    if (fmt == "rgb565") { bpp = 16; fourcc = DRM_FORMAT_RGB565; }
    if (!open_card() || !make(b[0]) || !make(b[1])) return false;
    memset(b[0].map, 0, b[0].size);
    if (drmModeSetCrtc(fd, crtc, b[0].fb, 0, 0, &conn, 1, &mode)) { perror("setcrtc"); return false; }
    front = 0;
    return true;
  }

  static void on_flip(int, unsigned, unsigned, unsigned, void *data) { *static_cast<bool *>(data) = true; }

  // Show back buffer; returns ms until the flip completed (next vblank).
  double flip() {
    int back = 1 - front;
    bool done = false;
    auto t0 = clk::now();
    if (drmModePageFlip(fd, crtc, b[back].fb, DRM_MODE_PAGE_FLIP_EVENT, &done)) { perror("pageflip"); return -1; }
    drmEventContext ev{};
    ev.version = 2;
    ev.page_flip_handler = on_flip;
    while (!done) {
      pollfd pf{fd, POLLIN, 0};
      if (poll(&pf, 1, 1000) <= 0) { fprintf(stderr, "flip timeout\n"); return -1; }
      drmHandleEvent(fd, &ev);
    }
    front = back;
    return ms(t0, clk::now());
  }
  Buf &backbuf() { return b[1 - front]; }

  ~Kms() {
    if (saved) {
      drmModeSetCrtc(fd, saved->crtc_id, saved->buffer_id, saved->x, saved->y, &conn, 1, &saved->mode);
      drmModeFreeCrtc(saved);
    }
    for (auto &x : b) {
      if (x.map) munmap(x.map, x.size);
      if (x.fb) drmModeRmFB(fd, x.fb);
      if (x.handle) { drm_mode_destroy_dumb d{}; d.handle = x.handle; drmIoctl(fd, DRM_IOCTL_MODE_DESTROY_DUMB, &d); }
    }
    if (fd >= 0) { drmDropMaster(fd); close(fd); }
  }
};

static void pattern(Buf &x, unsigned w, unsigned h, int bpp, int phase) {
  for (unsigned y = 0; y < h; y++) {
    unsigned char *row = x.map + size_t(y) * x.pitch;
    for (unsigned xx = 0; xx < w; xx++) {
      unsigned char r = (xx + phase * 8) & 0xff, g = y & 0xff, bl = ((xx ^ y) + phase * 32) & 0xff;
      if (((xx / 120) + (y / 120) + phase) % 2) r = g = bl = 255 - g;
      if (bpp == 32) {
        reinterpret_cast<uint32_t *>(row)[xx] = 0xff000000u | (r << 16) | (g << 8) | bl;
      } else {
        unsigned char rgb[3] = {r, g, bl};
        reinterpret_cast<uint16_t *>(row)[xx] = to565(rgb);
      }
    }
  }
}

static int cmd_info() {
  int fd = open("/dev/dri/card0", O_RDWR | O_CLOEXEC);
  if (fd < 0) { perror("card0"); return 1; }
  drmVersionPtr v = drmGetVersion(fd);
  printf("driver %s %d.%d.%d (%s)\n", v->name, v->version_major, v->version_minor, v->version_patchlevel, v->desc);
  drmFreeVersion(v);
  uint64_t cap = 0;
  drmGetCap(fd, DRM_CAP_DUMB_BUFFER, &cap); printf("dumb buffers %llu\n", (unsigned long long)cap);
  drmGetCap(fd, DRM_CAP_DUMB_PREFERRED_DEPTH, &cap); printf("preferred depth %llu\n", (unsigned long long)cap);
  drmGetCap(fd, DRM_CAP_DUMB_PREFER_SHADOW, &cap); printf("prefer shadow %llu\n", (unsigned long long)cap);
  drmGetCap(fd, DRM_CAP_ASYNC_PAGE_FLIP, &cap); printf("async page flip %llu\n", (unsigned long long)cap);
  drmModeRes *res = drmModeGetResources(fd);
  printf("crtcs %d connectors %d encoders %d\n", res->count_crtcs, res->count_connectors, res->count_encoders);
  for (int c = 0; c < res->count_connectors; c++) {
    drmModeConnector *k = drmModeGetConnector(fd, res->connectors[c]);
    printf("connector %u type %u %s modes %d\n", k->connector_id, k->connector_type,
           k->connection == DRM_MODE_CONNECTED ? "connected" : "disconnected", k->count_modes);
    for (int m = 0; m < k->count_modes && m < 8; m++)
      printf("  %s %uHz%s%s\n", k->modes[m].name, k->modes[m].vrefresh,
             k->modes[m].flags & DRM_MODE_FLAG_INTERLACE ? " interlaced" : "",
             k->modes[m].type & DRM_MODE_TYPE_PREFERRED ? " preferred" : "");
    drmModeFreeConnector(k);
  }
  for (int c = 0; c < res->count_crtcs; c++) {
    drmModeCrtc *cr = drmModeGetCrtc(fd, res->crtcs[c]);
    if (cr->mode_valid) printf("crtc %u active %s fb %u\n", cr->crtc_id, cr->mode.name, cr->buffer_id);
    drmModeFreeCrtc(cr);
  }
  drmModeFreeResources(res);
  drmSetClientCap(fd, DRM_CLIENT_CAP_UNIVERSAL_PLANES, 1);
  drmModePlaneRes *pr = drmModeGetPlaneResources(fd);
  printf("planes %u\n", pr ? pr->count_planes : 0);
  for (unsigned i = 0; pr && i < pr->count_planes && i < 3; i++) {
    drmModePlane *pl = drmModeGetPlane(fd, pr->planes[i]);
    printf("  plane %u formats:", pl->plane_id);
    for (unsigned f = 0; f < pl->count_formats && f < 24; f++) {
      uint32_t x = pl->formats[f];
      printf(" %c%c%c%c", x & 0xff, (x >> 8) & 0xff, (x >> 16) & 0xff, x >> 24);
    }
    printf("\n");
    drmModeFreePlane(pl);
  }
  close(fd);
  int fb = open("/dev/fb0", O_RDONLY);
  if (fb >= 0) {
    fb_var_screeninfo vi{};
    fb_fix_screeninfo fi{};
    ioctl(fb, FBIOGET_VSCREENINFO, &vi);
    ioctl(fb, FBIOGET_FSCREENINFO, &fi);
    printf("fb0 %s %ux%u virtual %ux%u bpp %u line %u smem %u KB\n", fi.id, vi.xres, vi.yres, vi.xres_virtual,
           vi.yres_virtual, vi.bits_per_pixel, fi.line_length, fi.smem_len / 1024);
    close(fb);
  }
  return 0;
}

static int cmd_fb(int reps) {
  int fd = open("/dev/fb0", O_RDWR);
  if (fd < 0) { perror("/dev/fb0"); return 1; }
  fb_var_screeninfo vi{};
  fb_fix_screeninfo fi{};
  ioctl(fd, FBIOGET_VSCREENINFO, &vi);
  ioctl(fd, FBIOGET_FSCREENINFO, &fi);
  size_t len = size_t(fi.line_length) * vi.yres;
  auto *map = static_cast<unsigned char *>(mmap(nullptr, len, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0));
  if (map == MAP_FAILED) { perror("mmap fb0"); return 1; }
  Buf x;
  x.map = map; x.pitch = fi.line_length;
  std::vector<unsigned char> ram(len);
  Stats draw, copy;
  for (int r = 0; r < reps; r++) {
    auto t0 = clk::now();
    pattern(x, vi.xres, vi.yres, vi.bits_per_pixel, r);
    draw.add(ms(t0, clk::now()));
    t0 = clk::now();
    memcpy(map, ram.data(), len);
    copy.add(ms(t0, clk::now()));
  }
  printf("fb0 %ux%u bpp %u\n  draw pattern in place: %s\n  memcpy full frame:     %s\n", vi.xres, vi.yres,
         vi.bits_per_pixel, draw.str().c_str(), copy.str().c_str());
  munmap(map, len);
  close(fd);
  return 0;
}

static int cmd_kms(const std::string &fmt, int secs) {
  Kms k;
  if (!k.setup(fmt)) return 1;
  unsigned w = k.mode.hdisplay, h = k.mode.vdisplay;
  printf("mode %s %uHz, %s, pitch %u, buffer %llu KB x2\n", k.mode.name, k.mode.vrefresh, fmt.c_str(),
         k.b[0].pitch, (unsigned long long)k.b[0].size / 1024);
  std::vector<unsigned char> ram(k.b[0].size);
  Stats draw, copy, rd, flip, period;
  // Flip timing with nothing to draw: should match the refresh period.
  for (int i = 0; i < 30; i++) period.add(k.flip());
  auto end = clk::now() + std::chrono::seconds(secs);
  int phase = 0;
  while (clk::now() < end) {
    Buf &bb = k.backbuf();
    auto t0 = clk::now();
    pattern(bb, w, h, k.bpp, phase++);
    draw.add(ms(t0, clk::now()));
    t0 = clk::now();
    memcpy(bb.map, ram.data(), bb.size);
    copy.add(ms(t0, clk::now()));
    t0 = clk::now();
    memcpy(ram.data(), bb.map, bb.size);  // read back: shows if mapping is uncached
    rd.add(ms(t0, clk::now()));
    pattern(bb, w, h, k.bpp, phase);
    flip.add(k.flip());
  }
  printf("  idle flip (vblank period): %s\n  draw pattern into buffer:  %s\n  memcpy RAM -> buffer:      %s\n"
         "  memcpy buffer -> RAM:      %s\n  flip after draw:           %s\n",
         period.str().c_str(), draw.str().c_str(), copy.str().c_str(), rd.str().c_str(), flip.str().c_str());
  return 0;
}

static int cmd_show(const std::string &fmt, int secs, int argc, char **argv) {
  Kms k;
  if (!k.setup(fmt)) return 1;
  int bytes = k.bpp / 8;
  printf("mode %s %uHz, %s\n", k.mode.name, k.mode.vrefresh, fmt.c_str());
  for (int a = 0; a < argc; a++) {
    for (int via = 0; via < 2; via++) {
      auto t0 = clk::now();
      auto data = read_file(argv[a]);
      auto t1 = clk::now();
      unsigned char sum[32];
      sha256(data, sum);
      auto t2 = clk::now();
      Buf &bb = k.backbuf();
      if (via == 0) {
        decode_into(data, bb.map, bb.pitch, k.mode.hdisplay, k.mode.vdisplay, k.bpp);
      } else {
        // Decode into RAM first (validate before touching the screen), then copy.
        std::vector<unsigned char> ram(size_t(bb.pitch) * k.mode.vdisplay);
        decode_into(data, ram.data(), bb.pitch, k.mode.hdisplay, k.mode.vdisplay, k.bpp);
        memcpy(bb.map, ram.data(), ram.size());
      }
      auto t3 = clk::now();
      double f = k.flip();
      auto t4 = clk::now();
      const char *slash = strrchr(argv[a], '/');
      printf("%-22s %-11s read %6.1f  sha256 %6.1f  decode+copy %7.1f  flip %5.1f  total %7.1f ms\n",
             slash ? slash + 1 : argv[a], via ? "via-ram" : "direct", ms(t0, t1), ms(t1, t2), ms(t2, t3), f,
             ms(t0, t4));
      (void)bytes;
      sleep(secs);
    }
  }
  printf("peak RSS %ld KB\n", maxrss_kb());
  return 0;
}

int main(int argc, char **argv) {
  if (argc < 2) {
    fprintf(stderr, "usage: disp info | fb [reps] | kms FMT [secs] | decode MODE [reps] FILE... | show FMT [secs] FILE...\n");
    return 2;
  }
  std::string c = argv[1];
  if (c == "info") return cmd_info();
  if (c == "fb") return cmd_fb(argc > 2 ? atoi(argv[2]) : 10);
  if (c == "kms" && argc > 2) return cmd_kms(argv[2], argc > 3 ? atoi(argv[3]) : 5);
  if (c == "decode") return cmd_decode(argc - 2, argv + 2);
  if (c == "show" && argc > 3) {
    int secs = atoi(argv[3]);
    return cmd_show(argv[2], secs, argc - 4, argv + 4);
  }
  fprintf(stderr, "bad command\n");
  return 2;
}
