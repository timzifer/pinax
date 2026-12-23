FROM debian:trixie-slim AS build
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl xz-utils git gcc libc6-dev
ARG ZIG=0.17.0
RUN curl -fsSL https://ziglang.org/download/$ZIG/zig-$(uname -m)-linux-$ZIG.tar.xz | tar -xJ -C /opt && ln -s /opt/zig-*/zig /usr/local/bin/zig
RUN git clone -q --depth 1 -b v1.4.0 https://github.com/ghostty-org/ghostty /src
WORKDIR /src
# Not for the processor that builds it: CI runs the image on other ones.
RUN zig build -Dcpu=baseline -Demit-lib-vt=true -Doptimize=ReleaseSafe --prefix /out
COPY driver.c /driver.c
RUN gcc -O2 -Wall -o /driver /driver.c -I/out/include /out/lib/libghostty-vt.a -lm -lpthread

FROM debian:trixie-slim
COPY --from=build /driver /driver
ENTRYPOINT ["/driver"]
