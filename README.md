# gosh

[![CI](https://github.com/JacobPotter/gosh/actions/workflows/ci.yml/badge.svg)](https://github.com/JacobPotter/gosh/actions/workflows/ci.yml)

A small Unix-style shell written in Go. It has an interactive prompt with line editing, bash-style quoting and variable expansion, pipelines, I/O redirection, background jobs, and programmable tab completion.

## Features

- **Built-in commands:** `echo`, `exit`, `type`, `pwd`, `cd` (with `~` expansion), `jobs`, `complete`, `declare`, and `history`.
- **External commands** resolved from the directories in `PATH`.
- **Quoting and escapes:** single quotes, double quotes, and backslash escapes, following bash rules.
- **Shell variables:** set with `declare name=value`, print with `declare -p name`, and expand as `$name` or `${name}` (not inside single quotes).
- **Pipelines:** chain any mix of built-ins and external commands with `|`. Each built-in stage runs in its own subshell, like in bash.
- **Redirection:** standard output and standard error with `>`, `1>`, `2>`, `>>`, `1>>`, and `2>>`.
- **Background jobs:** a trailing `&` runs a command in the background. `jobs` lists running jobs, and finished jobs are reported before the next prompt.
- **Tab completion:** built-ins and `PATH` executables at command position; files and directories (including `~`, hidden files, and escaped spaces) for arguments. A single Tab completes the longest common prefix, a second Tab lists the candidates.
- **Programmable completion:** `complete -C <script> <cmd>` registers an external completer script (bash's `COMP_LINE`/`COMP_POINT` protocol), `complete -p <cmd>` prints it, and `complete -r <cmd>` removes it.
- **History:** persisted to the file named by `$HISTFILE`. `history [N]` lists entries, and `history -r|-w|-a <file>` reads, writes, or appends a history file.

## Getting started

Requires Go 1.22 or later.

Install the latest version:

```bash
go install github.com/JacobPotter/gosh/cmd/gosh@latest
```

Or build from source:

```bash
git clone https://github.com/JacobPotter/gosh.git
cd gosh
go build -o gosh ./cmd/gosh
./gosh
```

Set `HISTFILE` to keep history between sessions:

```bash
HISTFILE=~/.gosh_history ./gosh
```

## Usage

The prompt is `$ `. Enter `exit` (optionally with a status code) or press Ctrl-D to leave.

```bash
$ echo 'quoted  spaces' "and \"escapes\""
quoted  spaces and "escapes"

$ type echo
echo is a shell builtin
$ type ls
ls is /bin/ls

$ declare name=world
$ echo "hello, ${name}"
hello, world

$ ls -1 | grep go | wc -l
3

$ echo hello > out.txt
$ echo more >> out.txt
$ ls /missing 2> err.txt

$ sleep 5 &
[1] 12345
$ jobs
[1]+  Running                 sleep 5 &

$ history 2
    9  sleep 5 &
   10  jobs
```

## Project layout

All code lives in `cmd/gosh` (`package main`):

| File | Responsibility |
| --- | --- |
| `main.go` | Entry point: creates a `Shell` on the process streams and runs it. |
| `shell.go` | `Shell` state, readline setup, and the read-eval-print loop. |
| `tokenizer.go` | Splits input into words and operators; handles quotes, escapes, and variable expansion. |
| `parser.go` | Turns tokens into commands, pipelines, redirections, and the background flag. |
| `builtins.go` | Built-in command implementations. |
| `executables.go` | Discovers executables on `PATH`. |
| `pipeline.go` | Runs single commands and multi-stage pipelines, applies redirections, and starts background jobs. |
| `streams.go` | Goroutine-safe output streams shared by concurrent pipeline stages and jobs. |
| `jobs.go` | Background job tracking, reaping, and the `jobs` listing. |
| `completer.go` | Tab completion for commands, paths, and external completer scripts. |
| `complete.go` | Registration of completer scripts for `complete -C`, `-p`, and `-r`. |

## Testing

The package has unit tests for each component and integration tests that build the binary and drive it through stdin:

```bash
go test ./...
go test -race ./...
go vet ./...
```

## License

[MIT](LICENSE)
