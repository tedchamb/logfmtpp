# logfmtpp

Input is processed one line at a time, with no fixed line-size limit. Memory
use scales with the current line. The final line need not end in a newline.

JSON objects and arrays in logfmt values are expanded with indentation.
Numbers retain their original digits and notation, so large integer IDs are
displayed without rounding. Malformed JSON stays visible as text.

Input control characters are shown as visible escapes, including in plain
passthrough lines and expanded JSON fields. The formatter's own color
sequences are unchanged.

## Building from source

With Go installed, run `go build -o bin/logfmtpp ./cmd/logfmtpp` and
`go test ./...`. If you already have [Task](https://taskfile.dev/installation/),
you can use `task build` and `task test` instead.

On Linux, `scripts/bootstrap` no longer adds an APT source or installs Task.
If you ran an older bootstrap, check `/etc/apt/sources.list.d/go-task.list` for
the `apt.fury.io/go-task` entry marked `trusted=yes`. If present, remove that
entry and run `sudo apt update` to refresh APT's metadata.
