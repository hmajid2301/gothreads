#!/usr/bin/env bash
# Prints how many e2e tests to run at once: four for every three CPUs the job's cgroup allows, at most eight.
set -u

quota=max
if [ -r /sys/fs/cgroup/cpu.max ]; then
	read -r quota period </sys/fs/cgroup/cpu.max
fi

if [ "$quota" = max ]; then
	cpus=$(nproc)
else
	cpus=$(((quota + period - 1) / period))
fi

parallel=$((cpus * 4 / 3))
[ "$parallel" -ge 1 ] || parallel=1
[ "$parallel" -le 8 ] || parallel=8
echo "$parallel"
