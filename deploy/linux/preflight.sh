#!/usr/bin/env bash
# Read-only inventory. Does not install, start, stop or reconfigure anything.
set -euo pipefail
printf 'Architecture: '; uname -m
printf '\nOS:\n'; grep -E '^(NAME|VERSION_ID)=' /etc/os-release
printf '\nCPU cores: '; getconf _NPROCESSORS_ONLN
printf '\nMemory:\n'; free -h
printf '\nFilesystem:\n'; df -h /
printf '\nSystemd:\n'; systemctl --version | head -n 1 || true
printf '\nExisting Dropshipper units:\n'
systemctl list-unit-files 'dropshipper*.service' --no-pager || true
printf '\nListening TCP ports:\n'
ss -H -ltn | awk '{print $4}' | sort -u
printf '\nExisting paths (metadata only):\n'
for target in /opt/dropshipper /var/lib/dropshipper /etc/dropshipper /opt/dropshipper-staging /var/lib/dropshipper-staging; do
    if [[ -e "$target" || -L "$target" ]]; then
        stat -c '%A %U:%G %n' "$target"
    else
        printf 'Absent: %s\n' "$target"
    fi
done
