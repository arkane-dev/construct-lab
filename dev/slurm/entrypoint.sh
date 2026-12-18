#!/bin/bash
# Start munge, then the daemon for this container's role.
set -e
install -d -o munge -g munge -m 755 /run/munge
su -s /bin/sh munge -c /usr/sbin/munged
wait_for() { until (echo > "/dev/tcp/$1/$2") 2>/dev/null; do sleep 1; done; }
case "$1" in
  slurmdbd)
    wait_for mysql 3306
    exec su -s /bin/sh slurm -c "/usr/sbin/slurmdbd -D" ;;
  slurmctld)
    wait_for slurmdbd 6819
    # Register the cluster and the test user in accounting. Safe to repeat.
    sacctmgr -i add cluster rcdev >/dev/null 2>&1 || true
    sacctmgr -i add account research cluster=rcdev >/dev/null 2>&1 || true
    sacctmgr -i add user researcher account=research >/dev/null 2>&1 || true
    exec su -s /bin/sh slurm -c "/usr/sbin/slurmctld -D" ;;
  slurmd)
    wait_for slurmctld 6817
    exec /usr/sbin/slurmd -D -N "$(hostname)" ;;
  login)
    # The key comes from cluster.sh. Copy it so ownership and mode are right.
    install -d -o researcher -g researcher -m 700 /home/researcher/.ssh
    install -o researcher -g researcher -m 600 /keys/id_ed25519.pub /home/researcher/.ssh/authorized_keys
    # The host key lives in .keys/, so it stays the same when the cluster is rebuilt.
    install -m 600 /keys/ssh_host_ed25519_key /etc/ssh/ssh_host_ed25519_key
    install -m 644 /keys/ssh_host_ed25519_key.pub /etc/ssh/ssh_host_ed25519_key.pub
    exec /usr/sbin/sshd -D -e -h /etc/ssh/ssh_host_ed25519_key ;;
  *) exec "$@" ;;
esac
