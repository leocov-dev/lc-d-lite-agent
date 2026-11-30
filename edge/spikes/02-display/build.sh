#!/bin/sh
# Build the display/PNG spike binary (ARMv6, Zero W) into ./out with the
# Spike 8 toolchain image, and generate the PNG test corpus.
# libpng and zlib are linked statically (the prod image has no libpng);
# Debian's static zlib is not PIC, hence -no-pie.
set -eu
cd "$(dirname "$0")"
mkdir -p out
docker image inspect lcdcr-armv6-toolchain >/dev/null 2>&1 || ../08-toolchain/build.sh
docker run --rm -v "$PWD":/src lcdcr-armv6-toolchain sh -euc '
  clang++ --target=arm-linux-gnueabihf --sysroot=$SYSROOT -fuse-ld=lld \
    -march=armv6kz -mfpu=vfp -mfloat-abi=hard -marm -O2 -fno-pie -no-pie \
    -I$SYSROOT/usr/include/libdrm -I$SYSROOT/usr/include/arm-linux-gnueabihf \
    -o out/disp disp.cpp \
    -Wl,-Bstatic -lpng16 -lz -Wl,-Bdynamic -ldrm -lcrypto
  echo "== out/disp ($(stat -c %s out/disp) bytes)"
  arm-linux-gnueabihf-readelf -d out/disp | grep NEEDED
'
python3 make_corpus.py out/corpus
ls -l out/corpus
