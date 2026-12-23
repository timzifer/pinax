# Programs for TestApps, in fixed versions.
FROM golang:1.27.5-trixie AS build
ENV CGO_ENABLED=0 GOBIN=/out GOFLAGS=-trimpath
RUN mkdir /out
RUN go install github.com/yorukot/superfile@v1.6.1
RUN go install github.com/noahgorstein/jqp@v0.9.0
RUN go install github.com/antonmedv/fx@v0.0.0-20261206192439-7621f0f210f0
RUN go install github.com/charmbracelet/glow/v2@v2.1.3
RUN go install github.com/charmbracelet/gum@v0.17.1
RUN go install github.com/jesseduffield/lazygit@v0.68.0
RUN go install github.com/dundee/gdu/v5/cmd/gdu@v5.39.0
RUN go install github.com/junegunn/fzf@v0.76.0
RUN git clone -q --depth 1 --branch v2.4.1 https://github.com/charmbracelet/bubbletea /src
RUN cd /src/examples && for e in canvas clickable list-default split-editors table table-resize tabs textarea views; do \
    go build -o /out/tea-$e ./$e || exit 1; done

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends git less && rm -rf /var/lib/apt/lists/*
COPY --from=build /out /usr/local/bin
COPY setup.sh /setup.sh
# TestApps copies the files to a tmpfs at work, since some programs show what
# depends on the file system.
RUN useradd -m -u 1000 tester && su tester -c "sh /setup.sh && mv ~/work ~/files && mkdir ~/work" && rm /setup.sh
USER tester
ENV TERM=xterm-256color COLORTERM=truecolor LANG=C.UTF-8 EDITOR=true
WORKDIR /home/tester/work
