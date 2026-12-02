# Eliminating wrapper scripts

Every repository grows a `scripts/` directory. Most of the files in it exist for one reason: a shell needs four lines of ceremony before it will run one command, and bash has no built-in idea of a named step with a description.

Drun has both. The conversions below come from real repositories that each carried a handful of thin wrappers, and each one removes a file rather than adding an abstraction.

## The rule

A script keeps its place when it:

- runs past roughly 100 lines,
- supervises a process (starts it, watches it, restarts it, forwards signals to it), or
- needs a programming language: parsing, data structures, algorithms, or branching that is not a command.

Move it into a task when it:

- runs one command, or a short fixed sequence of them,
- reads a value out of a command's output and hands it to the next command, or
- runs the same command once per name, directory, or line of output.

The one-question test: delete the shell code and read what is left. If it is a list of commands you could have typed, it is a task. If it is logic, it is a program.

Four things used to push a borderline script into "keep it": setting file permissions, making a symlink, looping over command output, and running one command as root. Drun covers all four now, so the borderline has moved. The reference pages for [built-in actions](../reference/language/built-in-actions.md), [types and control flow](../reference/language/types-and-control-flow.md), and [syntax](../reference/language/syntax.md) are the authority for the statements used here.

## 1. The single-exec wrapper

IdeaClanker kept `scripts/lint.sh` and `scripts/test.sh`. Each one `cd`s to the repository root, guards against a missing virtualenv, and then `exec`s a single command.

```sh
#!/usr/bin/env bash
# scripts/lint.sh
set -euo pipefail
cd "$(dirname "$0")/.."
[ -d .venv ] || { echo "run scripts/bootstrap.sh first" >&2; exit 1; }
exec .venv/bin/ruff check --fix .
```

```sh
#!/usr/bin/env bash
# scripts/test.sh
set -euo pipefail
cd "$(dirname "$0")/.."
exec .venv/bin/pytest -q
```

Nine lines of shell, and both scripts need a `chmod +x` and a README mention. The Drun version is two tasks:

```drun
task "lint" means "Fix and check Python style":
  run ".venv/bin/ruff check --fix ."

task "test" means "Run the test suite":
  run ".venv/bin/pytest -q"
```

Two tasks replace nine lines of shell. Nothing in the shell survives the move: `set -euo pipefail` is the default (a nonzero exit fails the task), and `cd "$(dirname "$0")/.."` becomes `use workdir` if the spec is ever run from elsewhere. The `.venv` guard goes away too, at the cost of reading the shell's own "no such file" error when someone skips the bootstrap step.

## 2. The computed build value

CodeExtract's `scripts/build.sh` stamps three values into the binary. The script reads each one into a variable, assembles an `-ldflags` string, and then runs `go build`.

```sh
#!/usr/bin/env bash
# scripts/build.sh
set -euo pipefail

version=$(git describe --tags --always --dirty)
commit=$(git rev-parse --short HEAD)
built_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
ldflags="-X main.version=$version -X main.commit=$commit -X main.builtAt=$built_at"

mkdir -p bin
go build -ldflags "$ldflags" -o bin/codeextract ./cmd/codeextract
```

The same task, using `capture` for the values and interpolation for the assembly:

```drun
task "build" means "Stamp version, commit, and build time into the binary":
  capture from shell "git describe --tags --always --dirty" as $version
  capture from shell "git rev-parse --short HEAD" as $commit
  capture from shell "date -u +%Y-%m-%dT%H:%M:%SZ" as $built_at
  let $ldflags = "-X main.version={$version} -X main.commit={$commit} -X main.builtAt={$built_at}"

  create directory "bin"
  run "go build -ldflags '{$ldflags}' -o bin/codeextract ./cmd/codeextract"
```

Six statements replace ten lines, and the shape of the script is gone. `capture` trims the trailing newline that every command prints, so `$version` drops into a linker flag without a `$(...)` subshell and without the quoting hazard that comes with it. A dry run still reads the three values, since they are local and cheap, and then prints the `go build` it would run, so the assembled flags are visible before anything is built.

## 3. The command-output loop

geoinfo's workspace wrappers all look the same: list the directories under `workspaces/`, run one tool inside each, and remember whether any of them failed.

```sh
#!/usr/bin/env bash
# scripts/fmt-workspaces.sh
set -euo pipefail

status=0
for dir in workspaces/*/; do
  printf '== %s ==\n' "$dir"
  if ! ( cd "$dir" && terraform fmt -check -recursive ); then
    status=1
  fi
done
exit "$status"
```

```drun
task "fmt" means "Check Terraform formatting in every workspace":
  capture from shell "ls -d workspaces/*/" as list $workspaces

  for each $workspace in $workspaces:
    info "Checking {$workspace}"
    run "terraform fmt -check -recursive '{$workspace}'"
```

Eleven lines of shell become four statements. `as list` stores one element per output line, so the loop has no word-splitting to reason about and a directory name with a space in it arrives as one element, which the quoted interpolation keeps in one piece.

The directory is named on the command line here, which is the shape `terraform fmt` wants anyway. A tool that only reads the process working directory gets `cd '{$workspace}' && <command>` inside the `run`, or a task of its own with `use workdir`. That statement applies to the whole task, so it cannot move between directories inside one loop.

The one behaviour that changes is failure reporting: the script checked every workspace and exited at the end, while this task stops at the first unformatted one. For a formatter check that is usually what you want, because the first failure is the one to fix. When you need the full list, wrap the `run` in `try:` and `catch:` and warn from the catch block; the pattern is in [types and control flow](../reference/language/types-and-control-flow.md).

## 4. The installer script

The last wrapper that usually survives is the installer: build or download an artifact, put it on `PATH`, drop a service unit beside it, and start the service. It survives because half of it needs root, and running the whole script under `sudo` is the quick answer.

The quick answer is the expensive one. A build run as root leaves root-owned objects in `.git`, `target/`, or `node_modules/`, and the next unprivileged build fails on permissions the script itself created. Drun makes the split explicit: a clause on the commands that need it, and nothing else changes.

```sh
#!/usr/bin/env bash
# scripts/install.sh
set -euo pipefail

go build -o /tmp/example ./cmd/example
sudo install -m 0755 /tmp/example /usr/local/bin/example
sudo install -Dm 0644 deploy/example.service /usr/local/share/example/example.service
sudo systemctl daemon-reload
sudo systemctl enable --now example
```

```drun
task "install" means "Build, install, and start the example daemon":
  create temp dir as $scratch

  # Compiles into a scratch directory owned by the invoking user
  run "go build -o '{scratch}/example' ./cmd/example"

  # Each system write is one elevated command, in the order the installer needs
  run "install -m 0755 '{scratch}/example' /usr/local/bin/example" attached with sudo
  run "install -Dm 0644 deploy/example.service /usr/local/share/example/example.service" attached with sudo
  run "systemctl daemon-reload" attached with sudo
  run "systemctl enable --now example" attached with sudo
```

Five shell lines become six statements, and the file that made the script necessary — the build that must not run as root — is now visibly unprivileged. `attached` is what lets sudo prompt on the terminal the task already owns; sudo caches the credential for a few minutes, so one prompt usually covers the sequence. The scratch directory is deleted when the run ends, after the install has copied out of it.

### What escalates and what does not

Escalate the command that writes to a system location, and leave the rest as an unprivileged `run` or a file action:

| Step | Runs as |
| --- | --- |
| Compile the binary, bundle the assets, run the test suite | invoking user |
| Assemble a staging tree under a scratch directory | invoking user |
| Copy the binary into `/usr/local/bin` or another system prefix | root, one `run ... with sudo` |
| Install unit files, default config, shell completions | root, one `run ... with sudo` each |
| `systemctl daemon-reload`, `enable`, `restart` | root, one `run ... with sudo` each |
| `apt-get`, `dnf`, `brew`, or another package manager | root, one `run ... with sudo` each |
| Write files in the repository, the user's home, or a temp dir | invoking user, `write ... with mode "0644"` |
| Publish a symlink inside a user-writable directory | invoking user, `create symlink "<target>" at "<link>"` |

Filesystem actions count as the invoking user, so a symlink in a root-owned `bin` directory is the one file step that goes through a shell:

```drun
# /usr/local/bin is not writable by you, so this is an elevated command
run "ln -sfn /opt/example/current/example /usr/local/bin/example" attached with sudo
```

Everything Drun creates for itself — the scratch directory, logs, files written by `write`, links made by `create symlink` — belongs to the user who started the run. That is the property worth protecting: escalate the copy, never the build.

### In CI, and anywhere without a terminal

A CI runner has no terminal for sudo to prompt on. Leave `attached` off there, so Drun runs `sudo -n`, and grant a `NOPASSWD` rule for the exact commands instead of making the pipeline interactive:

```
# /etc/sudoers.d/example-ci
runner ALL=(root) NOPASSWD: /usr/bin/install, /usr/bin/systemctl
```

A rule like that is a capability, not a safety net: `install` can place any file anywhere, so scope the entry to the paths and subcommands the task names wherever your sudoers syntax allows it.

```drun
task "install-ci" means "Install without a terminal, using passwordless sudo":
  create temp dir as $scratch
  run "go build -o '{scratch}/example' ./cmd/example"
  run "install -m 0755 '{scratch}/example' /usr/local/bin/example" with sudo
```

Without that rule the task stops immediately rather than hanging on a prompt it cannot answer, and the message names both remedies: add `attached` so sudo can prompt, or grant the `NOPASSWD` rule. Neither mode changes who owns the output of the build, which is the point of keeping escalation per command.

The `sudo` clause, its two modes, and the exit-code behaviour are documented under [escalating a single command with sudo](../reference/language/built-in-actions.md#escalating-a-single-command-with-sudo).

## What stays a script

The four families above are the easy ones. These are not, and moving them into a spec costs more than it saves.

### Past about 100 lines

A spec that long has stopped describing a step and started being a program. Keep the program in a file with tests, and give it a task that calls it:

```drun
task "release" means "Cut and publish a release":
  run "scripts/release.sh" timeout "20m"
```

The `timeout` is the part worth adding on the way in. A release script that hangs on a network call used to hang forever.

### Process supervision

Starting a daemon, waiting for its socket, tailing logs, and restarting it on crash is a loop over process state. Drun runs commands to completion; it does not own a process group across steps. Keep that in a supervisor, whether that is `systemd`, `docker compose`, or a shell script written for the job.

Long-running local services belong in the [orchestration specification](../reference/orchestration.md), which is designed for start, health check, and shutdown rather than one-shot commands.

### A programming language

JSON reshaping, graph walks, retry with exponential backoff, or anything that needs a data structure that is not a flat list: write it in a language with a test framework. A spec is checked by running it, which is a poor substitute for a unit test when the logic has branches.

## Migration checklist

1. Convert one script at a time, and keep the rest working while you do.
2. Run the task with `--dry-run` and compare it against the script's output before deleting anything.
3. Add `timeout` to every command that talks to a network, a registry, or a package manager.
4. Replace `cd` and `mkdir -p` plumbing with `use workdir`, `create temp dir`, and `create directory`.
5. Point CI at the task, not the script, in the same commit that deletes the script. A wrapper that lingers is a second source of truth.
6. If the script wrote files with shared permissions or published a symlink, say so in the task: `write ... with mode "0644"` and `create symlink "<target>" at "<link>"` make the intent visible where a bare `chmod` did not.
7. If the script expected to run under `sudo`, move the privilege into the task instead: put `with sudo` on the commands that install, and leave the build, the tests, and every file you own unprivileged.
