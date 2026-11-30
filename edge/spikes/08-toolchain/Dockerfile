# Cross toolchain for Raspberry Pi OS (Raspbian) trixie armhf, ARMv6 hard-float.
# Runs natively on arm64/amd64 hosts. No qemu: the sysroot is only unpacked.
FROM debian:trixie
RUN apt-get update && apt-get install -y --no-install-recommends \
      clang lld llvm mmdebstrap ca-certificates file binutils-arm-linux-gnueabihf golang-go \
    && rm -rf /var/lib/apt/lists/*
# Archive keys copied from the device (/usr/share/keyrings). The Raspbian key's
# self-signature uses SHA-1, which sqv rejects since 2026-02-01; use gpgv like
# the device does. Signatures are still verified.
COPY keys/ /keys/
RUN apt-get update && apt-get install -y --no-install-recommends gpgv \
    && (dpkg -r --force-depends sqv || true) && rm -rf /var/lib/apt/lists/*
# Sysroot: same sources as the device (glibc 2.41, libstdc++ from GCC 14).
RUN mmdebstrap --mode=root --variant=extract --arch=armhf \
      --include=libc6-dev,libgcc-14-dev,libstdc++-14-dev,libpng-dev,zlib1g-dev,libcurl4-openssl-dev,libssl-dev,libdrm-dev,libmosquitto-dev \
      trixie /sysroot \
      "deb [signed-by=/keys/raspbian.gpg] http://raspbian.raspberrypi.com/raspbian trixie main" \
      "deb [signed-by=/keys/raspberrypi.pgp] http://archive.raspberrypi.com/debian trixie main" \
    && rm -rf /sysroot/usr/share/doc /sysroot/usr/share/man /sysroot/var/cache/apt \
    && for d in lib bin sbin; do [ -e /sysroot/$d ] || ln -s usr/$d /sysroot/$d; done
COPY toolchain.cmake /opt/toolchain.cmake
ENV SYSROOT=/sysroot
WORKDIR /src
