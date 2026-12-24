#!/bin/sh
set -eu

if [ $# -ne 1 ]; then
  echo "usage: $0 <namespace>" >&2
  exit 2
fi
namespace=$1

for object in secret/hatch-egress-ca configmap/hatch-egress-ca; do
  if kubectl -n "$namespace" get "$object" >/dev/null 2>&1; then
    echo "error: $object already exists in $namespace. Delete both hatch-egress-ca objects first to replace the CA; workspaces trust the new one after a restart." >&2
    exit 1
  fi
done

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
umask 077

openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 3650 \
  -subj "/CN=hatch egress proxy ($namespace)" -addext "keyUsage=critical,keyCertSign,cRLSign" \
  -keyout "$work/tls.key" -out "$work/tls.crt" 2>/dev/null

kubectl -n "$namespace" create secret tls hatch-egress-ca --cert="$work/tls.crt" --key="$work/tls.key"
kubectl -n "$namespace" create configmap hatch-egress-ca --from-file=ca.crt="$work/tls.crt"
