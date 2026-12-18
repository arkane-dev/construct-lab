# Test Slurm cluster

A small Slurm 24.11 cluster in Docker, for testing the compute backend without a real cluster.

| Container | Role |
|---|---|
| `slurmctld` | controller |
| `slurmdbd` + `mysql` | accounting, so `sacct` works |
| `c1`, `c2` | compute nodes, 4 CPUs and 4000 MB each as Slurm sees them |
| `login` | SSH on `127.0.0.1:2222`, user `researcher` |

`/home` is one volume shared by the login and compute nodes, like NFS on a real cluster. A job's output is readable from the login node as soon as it's written.

## Use

```sh
./cluster.sh up       # build, start, wait for idle nodes
./cluster.sh ssh      # shell on the login node
./cluster.sh ssh 'sbatch --wrap "hostname"'
./cluster.sh status   # sinfo and squeue
./cluster.sh logs c1  # last 50 log lines of one container
./cluster.sh down     # stop, keep home and accounting
./cluster.sh reset    # stop and delete both volumes
```

`up` makes an SSH key in `.keys/` (not committed). Connect from anything else with:

```sh
ssh -i dev/slurm/.keys/id_ed25519 -p 2222 researcher@127.0.0.1
```

## Limits

- Cgroups are off: containers have no systemd. Slurm doesn't enforce `--mem` or CPU binding. Jobs see all the host's CPUs.
- Every container shares one munge key, baked into the image. Test use only.
- No GPUs. Use `--gres` only against a real cluster.
- Python is Debian's 3.13 on every node. uv is in `/usr/local/bin`, so launches get the Python version of the project's `.venv`. `uv` downloads it, so the containers need internet access.
