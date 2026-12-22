# Runs esctest2 and vttest with pinax as the terminal. Build it from the root of
# the repository.
FROM golang:1.27-trixie AS build
WORKDIR /src
COPY go.mod ./
COPY parse parse
COPY policy policy
COPY screen screen
COPY uni uni
COPY conformance conformance
RUN cd conformance && CGO_ENABLED=0 go build -o /ptyhost ./cmd/ptyhost

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends python3 git ca-certificates vttest
RUN git clone -q https://github.com/ThomasDickey/esctest2 /esctest2 \
 && git -C /esctest2 checkout -q 82893b9fcf97cedc5c856d70dc2fbfde8a3bc6bb
COPY --from=build /ptyhost /ptyhost
WORKDIR /esctest2/esctest
