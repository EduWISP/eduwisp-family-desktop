#!/bin/bash
# Prova dal vivo del filtro web su Linux, senza toccare il computer: spazio di rete e di file a
# parte (unshare), /etc in memoria, DNS finto su un'interfaccia fittizia. Serve root e nft.
set -euo pipefail
cd "$(dirname "$0")/.."
go test -c -o /tmp/eduwisp-prova-filtro.test .
exec unshare --net --mount --propagation private bash -c '
set -euo pipefail
ip link set lo up
ip link add finta type dummy && ip addr add 10.99.0.1/24 dev finta && ip link set finta up
copia=$(mktemp -d)
cp -a /etc/passwd /etc/group /etc/nsswitch.conf /etc/hosts "$copia"/
mount -t tmpfs none /etc
cp -a "$copia"/* /etc/
echo "nameserver 10.99.0.1" > /etc/resolv.conf
mkdir -p /run/systemd/resolve && mount -t tmpfs none /run/systemd/resolve
mount -t tmpfs none /var/lib
EDUWISP_PROVA_DAL_VIVO=10.99.0.1 /tmp/eduwisp-prova-filtro.test -test.run TestLinuxDalVivo -test.v
'
