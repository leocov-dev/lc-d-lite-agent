#!/bin/sh
# Build the toolchain image and the spike binaries into ./out.
set -eu
cd "$(dirname "$0")"
docker build -t lcdcr-armv6-toolchain .
mkdir -p out
docker run --rm -v "$PWD":/src lcdcr-armv6-toolchain sh -euc '
  clang++ --target=arm-linux-gnueabihf --sysroot=$SYSROOT -fuse-ld=lld \
    -march=armv6kz -mfpu=vfp -mfloat-abi=hard -marm -O2 \
    -o out/hello_png hello_png.cpp -lpng16
  CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 go build -trimpath -ldflags="-s -w" -o out/hello_go hello.go
  for b in out/hello_png out/hello_go; do
    echo "== $b ($(stat -c %s $b) bytes)"; file -b $b
    arm-linux-gnueabihf-readelf -A $b | grep -E "Tag_CPU_arch:|Tag_FP_arch:|Tag_THUMB_ISA_use" || true
  done
  echo "== needed libs (hello_png)"; arm-linux-gnueabihf-readelf -d out/hello_png | grep NEEDED
  echo "== max GLIBC symbol version"; arm-linux-gnueabihf-objdump -T out/hello_png | grep -o "GLIBC_[0-9.]*" | sort -uV | tail -1
'
