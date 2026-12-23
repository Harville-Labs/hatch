failed=0
pass() { echo "ok   $1"; }
fail() {
  echo "FAIL $1" >&2
  failed=1
}
expect_ok() {
  name=$1
  shift
  if out=$("$@" 2>&1); then pass "$name"; else fail "$name: $out"; fi
}
