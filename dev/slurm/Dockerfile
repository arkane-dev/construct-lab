# One image for every role in the test cluster. The entrypoint picks the role.
FROM debian:trixie-slim
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends \
      slurm-wlm slurmdbd munge openssh-server python3 python3-venv \
      ca-certificates curl git rsync less \
 && rm -rf /var/lib/apt/lists/*
# uv, as many clusters' users install it, so jobs can make their environments.
COPY --from=ghcr.io/astral-sh/uv:latest /uv /usr/local/bin/uv
# Every container shares this munge key because they share the image.
RUN /usr/sbin/mungekey --create --force \
 && chown munge:munge /etc/munge/munge.key && chmod 400 /etc/munge/munge.key
# The test user. Same uid on every node, home on a shared volume.
RUN useradd -m -u 2000 -s /bin/bash researcher
RUN mkdir -p /var/spool/slurmctld /var/spool/slurmd /var/log/slurm /run/sshd \
 && chown -R slurm:slurm /var/spool/slurmctld /var/spool/slurmd /var/log/slurm
COPY slurm.conf slurmdbd.conf cgroup.conf /etc/slurm/
RUN chown slurm:slurm /etc/slurm/slurmdbd.conf && chmod 600 /etc/slurm/slurmdbd.conf
COPY entrypoint.sh /usr/local/bin/entrypoint.sh
ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
