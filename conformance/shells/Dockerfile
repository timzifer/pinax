# Shells behind a PTY whose bytes go through the pipes of the container.
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends fish zsh python3-minimal libpython3-stdlib less locales \
 && sed -i 's/# en_US.UTF-8/en_US.UTF-8/' /etc/locale.gen && locale-gen
ENV LANG=en_US.UTF-8 TERM=xterm-256color HOME=/root
COPY bashrc /root/.bashrc
COPY zshrc /root/.zshrc
COPY relay.py /relay.py
WORKDIR /root
ENTRYPOINT ["python3", "/relay.py"]
