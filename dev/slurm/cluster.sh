#!/bin/bash
# Run the test Slurm cluster. Usage: cluster.sh up|down|reset|ssh|status|logs
set -e
cd "$(dirname "$0")"
key=.keys/id_ed25519
ssh_opts=(-i "$key" -p 2222 -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o LogLevel=ERROR)
case "${1:-}" in
  up)
    mkdir -p .keys
    [ -f "$key" ] || ssh-keygen -q -t ed25519 -N '' -C rc-slurm -f "$key"
    [ -f .keys/ssh_host_ed25519_key ] || ssh-keygen -q -t ed25519 -N '' -C rc-slurm-host -f .keys/ssh_host_ed25519_key
    docker compose up -d --build
    echo "Waiting for the nodes..."
    for _ in $(seq 60); do
      docker compose exec -T slurmctld sinfo -h -o '%T' 2>/dev/null | grep -q idle && break
      sleep 2
    done
    docker compose exec -T slurmctld sinfo
    echo "Login: ssh -i $PWD/$key -p 2222 researcher@127.0.0.1" ;;
  down) docker compose down ;;
  reset) docker compose down -v ;;
  ssh) shift; exec ssh "${ssh_opts[@]}" researcher@127.0.0.1 "$@" ;;
  status) docker compose exec -T slurmctld sinfo; docker compose exec -T slurmctld squeue ;;
  logs) docker compose logs --tail=50 "${2:-slurmctld}" ;;
  *) echo "usage: $0 up|down|reset|ssh|status|logs [service]"; exit 1 ;;
esac
