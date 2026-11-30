// Spike 8: C++ + libpng cross-build check. Encodes a 1920x1080 RGB image
// to PNG in memory, decodes it back, verifies pixels.
#include <png.h>
#include <chrono>
#include <cstdio>
#include <cstring>
#include <string>
#include <vector>

static void write_cb(png_structp p, png_bytep d, png_size_t n) {
  auto *v = static_cast<std::vector<unsigned char> *>(png_get_io_ptr(p));
  v->insert(v->end(), d, d + n);
}
struct Reader { const std::vector<unsigned char> *v; size_t off; };
static void read_cb(png_structp p, png_bytep d, png_size_t n) {
  auto *r = static_cast<Reader *>(png_get_io_ptr(p));
  if (r->off + n > r->v->size()) png_error(p, "short read");
  std::memcpy(d, r->v->data() + r->off, n); r->off += n;
}

int main() {
  const int W = 1920, H = 1080;
  std::vector<unsigned char> img(W * H * 3);
  for (int y = 0; y < H; y++)
    for (int x = 0; x < W; x++) {
      unsigned char *px = &img[(y * W + x) * 3];
      px[0] = x & 0xff; px[1] = y & 0xff; px[2] = (x ^ y) & 0xff;
    }
  using clk = std::chrono::steady_clock;
  auto t0 = clk::now();

  std::vector<unsigned char> png;
  png_structp w = png_create_write_struct(PNG_LIBPNG_VER_STRING, nullptr, nullptr, nullptr);
  png_infop wi = png_create_info_struct(w);
  if (setjmp(png_jmpbuf(w))) { std::puts("encode failed"); return 1; }
  png_set_write_fn(w, &png, write_cb, nullptr);
  png_set_IHDR(w, wi, W, H, 8, PNG_COLOR_TYPE_RGB, PNG_INTERLACE_NONE,
               PNG_COMPRESSION_TYPE_DEFAULT, PNG_FILTER_TYPE_DEFAULT);
  png_write_info(w, wi);
  for (int y = 0; y < H; y++) png_write_row(w, &img[y * W * 3]);
  png_write_end(w, nullptr);
  png_destroy_write_struct(&w, &wi);
  auto t1 = clk::now();

  std::vector<unsigned char> out(W * H * 3);
  Reader rd{&png, 0};
  png_structp r = png_create_read_struct(PNG_LIBPNG_VER_STRING, nullptr, nullptr, nullptr);
  png_infop ri = png_create_info_struct(r);
  if (setjmp(png_jmpbuf(r))) { std::puts("decode failed"); return 1; }
  png_set_read_fn(r, &rd, read_cb);
  png_read_info(r, ri);
  for (int y = 0; y < H; y++) png_read_row(r, &out[y * W * 3], nullptr);
  png_read_end(r, nullptr);
  png_destroy_read_struct(&r, &ri, nullptr);
  auto t2 = clk::now();

  auto ms = [](auto a, auto b) { return std::chrono::duration<double, std::milli>(b - a).count(); };
  std::string s = "libpng " + std::string(png_get_libpng_ver(nullptr));
  std::printf("%s | png %zu bytes | encode %.0f ms | decode %.0f ms | %s\n", s.c_str(), png.size(),
              ms(t0, t1), ms(t1, t2), out == img ? "pixels OK" : "pixels MISMATCH");
  return out == img ? 0 : 1;
}
