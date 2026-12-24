tools_container=hatch-tools-smoke-$$
tools_port=${HATCH_SMOKE_TOOLS_PORT:-8230}

tools_client() {
  ssh -F /dev/null -p "$tools_port" -o BatchMode=yes -o ConnectTimeout=5 -o IdentitiesOnly=yes -o StrictHostKeyChecking=yes \
    -o UserKnownHostsFile="$work/tools_known_hosts" -i "$work/upstream_key" hatch@127.0.0.1 "$@"
}

prove_tools() {
  mkdir -p "$work/tools"
  docker run --rm -u 0 -v "$work:/w" --entrypoint chown "$image" 1000:1000 /w/tools
  docker run -d --name "$tools_container" -p "127.0.0.1:$tools_port:2222" -v "$work/tools:/home/hatch" \
    -v "$work/sshd:/etc/hatch/sshd:ro" -v "$work/upstream:/etc/hatch/upstream:ro" \
    -e HATCH_REMOTE_CONTROL='codex opencode' "$image" >/dev/null
  for _ in $(seq 20); do
    if docker exec "$tools_container" test -s "$host_key.pub" 2>/dev/null; then break; fi
    sleep 1
  done
  printf '[127.0.0.1]:%s %s\n' "$tools_port" "$(docker exec "$tools_container" cat "$host_key.pub")" >"$work/tools_known_hosts"
  for _ in $(seq 10); do
    if tools_client true 2>/dev/null; then break; fi
    sleep 1
  done

  for cli in codex opencode; do
    expect_ok "the image's $cli runs as uid 1000 with an empty home volume" tools_client \
      "test \$(id -u) = 1000 && test \$(command -v $cli) = /usr/local/bin/$cli && $cli --version"
    expect_ok "Remote Control uses the image's $cli and installs none" sh -c "for _ in \$(seq 30); do
      docker exec $tools_container grep -qx waiting-login /home/hatch/.local/state/hatch/remote-control-$cli.state 2>/dev/null &&
        ! docker exec $tools_container grep -q installing /home/hatch/.local/state/hatch/remote-control-$cli.log && exit; sleep 1; done; exit 1"
  done
  expect_ok "the image ships no CLI whose license forbids redistributing it" tools_client \
    'for cli in claude t3 agy; do ! command -v $cli || exit 1; done'
  expect_ok "the image carries the licenses of what it redistributes" tools_client \
    'cd /usr/local/lib/hatch-clis/licenses && test -s codex-LICENSE && test -s codex-NOTICE && test -s opencode-LICENSE && test -s bun-LICENSE.md'

  expect_ok "C and C++ compile and run" tools_client 'mkdir -p ~/c && cd ~/c &&
    printf "#include <stdio.h>\nint main(void) { puts(\"hello\"); }\n" >c.c && cc -o c c.c && test "$(./c)" = hello &&
    printf "#include <iostream>\nint main() { std::cout << \"hello\"; }\n" >cc.cc && c++ -o cc cc.cc && test "$(./cc)" = hello &&
    pkg-config --exists openssl'
  expect_ok "Go builds a program and go install puts it on PATH" tools_client 'mkdir -p ~/smoke-go && cd ~/smoke-go && go mod init example.com/smoke-go &&
    printf "package main\n\n// int seven(void) { return 7; }\nimport \"C\"\nimport \"fmt\"\n\nfunc main() { fmt.Println(C.seven()) }\n" >main.go &&
    go vet . && test "$(go run .)" = 7 && go install . && cd && test "$(command -v smoke-go)" = ~/go/bin/smoke-go && test "$(smoke-go)" = 7'
  expect_ok "Rust builds a program and cargo install puts it on PATH" tools_client 'cd && cargo new --quiet smoke-rust && cd smoke-rust &&
    cargo fmt --check && cargo clippy --quiet -- -D warnings && test "$(cargo run --quiet)" = "Hello, world!" && cargo install --quiet --path . &&
    cd && test "$(command -v smoke-rust)" = ~/.cargo/bin/smoke-rust && smoke-rust'
  expect_ok "Java compiles and runs, and Maven starts" tools_client 'mkdir -p ~/java && cd ~/java &&
    printf "class Smoke { public static void main(String[] a) { System.out.println(\"hello\"); } }\n" >Smoke.java &&
    javac Smoke.java && test "$(java Smoke)" = hello && mvn --version'
  expect_ok "Ruby runs, and gem install puts a gem's command on PATH" tools_client 'mkdir -p ~/ruby/bin && cd ~/ruby &&
    printf "#!/usr/bin/env ruby\nputs %%q(hello)\n" >bin/smoke-gem && chmod +x bin/smoke-gem &&
    printf "Gem::Specification.new { |s| s.name = %%q(smoke-gem); s.version = %%q(1.0); s.summary = %%q(smoke); s.authors = [%%q(smoke)]; s.files = [%%q(bin/smoke-gem)]; s.executables = [%%q(smoke-gem)] }\n" >smoke-gem.gemspec &&
    gem build smoke-gem.gemspec && gem install --local smoke-gem-1.0.gem &&
    cd && test "$(command -v smoke-gem)" = ~/.local/bin/smoke-gem && test "$(smoke-gem)" = hello && bundle --version'
  expect_ok "PHP runs with the extensions Composer packages ask for, and Composer starts" tools_client \
    'test "$(php -r "echo mb_strtoupper(\"hello\");")" = HELLO && php -r "exit(extension_loaded(\"curl\") && extension_loaded(\"dom\") && extension_loaded(\"zip\") ? 0 : 1);" && composer --version'
  expect_ok "Python runs in a uv environment" tools_client 'cd && uv venv --quiet smoke-venv && test "$(smoke-venv/bin/python -c "print(\"hello\")")" = hello'
  for install in 'npm install -g:.local/bin' 'pnpm add -g:.local/share/pnpm/bin' 'bun install -g:.bun/bin'; do
    dir=${install#*:} install=${install%:*}
    name=smoke-${install%% *}
    expect_ok "$install puts a package's command on PATH" tools_client "mkdir -p ~/$name && cd ~/$name &&
      printf '{\"name\":\"$name\",\"version\":\"1.0.0\",\"bin\":\"cli.js\"}' >package.json && printf '#!/usr/bin/env node\nconsole.log(\"hello\")\n' >cli.js &&
      $install ~/$name && cd && test \"\$(command -v $name)\" = ~/$dir/$name && test \"\$($name)\" = hello"
  done
  expect_ok "bun runs TypeScript" tools_client 'echo "const s: string = \"hello\"; console.log(s)" >~/smoke.ts && test "$(bun run ~/smoke.ts)" = hello'
  expect_ok "a login shell finds what each language installed" tools_client \
    "bash -lc 'smoke-go && smoke-rust && smoke-gem && smoke-npm && smoke-pnpm && smoke-bun'"

  tools_client 'printf "#!/bin/sh\necho mine\n" >~/.local/bin/codex && chmod +x ~/.local/bin/codex'
  expect_ok "a CLI the user installed in ~/.local/bin wins over the image's" tools_client 'test "$(codex --version)" = mine'
  expect_ok "it wins in a login shell too" tools_client "bash -lc 'test \"\$(codex --version)\" = mine'"
}
