# Records programs in a terminal of 80x24. Usage: see record.py.
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends vim htop less tmux vttest mc libcom-err2 nano python3 ncurses-bin locales \
 && sed -i 's/# en_US.UTF-8/en_US.UTF-8/' /etc/locale.gen && locale-gen
ENV LANG=en_US.UTF-8 TERM=xterm-256color COLORTERM=truecolor HOME=/root
WORKDIR /work
COPY record.py /record.py
COPY sample.txt /work/sample.txt
ENTRYPOINT ["python3", "/record.py"]
