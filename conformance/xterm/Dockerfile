# A real xterm on a virtual display, to look up what it does. See probe.py.
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends xterm xvfb python3 locales \
 && sed -i 's/# en_US.UTF-8/en_US.UTF-8/' /etc/locale.gen && locale-gen
ENV LANG=en_US.UTF-8
COPY run.sh probe.py cases.json /
ENTRYPOINT ["sh", "/run.sh"]
